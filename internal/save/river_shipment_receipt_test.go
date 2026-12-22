package save

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestLatestShipmentReceiptSaveRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("latestReceipt")) {
		t.Fatal("old shape fixture", err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.LatestReceipt != nil || s.Coins != 100 {
		t.Fatal("old shape did not load", err)
	}
	s.Economy.Bag[r.EggItem], s.Economy.Bag[r.MilkItem] = 2, 1
	if !s.Ship(r.EggItem, 2) || !s.Ship(r.MilkItem, 1) {
		t.Fatal("ship")
	}
	s.Advance(r.Day)
	if s.Coins != 118 || s.Economy.LatestReceipt == nil {
		t.Fatal("settlement")
	}
	want := s.Economy.LatestReceipt
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Coins != 118 || !reflect.DeepEqual(s.Economy.LatestReceipt, want) {
		t.Fatal("receipt did not reload", err)
	}
	s.Advance(r.Day)
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Coins != 118 || s.Economy.LastPayment != 0 || !reflect.DeepEqual(s.Economy.LatestReceipt, want) {
		t.Fatal("empty dawn did not keep receipt and coin balance", err)
	}
}
