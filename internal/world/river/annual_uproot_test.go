package river

import (
	"maps"
	"testing"
)

func TestAnnualUprootPreservesMoistSoilWithoutRefundOrHarvest(t *testing.T) {
	s := New()
	p, dir := At(59, 94), At(0, 1)
	s.SelectedCrop = CropWheat
	if s.Use(Sow, p, dir, 0) != 1 || !s.BuySeeds(CropTomato, 1) {
		t.Fatal("could not sow or buy a replacement seed")
	}
	f := s.Fields[p.ID()]
	f.Moist, f.Growth = 63, .42
	s.Fields[p.ID()] = f
	bag, coins, harvest, wood, stock, can := maps.Clone(s.Economy.Bag), s.Coins, s.Harvest, s.Wood, s.Stock, s.Can
	objects := len(s.Objects)
	if !f.CanUproot() || s.Targets(Clear, p, dir, 0)[0].Status != Ready || s.Use(Clear, p, dir, 0) != 1 {
		t.Fatal("preview or Clear refused an unripe annual")
	}
	if got := s.Fields[p.ID()]; got != (Plot{Moist: 63}) {
		t.Fatalf("only the crop should be removed: %+v", got)
	}
	if !maps.Equal(bag, s.Economy.Bag) || coins != s.Coins || harvest != s.Harvest ||
		wood != s.Wood || stock != s.Stock || can != s.Can || objects != len(s.Objects) {
		t.Fatal("uprooting changed items, money, harvest, construction, water or objects")
	}
	s.SelectedCrop = CropTomato
	seed := SeedItem(CropTomato)
	if s.Use(Sow, p, dir, 0) != 1 || s.BagQty(seed) != 0 ||
		s.Fields[p.ID()] != (Plot{Moist: 63, Planted: true, Crop: CropTomato}) {
		t.Fatal("replant must use just the replacement seed on the same moist soil")
	}
}

func TestAnnualUprootNeverClearsAReadyHarvest(t *testing.T) {
	s := New()
	p, dir := At(59, 94), At(0, 1)
	f := Plot{Growth: 1, Moist: 77, Planted: true, Crop: CropTomato}
	s.Fields[p.ID()] = f
	if f.CanUproot() || s.Targets(Clear, p, dir, 0)[0].Status != Invalid || s.Use(Clear, p, dir, 0) != 0 || s.Fields[p.ID()] != f {
		t.Fatal("Clear must never consume a ripe annual")
	}
	if s.Use(Reap, p, dir, 0) != 1 || s.BagQty(ProduceItem(CropTomato)) != 1 || s.Harvest != 1 {
		t.Fatal("the original crop is still collectible after refusing Clear")
	}
}
