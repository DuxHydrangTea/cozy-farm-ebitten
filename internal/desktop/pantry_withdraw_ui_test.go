package desktop

import (
	"os"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/pantry"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
)

func pantryWithdrawalFixture() *Game {
	s := farm.New()
	s.Player, s.Level = world.ChestPos, 4
	s.Inv[farm.Wool], s.Inv[farm.Wheat], s.Inv[farm.Honey] = 1, 2, 1
	s.Stash[farm.Wool], s.Stash[farm.Wheat], s.Stash[farm.Honey] = 4, 7, 4
	return &Game{w: 840, h: 600, state: s, menu: playing}
}

func pantryChooseWoolCake(t *testing.T, g *Game) {
	t.Helper()
	artisanFrame(t, g, input{down: true})
	artisanFrame(t, g, input{down: true})
	artisanFrame(t, g, input{planNext: true})
	g.pantryPaint()
	if g.artisan.index != 2 || g.artisan.count != 2 {
		t.Fatal(g.artisan.index, g.artisan.count)
	}
}

func TestPantryWithdrawOrdinaryJAndMouseToFreshPadConfirm(t *testing.T) {
	g := pantryWithdrawalFixture()
	before := g.state
	writes := 0
	g.opt.Save = func(farm.State) error { writes++; return nil }
	artisanFrame(t, g, input{openPantry: true, ok: true})
	if g.menu != artisanPanel || g.state != before || g.artisan.withdraw.review.Quote().Status != pantry.WithdrawUnavailable {
		t.Fatal("world opening input leaked through")
	}
	pantryChooseWoolCake(t, g)
	artisanClick(t, g, pantryWithdrawBox(g.w))
	if q := g.artisan.withdraw.review.Quote(); q.Status != pantry.WithdrawReady || q.Total != 4 || g.state != before {
		t.Fatal("click did not merely display exact review", q)
	}
	g.pantryPaint()
	if src, stock, ok := g.pantryWithdrawLine(g.artisan.plan.Ingredients[0]); !ok || !strings.Contains(src, "+1") || !strings.Contains(stock, "1→2") || !strings.Contains(stock, "4→3") {
		t.Fatalf("missing actual before/after disclosure: %q %q", src, stock)
	}
	artisanFrame(t, g, input{ok: true, padHeld: true})
	if g.state != before {
		t.Fatal("held device confirmed without a neutral frame")
	}
	artisanFrame(t, g, input{})
	artisanFrame(t, g, input{ok: true, padHeld: true})
	after := before
	for i, n := range map[int]int{farm.Wool: 1, farm.Wheat: 2, farm.Honey: 1} {
		after.Inv[i] += n
		after.Stash[i] -= n
	}
	if g.state != after || writes != 0 || !strings.Contains(g.artisan.result, "Moved 4") {
		t.Fatalf("confirm should only transfer all three deficits: bag=%v chest=%v receipt=%s", g.state.Inv, g.state.Stash, g.artisan.result)
	}
	g.pantryPaint()
	artisanClick(t, g, pantryWithdrawBox(g.w))
	if g.state != after || writes != 0 {
		t.Fatal("duplicate pickup or save")
	}
}

func TestPantryWithdrawActualChestEntryReturnAndStaleUiGuards(t *testing.T) {
	g := pantryWithdrawalFixture()
	g.vi = true
	// Reach the same storage panel used by the normal keyboard E interaction.
	artisanFrame(t, g, input{openChest: true})
	if g.menu != chest {
		t.Fatal("ordinary Chest shortcut must reach the actual current chest")
	}
	artisanFrame(t, g, input{openPantry: true})
	if g.menu != artisanPanel || g.artisan.origin != chest {
		t.Fatal("Chest J route lost context")
	}
	pantryChooseWoolCake(t, g)
	artisanFrame(t, g, input{ok: true})
	g.pantryPaint()
	artisanFrame(t, g, input{})
	// Same deficits, different relevant stock still invalidates the review.
	g.state.Stash[farm.Honey]++
	s := g.state
	artisanFrame(t, g, input{ok: true})
	if g.state != s || g.artisan.withdraw.review.Quote().Status != pantry.WithdrawUnavailable || !strings.Contains(g.artisan.result, "Hãy xem lại") {
		t.Fatal("changed relevant stock committed or lacked useful notice")
	}
	g.pantryPaint()
	artisanFrame(t, g, input{ok: true})
	g.pantryPaint()
	artisanFrame(t, g, input{})
	b := pantryWithdrawBox(g.w)
	x, y := b.x+8, b.y+8
	artisanFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	g.Layout(960, 600)
	artisanFrame(t, g, input{release: true, mx: x, my: y})
	if g.state != s || g.artisan.withdraw.review.Quote().Status != pantry.WithdrawUnavailable {
		t.Fatal("viewport invalidation did not cancel review and pointer")
	}
	g.pantryPaint()
	artisanFrame(t, g, input{ok: true})
	g.pantryPaint()
	artisanFrame(t, g, input{planPrev: true, ok: true})
	if g.artisan.count != 1 || g.artisan.withdraw.review.Quote().Status != pantry.WithdrawUnavailable || g.state != s {
		t.Fatal("changed quantity reused the old review")
	}
	artisanFrame(t, g, input{back: true})
	if g.menu != chest {
		t.Fatal("Pantry Back must return to originating reachable Chest")
	}
}

