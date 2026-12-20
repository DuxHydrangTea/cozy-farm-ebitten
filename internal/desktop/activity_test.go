package desktop

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func neutralActivity(g *Game) { _ = g.step(input{slot: -1}); g.actPaint(g.activityRows()) }
func TestChestReviewNeedsPaintNeutralAndSameWitness(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.ChestPos
	g.state.Inv = [27]int{}
	g.state.Day = 2
	g.state.Inv[farm.Wheat] = 7
	g.step(input{slot: -1, openChest: true, ok: true})
	if g.menu != chest {
		t.Fatal("open")
	}
	g.step(input{slot: -1, ok: true})
	if g.activities.armed {
		t.Fatal("not painted")
	}
	neutralActivity(g)
	g.step(input{slot: -1, batchEdge: true, ok: true})
	if g.activities.armed {
		t.Fatal("changing amount cannot act")
	}
	neutralActivity(g)
	g.step(input{slot: -1, ok: true})
	if !g.activities.armed || g.state.Inv[farm.Wheat] != 7 {
		t.Fatal("deposit not armed separately")
	}
	g.actPaint(g.activityRows())
	g.step(input{slot: -1, ok: true, confirm: true})
	if g.state.Inv[farm.Wheat] != 7 {
		t.Fatal("missing release")
	}
	neutralActivity(g)
	g.state.Inv[farm.Wheat] = 6
	g.step(input{slot: -1, ok: true})
	if g.state.Inv[farm.Wheat] != 6 || g.state.Stash[farm.Wheat] != 0 {
		t.Fatal("stale quote")
	}
	neutralActivity(g)
	g.step(input{slot: -1, ok: true})
	neutralActivity(g)
	g.step(input{slot: -1, ok: true})
	if g.state.Stash[farm.Wheat] != 5 || g.state.Inv[farm.Wheat] != 1 {
		t.Fatalf("failed atomic confirm %+v", g.activities)
	}
	g.state.Inv[farm.Wheat] = 5
	neutralActivity(g)
	g.step(input{slot: -1, ok: true})
	if !g.activities.armed {
		t.Fatal("risk not armed before resize")
	}
	neutralActivity(g)
	g.Layout(1100, 600)
	if g.activities.armed || g.activities.painted {
		t.Fatal("resize retained deposit arm")
	}
}
func TestChestWithdrawMouseAndRemote(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.ChestPos
	g.state.Inv = [27]int{}
	g.state.Stash[farm.Berry] = 4
	g.step(input{slot: -1, openChest: true})
	g.step(input{slot: -1, nav: true})
	neutralActivity(g)
	r := g.actRect(actDo)
	g.step(input{slot: -1, mx: r.x + 5, my: r.y + 4, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: 0, my: 0, release: true})
	if g.state.Stash[farm.Berry] != 4 {
		t.Fatal("drag cancel")
	}
	g.step(input{slot: -1, mx: r.x + 5, my: r.y + 4, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: r.x + 5, my: r.y + 4, release: true})
	if g.state.Inv[farm.Berry] != 1 || g.state.Stash[farm.Berry] != 3 {
		t.Fatal("withdraw")
	}
	g.step(input{slot: -1, back: true})
	g.state.Area = farm.Town
	g.step(input{slot: -1, openChest: true})
	if g.menu != playing {
		t.Fatal("opened remotely")
	}
}
func TestCarePartialOnlyOnFreshVisibleGuard(t *testing.T) {
	g := testDesktop()
	if err := g.setupSmoke("pen"); err != nil || g.menu != care {
		t.Fatal("pen fixture", err, g.menu)
	}
	neutralActivity(g)
	if g.activities.collection.Status != activities.Ready || g.activities.collection.Fit != 1 {
		t.Fatal(g.activities.collection)
	}
	before := g.state
	g.step(input{slot: -1, ok: true, interact: true})
	if g.state != before {
		t.Fatal("regular A/E routed through partial pickup")
	}
	g.step(input{slot: -1, collect: true, down: true})
	if g.state != before {
		t.Fatal("nav+act changed farm")
	}
	g.step(input{slot: -1, up: true})
	neutralActivity(g)
	g.state.Clock++
	g.step(input{slot: -1, collect: true})
	if g.state.Inv[farm.Egg] != farm.InventoryLimit-1 {
		t.Fatal("stale quote")
	}
	neutralActivity(g)
	g.step(input{slot: -1, collect: true})
	if g.state.Inv[farm.Egg] != farm.InventoryLimit || g.state.Animals[1].Progress != 1 || g.state.Animals[0].Progress != 0 {
		t.Fatal("ordered partial")
	}
	neutralActivity(g)
	g.step(input{slot: -1, collect: true})
	if g.state.Inv[farm.Egg] != farm.InventoryLimit {
		t.Fatal("duplicated collect")
	}
}
func TestActivitiesContextualPointerOpensOnReleaseOnly(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.ChestPos
	r := g.chipRect()
	g.step(input{slot: -1, mx: r.x + 4, my: r.y + 4, click: true, mouseHold: true})
	if g.menu != playing {
		t.Fatal("press opened modal")
	}
	g.step(input{slot: -1, mx: r.x + 4, my: r.y + 4, release: true})
	if g.menu != chest {
		t.Fatal("chip")
	}
}
