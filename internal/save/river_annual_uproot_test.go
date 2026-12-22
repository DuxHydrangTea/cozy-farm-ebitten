package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverLegacyAnnualUprootSaveReopenKeepsWetSoil(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river-v1.json")
	initial := r.New()
	initial.Economy = nil
	cell, dir := r.At(59, 94), r.At(0, 1)
	initial.Fields[cell.ID()] = r.Plot{Moist: 67, Growth: .33, Planted: true} // Old wheat without a crop ID.
	raw, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	wheat := r.SeedItem(r.CropWheat)
	oldQty, oldCoins, oldHarvest := s.BagQty(wheat), s.Coins, s.Harvest
	if !s.LegacyEconomyLoaded || !s.Fields[cell.ID()].CanUproot() || s.Use(r.Clear, cell, dir, 0) != 1 {
		t.Fatal("old wheat did not follow the new clear rules")
	}
	if err := SaveRiverObserved(p, s, &rev); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(p + riverLegacySuffix)
	if err != nil || !bytes.Equal(backup, raw) {
		t.Fatal("migration must keep original planted legacy save unchanged", err)
	}
	s, rev, err = OpenRiverObserved(p)
	if err != nil || s.Fields[cell.ID()] != (r.Plot{Moist: 67}) ||
		s.BagQty(wheat) != oldQty || s.Coins != oldCoins || s.Harvest != oldHarvest {
		t.Fatal("reopen lost the tilled soil or manufactured an uproot reward", err)
	}
	if !s.BuySeeds(r.CropTomato, 1) {
		t.Fatal("could not buy a replacement seed")
	}
	s.SelectedCrop = r.CropTomato
	if s.Use(r.Sow, cell, dir, 0) != 1 {
		t.Fatal("could not replant without tilling again")
	}
	if err := SaveRiverObserved(p, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, _, err = OpenRiverObserved(p)
	if err != nil || s.Fields[cell.ID()] != (r.Plot{Moist: 67, Planted: true, Crop: r.CropTomato}) ||
		s.BagQty(r.SeedItem(r.CropTomato)) != 0 || s.BagQty(wheat) != oldQty {
		t.Fatal("replanted crop or debited seed did not survive save/reopen", err)
	}
}
