package desktop

import (
	"fmt"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func pressFarmGesture(t *testing.T, g *riverGame, id int) func() {
	t.Helper()
	for _, b := range g.farmButtons() {
		if b.id != id || !b.enabled {
			continue
		}
		x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
		if g.farmHit(x, y) != id {
			t.Fatalf("button is not hit-testable: %d", id)
		}
		g.farmPointer(x, y, true, false)
		if g.farmPanel.pressed != id {
			t.Fatalf("not pressed: %d", g.farmPanel.pressed)
		}
		return func() { g.farmPointer(x, y, false, true) }
	}
	t.Fatalf("missing enabled farm action %d", id)
	return func() {}
}

func TestFarmSeedGuideDirectionRequiresFreshPress(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*riverGame)
	}{
		{"next", func(g *riverGame) { g.farmNavigate(1, 0) }},
		{"next page", func(g *riverGame) { g.farmPage(1) }},
		{"away and back", func(g *riverGame) { g.farmNavigate(1, 0); g.farmNavigate(-1, 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := farmCheckGame()
			g.openFarmPanel(farmShop, -1)
			release := pressFarmGesture(t, g, fAct)
			tc.change(g)
			pick := g.farmPanel.pick
			item := r.SeedItem(pick)
			seeds, coins := g.s.BagQty(item), g.s.Coins
			release()
			if g.mapOpen || !g.farmPanel.open {
				t.Fatal("stale release selected another seed")
			}
			pressFarmGesture(t, g, fAct)()
			if !g.mapOpen || !g.mapPin.hasPin || g.mapPin.pin != r.FarmTownGate() || g.townUI.want == nil || *g.townUI.want != pick || g.s.BagQty(item) != seeds || g.s.Coins != coins {
				t.Fatal("directions must not buy, and must remember the chosen seed")
			}
		})
	}
}

func TestFarmGestureWorkshopNeverProcessesAChangedBatchOnOldRelease(t *testing.T) {
	for _, size := range []int{5, 10} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			g := farmCheckGame()
			wheat := r.ProduceItem(r.CropWheat)
			g.s.Economy.Bag[wheat] = 20
			g.openFarmPanel(farmWorkshop, -1)
			farmClick(t, g, fWorkshopBatch)
			if g.workshopBatchCount() != 1 || g.farmPanel.focus != fWorkshopBatch {
				t.Fatal("initial x1 fixture")
			}
			release := pressFarmGesture(t, g, fAct+1)
			g.farmNavigate(1, 0)
			if size == 10 {
				g.farmNavigate(1, 0)
			}
			g.farmActivate(g.farmPanel.focus)
			if g.workshopBatchCount() != size {
				t.Fatal("fixture did not change batch")
			}
			release()
			if g.s.BagQty(wheat) != 20 || g.s.BagQty(r.FlourItem) != 0 {
				t.Fatal("held click consumed ingredients despite changing the size")
			}
			for clicks := 1; clicks <= 2; clicks++ {
				pressFarmGesture(t, g, fAct+1)()
				if g.s.BagQty(wheat) != 20-clicks*size || g.s.BagQty(r.FlourItem) != clicks*size {
					t.Fatal("fresh repeated click failed to process current exact size")
				}
			}
		})
	}
}

func TestFarmGestureHarmlessHoverAndDisabledOrBoundaryInput(t *testing.T) {
	g := farmCheckGame()
	g.openFarmPanel(farmShop, -1)
	coins, seed := g.s.Coins, r.SeedItem(r.CropWheat)
	before := g.s.BagQty(seed)
	release := pressFarmGesture(t, g, fAct)
	g.farmPage(-1)
	g.farmPointer(297, 299, false, false) // hover a different cell without selecting it
	if g.farmPanel.page != 0 || g.farmPanel.pick != r.CropWheat || g.farmPanel.pressed != fAct {
		t.Fatal("preview boundary or hover altered the action")
	}
	release()
	if !g.mapOpen || g.mapPin.pin != r.FarmTownGate() || g.s.Coins != coins || g.s.BagQty(seed) != before {
		t.Fatal("honest farm guide click was canceled or spent remotely")
	}
	g.closeRiverMap()
	g.openFarmPanel(farmWorkshop, -1)
	wheat := r.ProduceItem(r.CropWheat)
	g.s.Economy.Bag[wheat] = 3
	release = pressFarmGesture(t, g, fAct+1)
	g.farmActivate(fAct + 2) // Disabled recipe, no milk.
	if g.farmPanel.pressed != fAct+1 || g.s.BagQty(r.MilkItem) != 0 {
		t.Fatal("disabled and unrelated action changed the legitimate press")
	}
	release()
	if g.s.BagQty(wheat) != 2 || g.s.BagQty(r.FlourItem) != 1 {
		t.Fatal("release after an unrelated disabled action must still mill one")
	}
}

func TestFarmGuideKeyboardThenStaleMouseLeavesExactTownPin(t *testing.T) {
	g := farmCheckGame()
	g.openFarmPanel(farmShop, -1)
	coins := g.s.Coins
	release := pressFarmGesture(t, g, fAct)
	g.farmActivate(fAct)
	release()
	if !g.mapOpen || g.farmPanel.open || g.s.Coins != coins || g.mapPin.pin != r.FarmTownGate() {
		t.Fatal("stale release changed the farm or guidance")
	}
}

func TestFarmGestureLegacyKeyboardStartStillNeedsFreshConfirmation(t *testing.T) {
	g := farmCheckGame()
	o := r.Object{Kind: r.Mill, Foot: r.At(70, 90)}
	g.s.Objects = append(g.s.Objects, o)
	g.s.Player = o.Door().Center()
	g.openFarmPanel(farmWorkshop, len(g.s.Objects)-1)
	before := g.s.Wood
	release := pressFarmGesture(t, g, fLegacyStart)
	g.farmActivate(fLegacyStart)
	release()
	if g.s.Wood != before || !g.farmPanel.legacyStartArmed {
		t.Fatal("a stale release completed the first legacy confirmation")
	}
	pressFarmGesture(t, g, fLegacyStart)()
	if g.s.Wood != before-2 || g.farmPanel.legacyStartArmed {
		t.Fatal("intentional second confirmation did not start exactly one batch")
	}
}
