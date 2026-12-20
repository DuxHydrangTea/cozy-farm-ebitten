package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/pantry"
	"cozyfarm.local/golang/internal/world"
)

func artisanFrame(t *testing.T, g *Game, i input) {
	t.Helper()
	i.slot = -1
	if e := g.step(i); e != nil {
		t.Fatal(e)
	}
}
func artisanClick(t *testing.T, g *Game, r box) {
	t.Helper()
	x, y := r.x+r.w/2, r.y+r.h/2
	artisanFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	artisanFrame(t, g, input{release: true, mx: x, my: y})
}
func compostFixture() *Game {
	s := farm.New()
	s.Level = 3
	s.Player = world.ProcessPos
	s.Inv[farm.Wheat], s.Inv[farm.Berry] = 4, 4
	s.Inv[farm.Melon], s.Inv[farm.Pumpkin] = 3, 3
	s.Inv[farm.Bread], s.Inv[farm.Cheese] = 2, 2
	return &Game{state: s, w: 960, h: 600}
}

func TestArtisanWorldCompostBrowsesThenOnlyDeliberateMakeSpendsBag(t *testing.T) {
	g := compostFixture()
	before := g.state
	// Same-frame Enter must not leak through the world opening gesture.
	artisanFrame(t, g, input{openCompost: true, ok: true})
	if g.menu != artisanPanel || !g.artisan.compost || g.state != before {
		t.Fatal("K opens compost without spending or advancing the world")
	}
	g.pantryPaint()
	artisanFrame(t, g, input{down: true, ok: true})
	if g.artisan.blend != 1 || g.state != before {
		t.Fatal("browse wins over incidental Enter")
	}
	artisanFrame(t, g, input{ok: true})
	if g.state != before {
		t.Fatal("unseen changed selection cannot be made")
	}
	g.pantryPaint()
	artisanFrame(t, g, input{interact: true})
	if g.state != before {
		t.Fatal("ordinary world E is not a compost Make action")
	}
	artisanFrame(t, g, input{ok: true})
	want := before
	want.Inv[farm.Melon]--
	want.Inv[farm.Pumpkin]--
	want.Inv[farm.Fertilizer] += 4
	if g.state != want || g.artisan.result == "" {
		t.Fatalf("single orchard plan did not apply exact bag %v", g.state.Inv)
	}
	artisanFrame(t, g, input{ok: true})
	if g.state != want {
		t.Fatal("without a newly presented quote, don't repeat the Make")
	}
	artisanFrame(t, g, input{back: true})
	if g.menu != playing {
		t.Fatal("closing the workbench should return to farm")
	}
}

func TestArtisanCompostBulkAndScrapsRequireFreshPaintedAction(t *testing.T) {
	g := compostFixture()
	g.w = 840
	artisanFrame(t, g, input{openCompost: true})
	g.pantryPaint()
	before := g.state
	artisanFrame(t, g, input{bulk: true, ok: true})
	if g.state != before {
		t.Fatal("first simultaneous bulk+confirm must instead show changed amount")
	}
	g.pantryPaint()
	if g.artisan.quote.Request.Batches != 4 || g.artisan.quote.Out != 8 {
		t.Fatalf("uses true max batch up to five: %+v", g.artisan.quote)
	}
	artisanFrame(t, g, input{bulk: true, ok: true})
	if g.state.Inv[farm.Wheat] != 0 || g.state.Inv[farm.Berry] != 0 || g.state.Inv[farm.Fertilizer] != 8 ||
		g.state.Stash != before.Stash || g.state.Coins != before.Coins {
		t.Fatal("bulk must produce the exact visible result")
	}
	g.pantryPaint()
	artisanClick(t, g, artisanToggle(g.w))
	if !g.artisan.scraps {
		t.Fatal("scraps chip should open the optional prepared-dish lane")
	}
	g.pantryPaint()
	before = g.state
	artisanClick(t, g, artisanRow(g.w, 1))
	if g.artisan.dish != 1 || g.state != before {
		t.Fatal("clicking a Cheese row never spends a dish")
	}
	g.pantryPaint()
	artisanClick(t, g, artisanMake(g.w))
	if g.state.Inv[farm.Cheese] != 1 || g.state.Inv[farm.Bread] != 2 || g.state.Inv[farm.Fertilizer] != 10 ||
		g.state.Stash != before.Stash || g.state.Coins != before.Coins {
		t.Fatal("dish Make must consume exactly the selected single dish")
	}
}

