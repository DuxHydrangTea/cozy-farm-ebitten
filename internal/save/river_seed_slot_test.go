package save

import (
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"testing"
)

func TestRiverSeedBindingsSurviveObservedSaveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-seed.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.BuySeeds(r.CropTomato, 1) || !s.EquipSeed(r.CropTomato, 2) {
		t.Fatal("setup")
	}
	if s.Use(r.Sow, r.At(59, 94), r.At(0, 1), 0) != 1 {
		t.Fatal("sow last tomato")
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.SeedSlot(r.CropWheat) != 6 || reopened.SeedSlot(r.CropTomato) != 2 || reopened.BagQty(r.SeedItem(r.CropTomato)) != 0 || reopened.BagQty(r.SeedItem(r.CropWheat)) != 12 || reopened.Coins != 97 || reopened.Fields[r.At(59, 94).ID()].Crop != r.CropTomato {
		t.Fatal("save restored wrong seed balance, binding or field")
	}
}
