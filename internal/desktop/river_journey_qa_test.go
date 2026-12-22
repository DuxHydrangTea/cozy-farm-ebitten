package desktop

import (
	"path/filepath"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverEndToEndOrderShipmentGuardedSave(t *testing.T) {
	g := farmCheckGame()
	if err := qaRunRiverOrderSaveJourney(g, filepath.Join(t.TempDir(), "river-v1.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRiverEndToEndRecoversFromNoCoinsSeedsOrFeed(t *testing.T) {
	g := farmCheckGame()
	if err := qaRunRiverZeroResourceJourney(g); err != nil {
		t.Fatal(err)
	}
}

func TestRiverSeedRecoveryHintStaysContextualAndReadOnly(t *testing.T) {
	s := r.New()
	if text := riverSeedRecoveryHint(s); text != "" {
		t.Fatal("normal farm shouldn't be shown recovery advice:", text)
	}
	s.Coins = 0
	clear(s.Economy.Bag)
	check := func(fragment string) {
		t.Helper()
		if text := riverSeedRecoveryHint(s); !strings.Contains(text, fragment) {
			t.Fatalf("expected %q in %q", fragment, text)
		}
	}
	check("Cắt cỏ lấy cám")
	check("1 lần/ngày")
	if s.BagQty(r.RationItem) != 0 || s.Coins != 0 || s.ShipmentValue() != 0 {
		t.Fatal("hint gave resources")
	}
	s.Economy.Bag[r.RationItem] = 2
	check("nạp cám")
	s.Economy.Bag[r.EggItem] = 1
	check("Có đồ bán trong túi")
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("fixture shipment could not be queued")
	}
	check("Giỏ đã có hàng")
	s.Economy.Bag[r.SeedItem(r.CropWheat)] = 1
	if text := riverSeedRecoveryHint(s); text != "" {
		t.Fatal("existing seeds should suppress this help:", text)
	}
}

func TestRiverEndToEndRecoversLegacyFarmWithoutStarterAnimals(t *testing.T) {
	g := farmCheckGame()
	if err := qaRunLegacyRiverRecoveryJourney(g, filepath.Join(t.TempDir(), "legacy-v1.json")); err != nil {
		t.Fatal(err)
	}
}
