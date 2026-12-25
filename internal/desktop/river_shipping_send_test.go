package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverShippingSendExactRetainsOrderAndPaysOnlyQueuedWheat(t *testing.T) {
	g, item := shippingSendTestFarm(t)
	s := g.s
	clock := s.Minutes
	p := &g.farmPanel
	if !p.send.open || p.send.quantity != 23 || p.send.focus != sendAll || s.ShipQty(item) != 0 || s.BagQty(item) != 23 || s.Coins != 100 {
		t.Fatalf("default quantity quote: %+v", p.send)
	}
	g.activateShippingSend(p.send.focus)
	if s.ShipQty(item) != 0 {
		t.Fatal("repeat A after opening the quote sent goods")
	}
	for range 3 {
		g.activateShippingSend(sendLess)
	}
	if p.send.quantity != 20 || s.Minutes != clock || s.BagQty(item) != 23 || s.ShipQty(item) != 0 {
		t.Fatal("quantity selection changed world/ledger")
	}
	g.activateShippingSend(sendConfirm)
	g.farmActivate(p.focus)
	g.activateShippingSend(sendConfirm)
	if p.send.open || s.BagQty(item) != 3 || s.ShipQty(item) != 20 || s.ShipmentValue() != 120 || s.Coins != 100 || s.Economy.LatestReceipt != nil {
		t.Fatal("confirm or repeat sent the wrong amount, or paid before dawn")
	}
	g.openFarmPanel(farmOrders, -1)
	if offer := s.LocalOrder(); !s.CanFulfillLocalOrder(offer.Sequence) || offer.Reward != 22 {
		t.Fatal("three retained wheat should satisfy the current guest")
	}
	g.farmActivate(fAct)
	g.farmActivate(fAct)
	if s.Coins != 122 || s.BagQty(item) != 0 || s.ShipQty(item) != 20 {
		t.Fatal("guest exchange touched pending shipments")
	}
	s.Advance(1)
	s.Advance(1)
	got := s.Economy.LatestReceipt
	if got == nil || got.Total != 120 || len(got.Lines) != 1 || got.Lines[0].Item != item || got.Lines[0].Quantity != 20 || s.Coins != 242 || s.ShipQty(item) != 0 {
		t.Fatalf("receipt wrong or paid twice: %+v money=%d", got, s.Coins)
	}
}

func TestRiverShippingSendStaleSnapshotAndChangedItem(t *testing.T) {
	g, item := shippingSendTestFarm(t)
	s, p := g.s, &g.farmPanel
	g.activateShippingSend(sendTen)
	if !s.Ship(item, 20) {
		t.Fatal("simulate an intervening model change")
	}
	g.activateShippingSend(sendConfirm)
	if p.send.quantity != 3 || p.send.shown.have != 3 || p.send.shown.queued != 20 || p.send.note == "" ||
		s.ShipQty(item) != 20 || s.BagQty(item) != 3 || !p.send.open {
		t.Fatalf("stale confirm moved goods or did not refresh: %+v", p.send)
	}
	s.Economy.Bag[r.EggItem] = 7
	p.item = r.EggItem
	g.activateShippingSend(sendConfirm)
	if p.send.open || s.ShipQty(item) != 20 || s.ShipQty(r.EggItem) != 0 || s.BagQty(r.EggItem) != 7 {
		t.Fatal("a changed target must disarm, never send either item")
	}
	g.farmActivate(fAct + 1)
	if !p.send.open {
		t.Fatal("fresh review did not reopen")
	}
	replacement := r.New()
	replacement.Economy.Bag[item] = 3
	replacement.Economy.Shipping[item] = 20
	g.s = replacement
	g.activateShippingSend(sendConfirm)
	if p.send.open || replacement.ShipQty(item) != 20 || s.ShipQty(item) != 20 {
		t.Fatal("a numerically matching quote from another State escaped its owner")
	}
}

