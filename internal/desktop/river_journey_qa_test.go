package desktop

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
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
	if strings.ContainsRune(riverSeedRecoveryHint(s), '\u2192') {
		t.Fatal("unsupported arrow in recovery hint")
	}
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

func TestRiverSeedWarehouseRecoveryUsesStockWithoutChangingAdviceState(t *testing.T) {
	g := farmCheckGame()
	if _, err := g.prepareRiverSeedWarehouseQA(filepath.Join(t.TempDir(), "legacy.json"), false); err != nil {
		t.Fatal(err)
	}
	s := g.s
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Kho: lấy 1 vật liệu") ||
		!strings.Contains(hint, "E > Gỗ") || strings.ContainsRune(hint, '\u2192') || !strings.Contains(hint, "2 xu") || !strings.Contains(hint, "1 hạt lúa mì") || strings.Contains(hint, "Dọn cây") {
		t.Fatal("missing immediate honest recovery route", hint)
	}
	after, err := json.Marshal(s)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("reading the hint must not change any saved state", err)
	}
	store := s.Index(r.At(51, 100))
	s.Wood = 1
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "bán 1 vật liệu lấy 2 xu") || strings.Contains(hint, "Kho:") {
		t.Fatal("already carried material should skip the warehouse trip", hint)
	}
	s.Wood, s.Objects[store].Stored = 0, 0
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Không còn cây/đá") || strings.Contains(hint, "Kho: lấy") {
		t.Fatal("empty warehouse must not fabricate a route", hint)
	}
	s.Objects = append(s.Objects, r.Object{Kind: r.Rock, Foot: r.At(64, 83)})
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Dọn cây/đá") {
		t.Fatal("available natural materials should keep the older valid fallback", hint)
	}
	s.Objects[store].Stored = 12
	s.Economy.Bag[r.EggItem] = 1
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Có đồ bán trong túi") {
		t.Fatal("sellable goods in the bag lost their priority", hint)
	}
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("fixture shipping")
	}
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Giỏ đã có hàng") {
		t.Fatal("already queued payout lost its priority", hint)
	}
	if !s.WithdrawShip(r.EggItem, 1) {
		t.Fatal("could not restore fixture bag")
	}
	delete(s.Economy.Bag, r.EggItem)
	plot := r.At(59, 94).ID()
	f := s.Fields[plot]
	f.Growth = 1
	s.Fields[plot] = f
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Có cây đã chín") {
		t.Fatal("ripe crop lost its priority", hint)
	}
}

func TestRiverSeedWarehouseRecoveryLegacyBackupAndActualUIFlow(t *testing.T) {
	g := farmCheckGame()
	path := filepath.Join(t.TempDir(), "legacy.json")
	revision, err := g.prepareRiverSeedWarehouseQA(path, true)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := save.SaveRiverObserved(path, g.s, &revision); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(path + ".pre-farm-economy.bak")
	if err != nil || !bytes.Equal(before, backup) {
		t.Fatal("legacy migration backup changed", err)
	}
	s, _, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	shed := s.Index(r.At(51, 100))
	if shed < 0 || s.Objects[shed].Stored != 11 || s.Wood != 0 || s.Coins != 0 || s.BagQty(r.SeedItem(r.CropWheat)) != 1 || s.ShipmentValue() != 0 {
		t.Fatal("recovered seed or actual material spend did not survive guarded reopen")
	}
	if text := riverSeedRecoveryHint(s); text != "" {
		t.Fatal("once one seed is owned, the recovery hint should disappear", text)
	}
}

func TestRiverSeedRecoveryUsesOwnedSharedSeedsReadOnly(t *testing.T) {
	s := r.New()
	s.Coins = 0
	clear(s.Economy.Bag)
	s.Warehouse = &r.WarehouseState{Goods: map[r.FarmItem]int{r.SeedItem(r.CropWheat): 1}}
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if hint := riverSeedRecoveryHint(s); !strings.Contains(hint, "Kho chung có hạt giống") || !strings.Contains(hint, "chọn Rút") {
		t.Fatal(hint)
	}
	after, err := json.Marshal(s)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("hint mutated old or shared seed stock", err)
	}
}

func TestRiverEmptySeedPickerPrioritizesActualRecoveryHint(t *testing.T) {
	g := farmCheckGame()
	if _, err := g.prepareRiverSeedWarehouseQA(filepath.Join(t.TempDir(), "legacy.json"), false); err != nil {
		t.Fatal(err)
	}
	g.farmActivate(fClose)
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	if !g.tryOpenCropPicker(true) {
		t.Fatal("G did not open seed picker")
	}
	for i, crop := range r.Crops() {
		if crop == r.CropWheat {
			g.confirmRiverCrop(i)
			break
		}
	}
	msg := g.farmPanel.message
	if !g.farmPanel.open || g.cropPicker || g.farmPanel.pick != r.CropWheat || !strings.Contains(msg, "E > Gỗ") || strings.ContainsRune(msg, '\u2192') || strings.Contains(msg, "Xem đường đến tiệm giống") {
		t.Fatal("empty seed picker did not show actual recovery:", msg)
	}
	after, err := json.Marshal(g.s)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("shortcut mutated farm", err)
	}
}
