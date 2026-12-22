package desktop

import (
	"fmt"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverShippingWithdrawalUsesActualRoomAndFocus(t *testing.T) {
	for _, room := range []int{0, 1, 5, 98} {
		t.Run(fmt.Sprint(room), func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			s.Economy.Bag = map[r.FarmItem]int{r.ProduceItem(r.CropWheat): 35 * r.StackLimit, r.EggItem: r.StackLimit - room}
			s.Economy.Shipping = map[r.FarmItem]int{r.EggItem: room + 15}
			g.openFarmPanel(farmShipping, -1)
			g.selectShippingFilter(shipQueued)
			var max farmButton
			for _, b := range g.farmButtons() {
				if b.id == fAct+3 {
					max = b
					break
				}
			}
			if room == 0 {
				if max.enabled || g.farmHit(max.b.x+1, max.b.y+1) != 0 {
					t.Fatal("full bag accepted click/focus")
				}
				return
			}
			if !max.enabled || max.label != fmt.Sprintf("Rút tối đa · %d", room) {
				t.Fatalf("wrong partial quote: %+v", max)
			}
			action := fAct + 3
			if room == 1 {
				action = fAct + 2
			}
			farmClick(t, g, action)
			if g.farmPanel.focus != fCell || g.farmPanel.item != r.EggItem || s.BagQty(r.EggItem) != r.StackLimit || s.ShipQty(r.EggItem) != 15 {
				t.Fatalf("lost goods or stale focus after pickup: %+v", g.farmPanel)
			}
			g.farmActivate(g.farmPanel.focus)
			if s.ShipQty(r.EggItem) != 15 || s.ShipmentValue() != 75 || s.Coins != 100 {
				t.Fatal("repeated confirm transferred another item or paid early")
			}
		})
	}
}

func TestRiverShippingMaxRefreshesSameItemAtRelease(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Economy.Bag = map[r.FarmItem]int{r.ProduceItem(r.CropWheat): 35 * r.StackLimit, r.EggItem: r.StackLimit - 5}
	s.Economy.Shipping = map[r.FarmItem]int{r.EggItem: 4}
	g.openFarmPanel(farmShipping, -1)
	g.selectShippingFilter(shipQueued)
	a := farmActionBox(3)
	for _, b := range g.farmButtons() {
		if b.id == fAct+3 && (!b.enabled || b.label != "Rút tất cả") {
			t.Fatalf("full withdrawal label changed: %+v", b)
		}
	}
	x, y := a.x+a.w/2, a.y+a.h/2
	g.farmPointer(x, y, true, false)
	s.Economy.Bag[r.EggItem] += 4
	g.farmPointer(x, y, false, true)
	if s.ShipQty(r.EggItem) != 3 || s.BagQty(r.EggItem) != r.StackLimit ||
		g.farmPanel.item != r.EggItem || g.farmPanel.focus != fCell {
		t.Fatal("release trusted stale quantity rather than withdrawing exactly the one that fit")
	}
}

func TestRiverShippingMaxDisarmsOtherItemAfterSelectionChanges(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Economy.Shipping = map[r.FarmItem]int{r.EggItem: 1, r.MilkItem: 3}
	g.openFarmPanel(farmShipping, -1)
	g.selectShippingFilter(shipQueued)
	farmClick(t, g, fCell)
	a := farmActionBox(3)
	x, y := a.x+a.w/2, a.y+a.h/2
	g.farmPointer(x, y, true, false)
	g.farmActivate(fCell + 1)
	if g.farmPanel.item != r.MilkItem {
		t.Fatal("expected explicit card selection to move to milk")
	}
	g.farmPointer(x, y, false, true)
	if s.ShipQty(r.EggItem) != 1 || s.ShipQty(r.MilkItem) != 3 {
		t.Fatal("mouse release affected a different item from press")
	}
	farmClick(t, g, fCell)
	farmClick(t, g, fAct+3)
	if s.ShipQty(r.EggItem) != 0 || g.farmPanel.item != r.MilkItem || g.farmPanel.focus != fCell || g.farmHit(x, y) != 0 {
		t.Fatal("automatic neighbor should be focused but not armed")
	}
	g.farmPointer(x, y, true, false)
	g.farmPointer(x, y, false, true)
	if s.ShipQty(r.MilkItem) != 3 {
		t.Fatal("repeat mouse click moved another item")
	}
	g.farmActivate(g.farmPanel.focus)
	if s.ShipQty(r.MilkItem) != 3 {
		t.Fatal("repeat confirmation moved another item")
	}
	farmClick(t, g, fAct+3)
	if s.ShipQty(r.MilkItem) != 0 || s.BagQty(r.MilkItem) != 3 || g.farmPanel.focus != fShipFilter+int(shipQueued) {
		t.Fatal("explicitly reselected neighbor could not be withdrawn")
	}
}
