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

func TestFarmGestureSeedsNeverBuyAnotherCropFromAHeldPress(t *testing.T) {
	for _, n := range []int{1, 5} {
		for _, tc := range []struct {
			name   string
			change func(*riverGame)
			crop   r.Crop
		}{
			{"right", func(g *riverGame) { g.farmNavigate(1, 0) }, r.CropTomato},
			{"page down", func(g *riverGame) { g.farmPage(1) }, r.CropCucumber},
			{"changed then back", func(g *riverGame) { g.farmNavigate(1, 0); g.farmNavigate(-1, 0) }, r.CropWheat},
		} {
			t.Run(fmt.Sprintf("buy%d/%s", n, tc.name), func(t *testing.T) {
				g := farmCheckGame()
				g.openFarmPanel(farmShop, -1)
				if g.farmPanel.pick != r.CropWheat {
					t.Fatal("expected wheat initial seed quote")
				}
				id := fAct
				if n == 5 {
					id++
				}
				release := pressFarmGesture(t, g, id)
				tc.change(g)
				if g.farmPanel.pick != tc.crop {
					t.Fatal("fixture did not reach intended crop", g.farmPanel.pick)
				}
				item := r.SeedItem(tc.crop)
				before, seeds := g.s.Coins, g.s.BagQty(item)
				release()
				if g.s.Coins != before || g.s.BagQty(item) != seeds {
					t.Fatalf("held click bought %s: coins %d -> %d, seeds %d -> %d", tc.crop.Name(), before, g.s.Coins, seeds, g.s.BagQty(item))
				}
				for clicks := 1; clicks <= 2; clicks++ {
					pressFarmGesture(t, g, id)()
					if g.s.Coins != before-clicks*n*r.SeedPrice(tc.crop) || g.s.BagQty(item) != seeds+clicks*n {
						t.Fatal("fresh repeated click did not spend only the visible exact amount")
					}
				}
			})
		}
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
	if g.s.Coins != coins-r.SeedPrice(r.CropWheat) || g.s.BagQty(seed) != before+1 {
		t.Fatal("normal mouse gesture was canceled by unrelated input")
	}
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

func TestFarmGestureCompletedKeyboardPurchaseCannotDoubleSpendHeldMouse(t *testing.T) {
	g := farmCheckGame()
	g.openFarmPanel(farmShop, -1)
	seed, cost := r.SeedItem(r.CropWheat), r.SeedPrice(r.CropWheat)
	before, coins := g.s.BagQty(seed), g.s.Coins
	release := pressFarmGesture(t, g, fAct)
	g.farmActivate(fAct)
	release()
	if g.s.BagQty(seed) != before+1 || g.s.Coins != coins-cost {
		t.Fatal("the old mouse press repeated a valid keyboard purchase")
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
