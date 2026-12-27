package save

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// These witnesses exercise the actual integrated V7 common hooks. They
// intentionally fail if an acquisition is left at V6 until placement.
func expansionV6(t *testing.T, path string) (*r.State, RiverRevision, []byte) {
	t.Helper()
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Coins = 500
	s.Wood = 50
	s.Economy.Bag[r.StoneItem] = 8
	s.Objects[1].Stored = 7
	i := penSaveIndex(t, s, r.Coop)
	s.Player = s.Objects[i].Door().Center()
	if !s.BuyAnimal(i) || s.Version != 6 {
		t.Fatal("expected actual V6 purchase")
	}
	s.Player = s.Objects[1].Door().Center()
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, rev, raw
}

func TestExpansionStockOnlySiloVersionBeforePlacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock-only.json")
	s, rev, raw := expansionV6(t, path)
	coins := s.Coins
	if s.Silo != nil || s.Warehouse != nil || s.Stock[r.Silo] != 0 {
		t.Fatal("fresh V6 contains expansion")
	}
	s.Acquire(r.Silo, false)
	if s.Version != 7 || s.Silo == nil || s.Silo.Rations != 0 || s.Silo.Auto || s.Stock[r.Silo] != 1 || s.SiloCapacity() != 0 || s.Coins != coins-120 {
		t.Fatal("stock-only acquisition did not durably version/save paid stock")
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || bytes.Equal(after, raw) {
		t.Fatal("missing V7 write", err)
	}
	next, nextRev, err := OpenRiverObserved(path)
	if err != nil || nextRev != rev || next.Version != 7 || next.Stock[r.Silo] != 1 || next.Coins != coins-120 || next.Silo == nil || next.Silo.Rations != 0 || next.SiloCapacity() != 0 {
		t.Fatal("stock-only V7 reload", err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, after) {
		t.Fatal("read modified saved stock")
	}
}

func TestExpansionWarehouseV6PreviewAcquireAndSharedReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "warehouse.json")
	s, rev, raw := expansionV6(t, path)
	old, oldRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	item := r.SeedItem(r.CropWheat)
	q := s.QuoteWarehouseAction(1, r.WarehouseDeposit, item, 5)
	if !q.Enabled || s.Version != 6 || s.Warehouse != nil {
		t.Fatal("V6 preview migrated")
	}
	ticket, err := s.BeginWarehouseAction(1, r.WarehouseDeposit, item, 5)
	if err != nil {
		t.Fatal(err)
	}
	ticket.Cancel()
	if _, err = s.CommitWarehouseAction(ticket); err == nil || s.Version != 6 || s.Warehouse != nil || s.BagQty(item) != 12 {
		t.Fatal("cancel migrated or transferred")
	}
	unchanged, _ := os.ReadFile(path)
	if !bytes.Equal(raw, unchanged) {
		t.Fatal("preview wrote primary")
	}
	coins := s.Coins
	s.Acquire(r.Shed, false)
	if s.Version != 7 || s.Warehouse == nil || s.Stock[r.Shed] != 1 || s.Coins != coins-r.WarehouseBuildPrice || s.WarehouseCapacity() != 36 {
		t.Fatal("warehouse stock-only marker")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	old.Coins++
	if err = SaveRiverObserved(path, old, &oldRev); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatal("old V6 CAS", err)
	}
	unchanged, _ = os.ReadFile(path)
	if !bytes.Equal(before, unchanged) {
		t.Fatal("old writer changed stock-only")
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != 7 || s.Stock[r.Shed] != 1 || s.Coins != coins-r.WarehouseBuildPrice || s.WarehouseCapacity() != 36 {
		t.Fatal("warehouse stock-only reload", err)
	}
	i := -1
	for row := 70; row <= 120 && i < 0; row++ {
		for col := 70; col <= 160; col++ {
			o := r.Object{Kind: r.Shed, Foot: r.At(row, col)}
			if s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				t.Fatal("real placement changed")
			}
			i = s.Index(o.Foot)
			break
		}
	}
	if i < 3 || s.Objects[i].WarehouseID == 0 || s.Objects[i].WarehouseLevel != 1 || s.WarehouseCapacity() != 72 {
		t.Fatal("shared hook failed identity/capacity")
	}
	s.Player = s.Objects[1].Door().Center()
	tk, err := s.BeginWarehouseAction(1, r.WarehouseDeposit, item, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitWarehouseAction(tk); err != nil {
		t.Fatal(err)
	}
	s.Player = s.Objects[i].Door().Center()
	tk, err = s.BeginWarehouseAction(i, r.WarehouseWithdraw, item, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitWarehouseAction(tk); err != nil {
		t.Fatal(err)
	}
	if s.WarehouseQty(item) != 3 || s.BagQty(item) != 9 || s.Objects[1].Stored != 7 || s.Objects[i].Stored != 0 {
		t.Fatal("shared goods or legacy wood lost")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	next, _, err := OpenRiverObserved(path)
	if err != nil || next.Version != 7 || next.WarehouseQty(item) != 3 || next.BagQty(item) != 9 || next.WarehouseCapacity() != 72 || next.Objects[1].Stored != 7 || next.Objects[i].WarehouseID != s.Objects[i].WarehouseID {
		t.Fatal("V7 reload", err)
	}
}
