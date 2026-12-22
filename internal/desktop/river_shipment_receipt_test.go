package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestFarmReceiptTabsPagingAndReadOnly(t *testing.T) {
	s := r.New()
	crops := r.Crops()
	for _, c := range crops[:10] {
		item := r.ProduceItem(c)
		s.Economy.Bag[item] = 1
		if !s.Ship(item, 1) {
			t.Fatal("could not stage", item)
		}
	}
	total := s.ShipmentValue()
	s.Advance(r.Day)
	if s.Economy.LatestReceipt == nil || s.Economy.LatestReceipt.Total != total {
		t.Fatal("fixture did not create receipt")
	}
	g := &riverGame{s: s, moving: -1}
	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fTab+int(farmReceipt))
	if g.farmPanel.mode != farmReceipt || g.farmPanel.item != r.ProduceItem(crops[0]) || g.farmPageCount() != 2 {
		t.Fatalf("unexpected receipt opening: %+v", g.farmPanel)
	}
	farmClick(t, g, fNext)
	if g.farmPanel.page != 1 || g.farmPanel.item != r.ProduceItem(crops[8]) {
		t.Fatal("page did not select its first line")
	}
	g.farmNavigate(1, 0)
	if g.farmPanel.item != r.ProduceItem(crops[9]) {
		t.Fatal("directional receipt selection did not change line")
	}
	for _, b := range g.farmButtons() {
		if b.id >= fAct && b.id < fPrev {
			t.Fatalf("receipt exposed an action: %+v", b)
		}
	}
	g.farmActivate(fAct)
	if s.Coins != 100+total || s.ShipmentValue() != 0 {
		t.Fatal("receipt changed a transaction")
	}
	g.farmActivate(g.nextFarmTab())
	if g.farmPanel.mode != farmOrders {
		t.Fatal("receipt did not move to the new optional orders tab")
	}
	g.farmActivate(g.nextFarmTab())
	if g.farmPanel.mode != farmShipping {
		t.Fatal("orders did not wrap to shipping")
	}
	g.openFarmPanel(farmWorkshop, -1)
	g.farmActivate(g.nextFarmTab())
	if g.farmPanel.mode != farmReceipt {
		t.Fatal("navigation did not skip unavailable pen tab")
	}
}

func TestFarmReceiptEmptyStateKeepsTabFocus(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	g.openFarmPanel(farmReceipt, -1)
	if g.farmPanel.focus != fTab+int(farmReceipt) || g.farmPanel.item != -1 || g.farmPageCount() != 1 {
		t.Fatalf("unexpected empty receipt: %+v", g.farmPanel)
	}
}
