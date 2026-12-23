package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverWorkshopBatchButtonPreviewsWithoutProcessing(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	wheat := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[wheat], s.Economy.Bag[r.MilkItem] = 7, 2
	g.openFarmPanel(farmWorkshop, -1)
	farmClick(t, g, fWorkshopBatch+1)
	if g.workshopBatchCount() != 5 || s.BagQty(wheat) != 7 || s.BagQty(r.RationItem) != 9 || s.Coins != 100 {
		t.Fatal("selecting batch changed ingredients, outputs, or wallet")
	}
	g.farmNavigate(1, 0)
	if g.farmPanel.focus != fWorkshopBatch+2 || g.workshopBatchCount() != 5 {
		t.Fatal("directional focus did not stay on batch row", g.farmPanel.focus)
	}
	g.farmNavigate(-1, 0)
	if g.farmPanel.focus != fWorkshopBatch+1 {
		t.Fatal("failed to navigate back", g.farmPanel.focus)
	}
	g.farmActivate(fAct + 2)
	if s.BagQty(r.MilkItem) != 2 || s.BagQty(r.CheeseItem) != 0 {
		t.Fatal("missing milk yielded a partial batch")
	}
	farmClick(t, g, fAct)
	if s.BagQty(wheat) != 2 || s.BagQty(r.RationItem) != 24 {
		t.Fatal("wheat to feed did not use 5 and yield 15")
	}
	g.farmActivate(fAct)
	if s.BagQty(wheat) != 2 || s.BagQty(r.RationItem) != 24 {
		t.Fatal("second press processed unaffordable remainder")
	}
	farmClick(t, g, fAct+3)
	g.farmActivate(fAct + 3)
	if s.BagQty(r.RationItem) != 27 {
		t.Fatal("forage inherited multiplier or ran twice")
	}
	farmClick(t, g, fAct+4)
	if !g.mapOpen || g.mapPin.pin != r.FarmTownGate() || !g.townUI.wantFeed || s.BagQty(r.RationItem) != 27 || s.Coins != 100 {
		t.Fatal("workshop must keep free fodder and direct a paid feed purchase to town without charging")
	}
}
