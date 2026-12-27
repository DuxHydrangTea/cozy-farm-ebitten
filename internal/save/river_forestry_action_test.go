package save

import (
	"bytes"
	"path/filepath"
	"reflect"
	"testing"

	c "cozyfarm.local/golang/content/river"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverForestryActualActionsV7ToV8Roundtrip(t *testing.T) {
	fx.Activate(t)
	s := forestryLegacyFixture(t, 7)
	path := filepath.Join(t.TempDir(), "slot.json")
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw := penSaveFileBytes(t, path)
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	record := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, write, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	do := func(s *r.State, req r.TreeActionRequest) r.TreeActionResult {
		t.Helper()
		q, err := s.BeginTreeAction(req)
		if err != nil {
			quote, _ := s.QuoteTreeAction(req)
			t.Fatal(quote, err)
		}
		out, err := s.CommitTreeAction(q)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run := func(s *r.State) r.TreeView {
		t.Helper()
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("enter")
		}
		for _, f := range c.Active().Town.Fixtures {
			if f.Service == "seed_shop" {
				s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
				break
			}
		}
		do(s, r.TreeActionRequest{Action: r.TreeBuy, Species: "tree.oak", Quantity: 2})
		s.Player = r.TownExit().Center()
		if !s.TryTravel() {
			t.Fatal("leave")
		}
		for row := 70; row <= 93; row++ {
			for col := 108; col <= 136; col++ {
				req := r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak", ToCell: r.At(row, col)}
				if _, err := s.QuoteTreeAction(req); err != nil {
					continue
				}
				v := do(s, req).Tree
				s.Advance(r.Day)
				got, _ := s.TreeView(v.ID)
				if s.Version != 8 || s.TreeStock("tree.oak") != 1 || got.ID != 1 || got.Stage != r.TreeYoung {
					t.Fatal("actual V8 planting", got)
				}
				return got
			}
		}
		t.Fatal("no legal planting")
		return r.TreeView{}
	}
	a, b := run(s), run(web)
	if a != b {
		t.Fatal("native/web actions diverged", a, b)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	if err = write(web); err != nil {
		t.Fatal(err)
	}
	native, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*r.State{native, w} {
		v, ok := x.TreeView(a.ID)
		if !ok || v != a || !reflect.DeepEqual(x.Forestry, s.Forestry) || x.Version != 8 || !reflect.DeepEqual(x.Warehouse, s.Warehouse) {
			t.Fatal("actual expansion reload mismatch")
		}
	}
}