func TestArtisanPointerRejectsStaleRoomAndLayoutOrRemote(t *testing.T) {
	g := compostFixture()
	artisanFrame(t, g, input{openCompost: true})
	g.pantryPaint()
	b := artisanMake(g.w)
	x, y := b.x+5, b.y+5
	artisanFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	g.state.Inv[farm.Fertilizer] = farm.InventoryLimit - 1
	before := g.state
	g.pantryPaint()
	artisanFrame(t, g, input{release: true, mx: x, my: y})
	if g.state != before {
		t.Fatal("Make release must reject changed destination capacity")
	}
	g.state.Inv[farm.Fertilizer] = 0
	g.pantryPaint()
	artisanFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	before = g.state
	g.Layout(840, 600)
	artisanFrame(t, g, input{release: true, mx: x, my: y})
	if g.state != before || g.pressedButton != 0 {
		t.Fatal("resize must disarm exact click")
	}
	g.state.Player.X += 86
	before = g.state
	g.pantryPaint()
	artisanFrame(t, g, input{ok: true})
	if g.menu != playing || g.state != before {
		t.Fatal("an actual reachable workshop is mandatory at apply time")
	}
}

func TestArtisanPantryCanForecastFromTownButCannotMakeTransferOrSave(t *testing.T) {
	g := compostFixture()
	g.state.Area = farm.Town
	g.state.Player = world.FountainPos
	g.state.Inv[farm.Wheat], g.state.Stash[farm.Wheat], g.state.Stash[farm.Egg] = 0, 10, 3
	g.opt.Save = func(farm.State) error { t.Fatal("preview triggered save"); return nil }
	g.opt.Load = func() (farm.State, error) { t.Fatal("preview triggered reload"); return farm.State{}, nil }
	before := g.state
	artisanFrame(t, g, input{openPantry: true})
	if g.menu != artisanPanel || g.artisan.compost {
		t.Fatal("J opens Pantry in Town without creating a workshop")
	}
	g.pantryPaint()
	if p := g.artisan.plan; p.Status != pantry.Short || p.Ingredients[0].ChestCover != 2 || p.Ingredients[0].AfterChest != 0 {
		t.Fatalf("chest stock must remain separate from bag readiness: %+v", p)
	}
	artisanFrame(t, g, input{ok: true})
	artisanFrame(t, g, input{save: true, load: true})
	artisanFrame(t, g, input{planNext: true, bulk: true})
	g.pantryPaint()
	if g.artisan.plan.Count != 6 || g.state != before {
		t.Fatal("batch estimate changes but live progress does not")
	}
	artisanFrame(t, g, input{openCompost: true})
	if g.menu != artisanPanel || g.artisan.compost || g.state != before {
		t.Fatal("Town cannot switch into live compost")
	}
}

func TestArtisanCompactControlsAndSmokeAreReadOnly(t *testing.T) {
	for _, scene := range []string{"pantry", "compost", "compost-scraps"} {
		g := &Game{state: farm.New(), w: 960, h: 600, opt: Options{Smoke: true, Demo: true}}
		if e := g.setupPantrySmoke(scene); e != nil {
			t.Fatal(e)
		}
		before := g.state
		g.Layout(840, 600)
		g.pantryPaint()
		panel := artisanBox(g.w)
		for n := 0; n < g.artisanRows(); n++ {
			r := artisanRow(g.w, n)
			if !panel.contains(r.x, r.y) || !panel.contains(r.x+r.w-1, r.y+r.h-1) || g.artisanHit(r.x, r.y) != artisanRowHit+n {
				t.Fatalf("%s row %d clipped/overlapped", scene, n)
			}
		}
		if g.state != before {
			t.Fatalf("%s fixture paint mutated game", scene)
		}
		if g.artisan.compost && (!g.artisan.quote.CanMake() || g.artisan.scraps != (scene == "compost-scraps")) {
			t.Fatal("compost fixture must show the selected ready mode", scene)
		}
	}
}