func TestPantryWithdrawWorkshopAndTownForecastCannotTransfer(t *testing.T) {
	for _, at := range []struct {
		place  farm.Vec
		area   int
		origin panel
	}{
		{world.ProcessPos, farm.Farm, merchant},
		{world.ChestPos, farm.Town, playing},
		{world.ChestPos, farm.Farm, merchant}, // Origin cannot be forged into a storage transaction.
	} {
		g := pantryWithdrawalFixture()
		g.state.Player, g.state.Area, g.menu = at.place, at.area, at.origin
		before := g.state
		g.pantryOpen(false)
		pantryChooseWoolCake(t, g)
		for range 2 {
			artisanClick(t, g, pantryWithdrawBox(g.w))
			artisanFrame(t, g, input{ok: true})
			artisanFrame(t, g, input{})
			g.pantryPaint()
		}
		if g.state != before || g.artisan.withdraw.review.Quote().Status != pantry.WithdrawUnavailable || g.artisan.plan.Status != pantry.Short {
			t.Fatalf("forecast location changed stock or lost read-only forecast: area=%d origin=%d", at.area, at.origin)
		}
	}
}

func TestPantryWithdrawPlayF5ReopensConfirmedTransfer(t *testing.T) {
	root := t.TempDir()
	st, e := save.OpenStore(root)
	if e != nil {
		t.Fatal(e)
	}
	g := pantryWithdrawalFixture()
	initial := g.state
	snap, e := save.FromFarm(initial, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = st.SaveNew(snap); e != nil {
		t.Fatal(e)
	}
	baseline, revision, e := st.Observe()
	if e != nil {
		t.Fatal(e)
	}
	oldBytes, e := os.ReadFile(st.Path())
	if e != nil {
		t.Fatal(e)
	}
	writes := 0
	g.opt.Save = func(s farm.State) error {
		writes++
		v, e := save.FromFarm(s, &baseline)
		if e != nil {
			return e
		}
		if e = st.SaveObserved(v, &revision); e != nil {
			return e
		}
		baseline = v
		return nil
	}
	artisanFrame(t, g, input{openPantry: true})
	pantryChooseWoolCake(t, g)
	artisanFrame(t, g, input{ok: true})
	g.pantryPaint()
	artisanFrame(t, g, input{})
	artisanFrame(t, g, input{ok: true})
	if writes != 0 || g.state.Inv[farm.Wool] != 2 || g.state.Inv[farm.Wheat] != 4 || g.state.Inv[farm.Honey] != 2 || g.state.Inv[farm.WoolCake] != 0 {
		t.Fatal("confirmed pickup must change only in-memory ingredients before F5")
	}
	if raw, e := os.ReadFile(st.Path()); e != nil || string(raw) != string(oldBytes) {
		t.Fatal("pickup changed disk prematurely", e)
	}
	artisanFrame(t, g, input{back: true})
	artisanFrame(t, g, input{save: true})
	if writes != 1 {
		t.Fatalf("F5 invoked %d writes", writes)
	}
	again, e := save.OpenStore(root)
	if e != nil {
		t.Fatal(e)
	}
	disk, e := again.Load()
	if e != nil {
		t.Fatal(e)
	}
	loaded, e := disk.Farm()
	if e != nil || loaded != g.state {
		t.Fatalf("reopened save differs: %v, bag=%v chest=%v", e, loaded.Inv, loaded.Stash)
	}
	if raw, e := os.ReadFile(again.Path() + ".bak"); e != nil || string(raw) != string(oldBytes) {
		t.Fatal("F5 did not preserve exact pre-pickup snapshot", e)
	}
}
