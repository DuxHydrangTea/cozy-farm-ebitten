package desktop

import (
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestShippingFilterKeepsSelectedItemAcrossMouseAndDirectionalInput(t *testing.T) {
	s := r.New()
	wheat := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[wheat] = 2
	s.Economy.Bag[r.MilkItem] = 1
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(wheat, 1) || !s.Ship(r.MilkItem, 1) {
		t.Fatal("could not stage fixture")
	}
	g := &riverGame{s: s, moving: -1}
	g.openFarmPanel(farmShipping, -1)
	if g.farmPanel.shipFilter != shipAll || g.farmPanel.item != wheat || len(g.farmGridItems()) != 5 {
		t.Fatalf("opening selection was not the first actionable item: %+v", g.farmPanel)
	}
	farmClick(t, g, fShipFilter+int(shipAvailable))
	if !slices.Equal(g.farmGridItems(), []r.FarmItem{wheat, r.EggItem}) || g.farmPanel.item != wheat {
		t.Fatalf("available filter: %+v, %v", g.farmPanel, g.farmGridItems())
	}
	g.farmNavigate(1, 0)
	g.farmActivate(g.farmPanel.focus)
	if g.farmPanel.shipFilter != shipQueued ||
		!slices.Equal(g.farmGridItems(), []r.FarmItem{wheat, r.MilkItem}) || g.farmPanel.item != wheat {
		t.Fatalf("queued filter directional change: %+v, %v", g.farmPanel, g.farmGridItems())
	}
	if s.Coins != 100 || s.ShipmentValue() != 14 {
		t.Fatal("filter changed funds or pending shipment")
	}
	farmClick(t, g, fTab+int(farmReceipt))
	for _, b := range g.farmButtons() {
		if b.id >= fShipFilter && b.id < fShipFilter+len(shipFilterLabels) {
			t.Fatal("filter controls leaked to receipt")
		}
	}
	farmClick(t, g, fTab+int(farmShipping))
	if g.farmPanel.shipFilter != shipAll {
		t.Fatal("reopened shipping retained an active filter unexpectedly")
	}
}

func TestShippingFilterTransferClampsPageAndDisarmsRepeat(t *testing.T) {
	s := r.New()
	crops := r.Crops()
	for _, c := range crops[:9] {
		item := r.ProduceItem(c)
		s.Economy.Bag[item] = 1
		if !s.Ship(item, 1) {
			t.Fatal("could not stage", item)
		}
	}
	g := &riverGame{s: s, moving: -1}
	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fShipFilter+int(shipQueued))
	farmClick(t, g, fNext)
	last, previous := r.ProduceItem(crops[8]), r.ProduceItem(crops[7])
	if g.farmPanel.page != 1 || g.farmPanel.item != last {
		t.Fatal("could not select last queued item on page 2")
	}
	farmClick(t, g, fAct+3)
	if g.farmPageCount() != 1 || g.farmPanel.page != 0 || g.farmPanel.item != previous || g.farmPanel.focus != fCell+7 {
		t.Fatalf("withdraw did not clamp selection: %+v", g.farmPanel)
	}
	g.farmActivate(g.farmPanel.focus) // repeated Enter: select, do not withdraw the adjacent item
	if s.BagQty(last) != 1 || s.ShipQty(last) != 0 || s.ShipQty(previous) != 1 || s.Coins != 100 {
		t.Fatal("withdraw or repeated Enter lost or transferred a second item")
	}
	farmClick(t, g, fShipFilter+int(shipAvailable))
	if g.farmPanel.item != last || len(g.farmGridItems()) != 1 {
		t.Fatal("available filter did not find the withdrawn item")
	}
	farmClick(t, g, fAct+1)
	g.activateShippingSend(sendConfirm)
	if len(g.farmGridItems()) != 0 || g.farmPanel.item != -1 || g.farmPanel.focus != fShipFilter+int(shipAvailable) {
		t.Fatalf("sending the last available item did not leave a safe empty state: %+v", g.farmPanel)
	}
	g.farmActivate(g.farmPanel.focus)
	if s.ShipQty(last) != 1 || s.ShipQty(previous) != 1 || s.Coins != 100 {
		t.Fatal("interacting with the empty filter mutated shipment or funds")
	}
}
