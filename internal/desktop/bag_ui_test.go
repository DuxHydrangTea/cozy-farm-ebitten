package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/farm"
)

func makeSatchel(t *testing.T) *Game {
	t.Helper()
	g := &Game{state: farm.New(), w: 840, h: 600}
	g.state.Inv[farm.Wheat] = 6
	g.state.Inv[farm.SnowTurnipSeed] = 3
	g.state.Stash[farm.Cheese] = 10
	if err := g.step(input{slot: -1, openBag: true}); err != nil || g.menu != bagPanel {
		t.Fatal("I/Y entry", err)
	}
	return g
}
func bagStep(t *testing.T, g *Game, i input) {
	t.Helper()
	if err := g.step(i); err != nil {
		t.Fatal(err)
	}
}
func bagEdge(t *testing.T, g *Game, i input) {
	t.Helper()
	bagStep(t, g, input{slot: -1})
	g.bagPaint()
	bagStep(t, g, i)
}
func bagClick(t *testing.T, g *Game, h int) {
	t.Helper()
	bagStep(t, g, input{slot: -1})
	g.bagPaint()
	r := g.bagRect(h)
	bagStep(t, g, input{slot: -1, mx: r.x + 2, my: r.y + 2, click: true, mouseHold: true})
	bagStep(t, g, input{slot: -1, mx: r.x + 2, my: r.y + 2, release: true})
}
func TestFinderTextDoesNotEquipOrAdvanceWorld(t *testing.T) {
	g := makeSatchel(t)
	g.state.Slot = 3
	g.state.Clock = 119
	before := g.state
	bagEdge(t, g, input{slot: -1, find: true})
	// Actual keyboard can deliver text and the equivalent shortcut on one frame.
	bagEdge(t, g, input{slot: 3, ok: true, interact: true, up: true, openBag: true, query: []rune("lúa mì min 4")})
	if g.bag.query.Value() != "lua mi min 4" || !g.bag.finder || g.bag.chosen != 0 || g.state != before {
		t.Fatal(g.bag)
	}
	if h := bag.Search(&g.state, g.bag.query.Value()); len(h) != 2 || h[0].Item != farm.Wheat {
		t.Fatal(h)
	}
	bagEdge(t, g, input{slot: -1, ok: true})
	if g.menu != bagPanel || g.bag.finder || g.bag.item != farm.Wheat || g.bag.query != "" || g.state != before {
		t.Fatal("Finder must only highlight")
	}
	bagEdge(t, g, input{slot: -1, ok: true})
	if g.menu != playing || g.state.Slot != 6 || g.state.SelectedItem() != farm.Wheat || g.state.Clock != before.Clock {
		t.Fatal("second intentional affordance equips")
	}
}
func TestSatchelGridAssignTemporaryClearAndReset(t *testing.T) {
	g := makeSatchel(t)
	before := g.state
	bagEdge(t, g, input{slot: 4, bulk: true, bagPageNext: true, ok: true})
	if g.bag.item != 1 || g.bag.bind != 2 || g.state != before {
		t.Fatal("RT + page changes bind target without processing confirm")
	}
	bagEdge(t, g, input{slot: 4, bagPageNext: true, ok: true})
	if g.bag.item != 17 || g.state != before {
		t.Fatal("page should not equip")
	}
	bagEdge(t, g, input{slot: -1, bagRight: true, down: true})
	if g.bag.item != 20 {
		t.Fatal(g.bag.item)
	}
	bagEdge(t, g, input{slot: -1, ok: true})
	if g.menu != playing || g.state.ToolPin != farm.MoonPlumSeed || g.state.SelectedItem() != farm.MoonPlumSeed || g.state.BarCustom || g.state.Slot != 0 || g.state.Inv != before.Inv {
		t.Fatal("pin should not overwrite original bar or spend", g.state)
	}
	bagStep(t, g, input{slot: 0})
	if g.state.ToolPin != 0 || g.state.SelectedItem() != farm.Hands {
		t.Fatal("normal world selection clears temporary pin")
	}
	bagStep(t, g, input{slot: -1, openBag: true})
	bagEdge(t, g, input{slot: 8, bulk: true})
	if g.state.BarLayout[8] != farm.MoonPlumSeed || g.state.Slot != 8 || !g.state.BarCustom || g.state.Inv != before.Inv || g.menu != bagPanel {
		t.Fatal("assign is layout-only")
	}
	bagEdge(t, g, input{slot: -1, erase: true})
	if g.state.BarCustom || g.state.SelectedItem() != farm.Melon || g.state.Inv != before.Inv {
		t.Fatal("reset not canonical")
	}
}
func TestFinderPointerStaleNavigationAndClear(t *testing.T) {
	g := makeSatchel(t)
	before := g.state
	bagClick(t, g, bagFind)
	if !g.bag.finder {
		t.Fatal("pointer open")
	}
	bagEdge(t, g, input{slot: -1, query: []rune("min 90")})
	bagEdge(t, g, input{slot: -1, ok: true})
	if !g.bag.finder || g.bag.item != 1 || g.state != before {
		t.Fatal("empty results modified anything")
	}
	bagClick(t, g, bagFind)
	if g.bag.query != "" || !g.bag.finder {
		t.Fatal("pointer clear")
	}
	bagEdge(t, g, input{slot: -1, query: []rune("snow")})
	g.bagPaint()
	r := g.bagRect(bagChoose)
	bagStep(t, g, input{slot: -1, click: true, mouseHold: true, mx: r.x + 1, my: r.y + 1})
	g.state.Inv[farm.SnowTurnipSeed] = 0
	bagStep(t, g, input{slot: -1, release: true, mx: r.x + 1, my: r.y + 1})
	if !g.bag.finder || g.bag.item != 1 || g.state.Slot != 0 {
		t.Fatal("removed result was accepted")
	}
	bagEdge(t, g, input{slot: -1, clearFind: true})
	bagEdge(t, g, input{slot: -1, bagEnd: true})
	if g.bag.chosen != 1 {
		t.Fatal("end", g.bag.chosen)
	}
	bagEdge(t, g, input{slot: -1, back: true})
	if g.menu != bagPanel || g.bag.finder || g.bag.item != 1 {
		t.Fatal("cancel restore")
	}
}
func TestSatchelModalButtonsReachAndSmoke(t *testing.T) {
	for _, scene := range []string{"bag", "inventory"} {
		g := &Game{state: farm.New(), w: 840, h: 600}
		if err := g.setupBagSmoke(scene); err != nil {
			t.Fatal(scene, err)
		}
		if g.menu != bagPanel || g.bag.finder != (scene == "bag") {
			t.Fatal(scene)
		}
		_, _, n := g.bagData()
		for h := bagRow; h < bagRow+n; h++ {
			r := g.bagRect(h)
			if r.x < 0 || r.y < 0 || r.x+r.w > 840 || r.y+r.h > 600 {
				t.Fatal(scene, h, r)
			}
		}
	}
}
