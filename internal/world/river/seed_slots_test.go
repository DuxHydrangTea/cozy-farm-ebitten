package river

import (
	"encoding/json"
	"testing"
)

func TestSeedSlotIdentityAllSpecies(t *testing.T) {
	s := New()
	for _, c := range Crops() {
		id := QuickSeed(c)
		got, ok := id.Seed()
		if !ok || got != c || id.Quantity(s) != s.BagQty(SeedItem(c)) {
			t.Fatalf("bad ID %d", c)
		}
		if _, construction := id.Construction(); construction {
			t.Fatal("seed aliases construction")
		}
	}
	for _, id := range []QuickItemID{QuickEmpty, QuickMaterials, QuickConstruction(Fence), quickSeedBase - 1, quickSeedBase + 256, 65535} {
		if _, ok := id.Seed(); ok {
			t.Fatal("bad seed accepted")
		}
	}
}
func TestSeedSlotsKeepLinksAndCountsAcrossSave(t *testing.T) {
	s := New()
	if !s.Hotbar.Assign(s, 0, QuickConstruction(Fence)) || !s.BuySeeds(CropTomato, 5) || !s.BuySeeds(CropCarrot, 3) {
		t.Fatal("setup")
	}
	if s.SeedSlot(CropWheat) != 2 || s.SeedSlot(CropTomato) != 7 || s.SeedSlot(CropCarrot) != 8 {
		t.Fatal(s.Hotbar)
	}
	if !s.BuySeeds(CropCorn, 1) || s.SeedSlot(CropCorn) != 0 || s.Hotbar[0] != QuickConstruction(Fence) {
		t.Fatal("auto pin evicted an existing link")
	}
	if !s.EquipSeed(CropTomato, 2) || s.SeedSlot(CropWheat) != 7 || s.SeedSlot(CropTomato) != 2 {
		t.Fatal("did not swap pinned species")
	}
	if !s.EquipSeed(CropCorn, 0) || s.PrimarySeed() != CropCorn || s.SeedSlot(CropTomato) != 0 || s.BagQty(SeedItem(CropTomato)) != 5 {
		t.Fatal("full bar lost stock on equip")
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var got State
	if err = json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.PrimarySeed() != CropCorn || got.Hotbar != s.Hotbar || got.BagQty(SeedItem(CropWheat)) != 12 || got.BagQty(SeedItem(CropTomato)) != 5 {
		t.Fatal("wrong after reopen")
	}
	for _, bad := range []string{`{}`, `{"seedPocket":"junk"}`, `{"seedPocket":9999}`, `{"seedPocket":95}`} {
		var legacy State
		if err := json.Unmarshal([]byte(bad), &legacy); err != nil || legacy.PrimarySeed() != CropWheat {
			t.Fatal("legacy seed defaults", bad, err)
		}
	}
}
