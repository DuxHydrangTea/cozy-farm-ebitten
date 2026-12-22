package save

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverInventorySaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	ref := r.InventoryRef{}
	found := false
	for i, obj := range s.Objects {
		if obj.Kind == r.Shed {
			ref, found = s.InventoryShedRef(i)
			if found {
				s.Player = obj.Door().Center()
				s.Objects[i].Stored = 8
			}
			break
		}
	}
	if !found || s.Wood != 12 {
		t.Fatal("unexpected Riverside fixture")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.PreviewInventoryTransfer(ref, r.InventoryDeposit, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CommitInventoryTransfer(q); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("transfer wrote the profile before an explicit save", err)
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	idx, exists := reopened.InventoryShed(ref)
	if !exists || reopened.Version != 1 || reopened.Wood != 7 || reopened.Objects[idx].Stored != 13 ||
		reopened.Coins != 100 || reopened.Can != 20 || reopened.Stock[r.Fence] != 14 {
		t.Fatal("save did not retain exact counts or changed unrelated stock")
	}
}
