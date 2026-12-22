package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverFarmGridArrowPrefersSameRowOverFilter(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	for _, it := range []r.FarmItem{r.EggItem, r.MilkItem} {
		s.Economy.Bag[it] = 1
	}
	g.openFarmPanel(farmShipping, -1)
	g.farmActivate(fShipFilter + int(shipAvailable))
	g.farmActivate(fCell)
	if g.farmPanel.item != r.EggItem || g.farmPanel.focus != fCell {
		t.Fatal("fixture first card was not egg")
	}
	g.farmNavigate(1, 0)
	if g.farmPanel.item != r.MilkItem || g.farmPanel.focus != fCell+1 || s.BagQty(r.EggItem) != 1 || s.BagQty(r.MilkItem) != 1 {
		t.Fatal("right moved to a filter or enacted a transaction", g.farmPanel)
	}
	g.farmNavigate(-1, 0)
	if g.farmPanel.item != r.EggItem || g.farmPanel.focus != fCell {
		t.Fatal("left didn't reverse item navigation")
	}
	g.farmNavigate(0, -1)
	if g.farmPanel.focus < fShipFilter || g.farmPanel.focus >= fShipFilter+len(shipFilterLabels) {
		t.Fatal("up at gallery boundary no longer reached filter", g.farmPanel.focus)
	}
}

func TestRiverFarmGridMovesToNearestCellInShortRow(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	for _, it := range []r.FarmItem{r.EggItem, r.MilkItem, r.ProduceItem(r.CropWheat), r.ProduceItem(r.CropTomato), r.ProduceItem(r.CropCarrot)} {
		s.Economy.Bag[it] = 1
	}
	g.openFarmPanel(farmShipping, -1)
	g.farmActivate(fShipFilter + int(shipAvailable))
	items := g.farmGridItems()
	if len(items) != 5 {
		t.Fatal("fixture did not produce two rows")
	}
	g.farmActivate(fCell + 3)
	g.farmNavigate(0, 1)
	if g.farmPanel.focus != fCell+4 || g.farmPanel.item != items[4] {
		t.Fatal("down into short row didn't find closest item")
	}
	g.farmNavigate(0, -1)
	if g.farmPanel.focus != fCell || g.farmPanel.item != items[0] {
		t.Fatal("up from short row didn't return same-column item")
	}
	g.openFarmPanel(farmShop, -1)
	g.farmActivate(fCell)
	g.farmNavigate(1, 0)
	if g.farmPanel.focus != fCell+1 || g.farmPanel.pick != r.CropTomato {
		t.Fatal("seed grid didn't move horizontally from wheat to tomato")
	}
}

func TestRiverReceiptGridNavigationDoesNotActOnHistory(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	for _, it := range []r.FarmItem{r.EggItem, r.MilkItem} {
		s.Economy.Bag[it] = 1
		if !s.Ship(it, 1) {
			t.Fatal("fixture could not queue goods")
		}
	}
	s.Advance(r.Day)
	before := s.Coins
	rec := s.Economy.LatestReceipt
	g.openFarmPanel(farmReceipt, -1)
	g.farmActivate(fCell)
	g.farmNavigate(1, 0)
	if g.farmPanel.focus != fCell+1 || g.farmPanel.item != r.MilkItem || s.Coins != before || s.Economy.LatestReceipt != rec || s.ShipmentValue() != 0 {
		t.Fatal("receipt navigation left the row or changed completed shipment")
	}
}
