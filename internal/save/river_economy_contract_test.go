package save

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"os"
	"path/filepath"
	"testing"
)

func TestEconomyContractOldSaveAndSequenceRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s := r.New()
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("transactionSeq")) {
		t.Fatal("old format fixture", err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.TransactionSeq != 0 || s.Coins != 100 || s.BagQty(r.SeedItem(r.CropWheat)) != 12 {
		t.Fatal("migration changed starter balance", err)
	}
	tx := r.EconomyTransaction{Outputs: []r.ItemAmount{{Item: r.OreItem, Quantity: 2}}, WoodDelta: -1, EventKind: r.EventItemObtained, SourceID: "surface-node:test"}
	ticket, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		t.Fatal(err)
	}
	event, err := s.CommitEconomyTransaction(ticket)
	if err != nil || event.Sequence != 1 {
		t.Fatal(event, err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.TransactionSeq != 1 || s.BagQty(r.OreItem) != 2 || s.Wood != 11 {
		t.Fatal("roundtrip", err)
	}
	if _, err = s.CommitEconomyTransaction(ticket); err == nil {
		t.Fatal("old ticket replayed after reload")
	}
	s.MigrateFarm()
	if s.Economy.TransactionSeq != 1 || s.BagQty(r.OreItem) != 2 {
		t.Fatal("migration replay")
	}
}
