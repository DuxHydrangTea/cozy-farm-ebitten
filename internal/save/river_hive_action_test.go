package save

import (
	"bytes"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRiverHiveActualV8ToV9TownAdvanceRoundtrip(t *testing.T) {
	fx.Activate(t)
	s := hiveLegacyFixture(t, 8)
	if s.InTown() {
		gardenLeave(t, s)
	}
	s.Coins = 500
	path := filepath.Join(t.TempDir(), "hive.json")
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw := penSaveFileBytes(t, path)
	native, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	rec := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, write, err := OpenRiverRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	do := func(s *r.State, req r.HiveActionRequest) r.HiveActionResult {
		t.Helper()
		tk, err := s.BeginHiveAction(req)
		if err != nil {
			q, _ := s.QuoteHiveAction(req)
			t.Fatal(q, err)
		}
		out, err := s.CommitHiveAction(tk)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run := func(s *r.State) r.HiveView {
		t.Helper()
		do(s, r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
		var v r.HiveView
		found := false
		for row := 70; row <= 93 && !found; row++ {
			for col := 108; col <= 136; col++ {
				req := r.HiveActionRequest{Action: r.HivePlace, ToCell: r.At(row, col)}
				if _, err := s.QuoteHiveAction(req); err == nil {
					v = do(s, req).Hive
					found = true
					break
				}
			}
		}
		if !found {
			t.Fatal("no legal hive site")
		}
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("town")
		}
		s.Advance(r.Day)
		s.Player = r.TownExit().Center()
		if !s.TryTravel() {
			t.Fatal("farm")
		}
		s.Player = v.Cell.Add(1, 0).Center()
		v = do(s, r.HiveActionRequest{Action: r.HiveCollect, HiveID: v.ID, FromCell: v.Cell}).Hive
		v = do(s, r.HiveActionRequest{Action: r.HiveUpgrade, HiveID: v.ID, FromCell: v.Cell}).Hive
		if s.Version != 9 || v.Level != 2 || v.Honey != 0 || s.BagQty(r.HoneyItem) != 3 || s.Coins != 340 {
			t.Fatal("real hive action state", v, s.Coins)
		}
		return v
	}
	a, b := run(native), run(web)
	if a != b {
		t.Fatal("native/web divergent hive", a, b)
	}
	if err = SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err = write(web); err != nil {
		t.Fatal(err)
	}
	n, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := OpenRiverRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []*r.State{n, w} {
		got, ok := v.HiveView(a.ID)
		if !ok || got != a || v.Version != 9 || !reflect.DeepEqual(v.Forestry, native.Forestry) || !reflect.DeepEqual(v.Hives, native.Hives) || v.BagQty(r.HoneyItem) != 3 {
			t.Fatal("V9 action reload", got)
		}
	}
}
