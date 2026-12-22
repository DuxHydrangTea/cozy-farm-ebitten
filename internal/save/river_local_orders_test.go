package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestLocalOrderSaveOptionalAndReplayIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("localOrders")) {
		t.Fatal("pre-order schema fixture", err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.LocalOrders != nil || !s.LocalOrder().Available {
		t.Fatal("optional record rejected", err)
	}
	wheat := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[wheat] = 4
	if !s.Ship(wheat, 1) || !s.FulfillLocalOrder(0) {
		t.Fatal("fixture handoff and pending basket")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Economy.Bag[r.EggItem], s.Economy.Bag[r.MilkItem] = 2, 1
	if s.Coins != 122 || s.ShipQty(wheat) != 1 || s.LocalOrder().Available ||
		s.FulfillLocalOrder(0) || s.FulfillLocalOrder(1) || s.Coins != 122 {
		t.Fatal("reload lost day hold, shipment, or credited twice")
	}
	s.Advance(r.Day)
	if s.Coins != 128 || s.Economy.LastPayment != 6 || !s.FulfillLocalOrder(1) || s.Coins != 150 ||
		s.Economy.LatestReceipt == nil || s.Economy.LatestReceipt.Total != 6 {
		t.Fatal("next care day or basket settlement failed")
	}
}

func TestLocalOrderLegacySaveHasDayOneOfferWithoutOrderWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.json")
	old := r.New()
	old.Economy = nil
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := OpenRiver(path)
	if err != nil || got.Economy == nil || got.Economy.LocalOrders != nil || got.LocalOrder().Sequence != 0 || !got.LocalOrder().Available {
		t.Fatal("old economy migration did not preserve optional default", err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, raw) {
		t.Fatal("reading old save altered it", err)
	}
}