func TestRiverShippingSendPointerAndNavigationKeepSafeFocus(t *testing.T) {
	g, item := shippingSendTestFarm(t)
	p := &g.farmPanel
	g.navigateShippingSend(0, 1)
	if p.send.focus != sendConfirm {
		t.Fatalf("Down should focus confirm from preset: %d", p.send.focus)
	}
	g.navigateShippingSend(-1, 0)
	if p.send.focus != sendCancel {
		t.Fatal("left should select same-row cancel")
	}
	g.navigateShippingSend(1, 0)
	if p.send.focus != sendConfirm {
		t.Fatal("right should select same-row confirm")
	}
	g.shippingSendPointer(800, 480, true, false)
	g.activateShippingSend(sendLess)
	g.shippingSendPointer(800, 480, false, true)
	if g.s.ShipQty(item) != 0 || p.send.quantity != 22 {
		t.Fatal("release applied a quantity changed after press")
	}
	g.activateShippingSend(sendOne)
	if hit := shippingSendHit(p.send, 390, 350); hit != 0 {
		t.Fatalf("disabled minus was pointer-targetable: %d", hit)
	}
	g.activateShippingSend(sendLess)
	if p.send.quantity != 1 || p.send.focus != sendOne {
		t.Fatal("disabled decrease stole focus")
	}
	g.activateShippingSend(sendCancel)
	if p.send.open || g.s.BagQty(item) != 23 || g.s.ShipQty(item) != 0 || !strings.Contains(p.message, "Chưa gửi") {
		t.Fatal("cancel mutated shipping")
	}
	// Direct one is still a single transaction, not a review.
	g.farmActivate(fAct)
	if p.send.open || g.s.BagQty(item) != 22 || g.s.ShipQty(item) != 1 {
		t.Fatal("Gửi 1 was not direct")
	}
}

func TestRiverShippingSendDoesNotRepeatOnTheNextFilteredItem(t *testing.T) {
	g, item := shippingSendTestFarm(t)
	g.activateShippingSend(sendCancel)
	g.s.Economy.Bag[r.EggItem] = 8
	g.selectShippingFilter(shipAvailable)
	g.farmActivate(fCell)
	g.farmActivate(fAct + 1)
	g.activateShippingSend(sendConfirm)
	p := &g.farmPanel
	if p.item != r.EggItem || !p.shipNeedsChoice || p.focus != fCell || g.s.ShipQty(item) != 23 {
		t.Fatalf("successful removal selected but armed the neighbor unexpectedly: %+v", *p)
	}
	g.activateShippingSend(sendConfirm)
	g.farmActivate(fAct + 1)
	if p.send.open || g.s.ShipQty(r.EggItem) != 0 {
		t.Fatal("repeated action escaped to next item")
	}
	g.farmActivate(fCell)
	g.farmActivate(fAct + 1)
	if !p.send.open || p.send.item != r.EggItem {
		t.Fatal("deliberately selecting the next item did not restore actions")
	}
}

func shippingSendTestFarm(t *testing.T) (*riverGame, r.FarmItem) {
	t.Helper()
	g := farmCheckGame()
	s := g.s
	s.Minutes = r.Day + 359
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 23
	g.openFarmPanel(farmShipping, -1)
	g.farmActivate(fAct + 1)
	if !g.farmPanel.send.open {
		t.Fatal("no quantity review")
	}
	return g, item
}

// Unit price is part of the existing quantity review; an old estimate cannot
// silently move the item under a newly rebalanced catalog.
func TestRiverShippingSendFishingOldPriceRequiresFreshConfirmation(t *testing.T) {
	for _, tc := range []struct {
		item         r.FarmItem
		old, current int
	}{
		{r.CommonFishItem, 8, 6}, {r.RiverFishItem, 14, 10}, {r.RareFishItem, 25, 20},
	} {
		t.Run(tc.item.Name(), func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			s.Economy.Bag = map[r.FarmItem]int{tc.item: 3}
			g.openFarmPanel(farmShipping, -1)
			g.farmActivate(fAct + 1)
			p := &g.farmPanel
			if !p.send.open || p.send.item != tc.item || p.send.shown.unit != tc.current {
				t.Fatal("fresh review used wrong price", p.send)
			}
			p.send.shown.unit = tc.old // previous release's transient estimate
			wallet := s.Coins
			g.activateShippingSend(sendConfirm)
			if !p.send.open || p.send.shown.unit != tc.current || p.send.note == "" || s.BagQty(tc.item) != 3 || s.ShipQty(tc.item) != 0 || s.Coins != wallet {
				t.Fatal("stale estimate moved goods or failed to refresh", p.send)
			}
			g.activateShippingSend(sendConfirm)
			g.activateShippingSend(sendConfirm)
			if p.send.open || s.BagQty(tc.item) != 0 || s.ShipQty(tc.item) != 3 || s.ShipmentValue() != 3*tc.current || s.Coins != wallet {
				t.Fatal("fresh review sent incorrectly")
			}
		})
	}
}
