package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverQuickSlotsReturnWithFarmWithoutReturningStock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil || s.Hotbar != (r.QuickSlots{}) {
		t.Fatalf("new farm defaults: %v", err)
	}
	s.Stock[r.Fence] = 1
	fence := r.QuickConstruction(r.Fence)
	if !s.Hotbar.Assign(s, 0, fence) || !s.Hotbar.Assign(s, 1, r.QuickMaterials) || !s.Hotbar.Assign(s, 2, r.QuickConstruction(r.Bloom)) {
		t.Fatal("could not set available links")
	}
	s.SelectedCrop, s.DebugGrowth = r.CropTomato, 60
	s.Advance(73)
	point := r.At(55, 92)
	if msg := s.Place(r.Object{Kind: r.Fence, Foot: point}, -1, true); msg != "" || s.Stock[r.Fence] != 0 {
		t.Fatalf("place final fence: %s", msg)
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	a, aRev, err := OpenRiverObserved(path)
	if err != nil || a.Hotbar != s.Hotbar || a.Hotbar[0] != fence || a.Hotbar[0].Quantity(a) != 0 ||
		a.Stock != s.Stock || a.Wood != s.Wood || a.Minutes != s.Minutes || a.SelectedCrop != r.CropWheat || a.DebugGrowth != 0 {
		t.Fatalf("resume lost binding, created stock, or saved a session-only choice: %v", err)
	}
	b, bRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Hotbar.Move(0, 2) || !b.Hotbar.Remove(1) {
		t.Fatal("independent adjusted bindings")
	}
	if err := SaveRiverObserved(path, a, &aRev); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	oldToken := bRev
	if err := SaveRiverObserved(path, b, &bRev); !errors.Is(err, ErrRiverSaveConflict) || bRev != oldToken {
		t.Fatalf("stale bindings could overwrite quick slots: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatal("stale quick change rewrote primary")
	}
	got, gRev, err := OpenRiverObserved(path)
	if err != nil || got.Hotbar != a.Hotbar || got.Stock != a.Stock || got.Hotbar[2] != fence || gRev != aRev {
		t.Fatalf("did not retain authoritative moved/depleted binding: %v", err)
	}
	for i := range r.QuickSlotCount {
		got.Hotbar.Remove(i)
	}
	if err := SaveRiverObserved(path, got, &gRev); err != nil {
		t.Fatal(err)
	}
	bare, err := os.ReadFile(path)
	if err != nil || bytes.Contains(bare, []byte("\"quickSlots\"")) {
		t.Fatalf("empty shortcuts must stay optional: %v", err)
	}
}

func TestRiverQuickSlotsOldAndMalformedOptionalData(t *testing.T) {
	s := r.New()
	raw, err := json.Marshal(s)
	if err != nil || bytes.Contains(raw, []byte("\"quickSlots\"")) {
		t.Fatalf("old-compatible format: %v", err)
	}
	fence := r.QuickConstruction(r.Fence)
	for _, tc := range []struct {
		name, data string
		want       r.QuickSlots
	}{
		{"old slot absent", "", r.QuickSlots{}},
		{"null", "null", r.QuickSlots{}},
		{"not a slot array", "\"oops\"", r.QuickSlots{}},
		{"length short", "[1,1]", r.QuickSlots{}},
		{"length long", "[1,1,1,1]", r.QuickSlots{}},
		{"duplicate keeps first", fmt.Sprintf("[%d,%d,1]", fence, fence), r.QuickSlots{fence, 0, r.QuickMaterials}},
		{"unsupported oversized and wrong type", "[65535,65536,\"1\"]", r.QuickSlots{}},
		{"negative clears only that slot", "[-1,1,0]", r.QuickSlots{0, r.QuickMaterials, 0}},
		{"protected core building is not eligible", "[2,4,1]", r.QuickSlots{0, 0, r.QuickMaterials}},
		{"warehouse model newly eligible without migration", "[2,3,1]", r.QuickSlots{0, r.QuickConstruction(r.Shed), r.QuickMaterials}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data map[string]json.RawMessage
			if err := json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			if tc.data != "" {
				data["quickSlots"] = json.RawMessage(tc.data)
			}
			b, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(t.TempDir(), "river-v1.json")
			if err := os.WriteFile(p, b, 0600); err != nil {
				t.Fatal(err)
			}
			got, _, err := OpenRiverObserved(p)
			if err != nil || got.Hotbar != tc.want || got.Version != s.Version || got.Warehouse != nil || got.Stock != s.Stock || got.Wood != s.Wood || got.Coins != s.Coins {
				t.Fatalf("optional preference corrupted farm or wrong links for %q: %v", tc.data, err)
			}
		})
	}
}

func TestRiverQuickSlotsNormalizeProgrammaticIDsBeforeWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Hotbar = r.QuickSlots{r.QuickMaterials, r.QuickMaterials, 65000}
	if err := SaveRiverObserved(path, s, &rev); err != nil || s.Hotbar != (r.QuickSlots{r.QuickMaterials}) {
		t.Fatalf("save did not sanitize optional quick links: %+v, %v", s.Hotbar, err)
	}
}
