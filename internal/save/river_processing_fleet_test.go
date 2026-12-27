package save

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func processingFleetSaveFixture(t testing.TB) (*r.State, r.Cell) {
	t.Helper()
	s := r.New()
	s.Stock[r.Mill] = 1
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
				continue
			}
			i := s.Index(o.Foot)
			s.Player = o.Door().Center()
			s.Economy.Bag[r.ProduceItem(r.CropApple)] = 4
			if !s.StartLegacyBatch(i) {
				t.Fatal("legacy batch start")
			}
			s.Objects[i].Stored = 2 // old snapshots may hold a ready legacy batch while another runs
			for range 2 {
				q, err := s.PreviewStationStart(i, 1, r.CropApple, 1)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.CommitStationStart(i, q); err != nil {
					t.Fatal(err)
				}
			}
			s.Advance(45) // first ready, second working, both still escrowed
			return s, o.Foot
		}
	}
	t.Fatal("no legal mill in fixture")
	return nil, r.Cell{}
}

func moveLoadedFleetStation(t testing.TB, s *r.State, oldFoot r.Cell) r.Cell {
	t.Helper()
	i := s.Index(oldFoot)
	old := s.Objects[i]
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 130; col++ {
			dr, dc := row-oldFoot.Row, col-oldFoot.Col
			if dr < 0 {
				dr = -dr
			}
			if dc < 0 {
				dc = -dc
			}
			if dr < old.FootprintSpec().Depth+1 && dc < old.FootprintSpec().Width+1 {
				continue
			}
			candidate := r.Object{Kind: old.Kind, Foot: r.At(row, col)}
			if !s.Fits(candidate.Door().Center()) || s.Place(candidate, i, false) != "" || s.Place(candidate, i, true) != "" {
				continue
			}
			j := s.Index(candidate.Foot)
			s.Player = candidate.Door().Center()
			if s.Index(oldFoot) >= 0 || s.Objects[j].Processing != old.Processing || s.Objects[j].Work != old.Work || s.Objects[j].Stored != old.Stored {
				t.Fatal("move lost object payload")
			}
			return candidate.Foot
		}
	}
	t.Fatal("could not relocate busy loaded mill")
	return r.Cell{}
}

func readProcessingFleetSave(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProcessingFleetBusyMoveSaveAndCASRoundtrip(t *testing.T) {
	fixture, oldFoot := processingFleetSaveFixture(t)
	path := filepath.Join(t.TempDir(), "river.json")
	if err := SaveRiver(path, fixture); err != nil {
		t.Fatal(err)
	}
	raw := readProcessingFleetSave(t, path)
	native, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	oldNative, oldRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	store := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	oldWeb, oldWrite, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	jobs := fixture.ProcessingJobs(fixture.Index(oldFoot))
	oldObj := fixture.Objects[fixture.Index(oldFoot)]
	oldSeq, oldMinute, oldStock := fixture.Economy.TransactionSeq, fixture.Minutes, fixture.Stock
	oldCounter := fixture.NextProcessingStationID
	oldCoins, oldWood := fixture.Coins, fixture.Wood
	nativeFoot := moveLoadedFleetStation(t, native, oldFoot)
	webFoot := moveLoadedFleetStation(t, web, oldFoot)
	if nativeFoot != webFoot {
		t.Fatal("same save chose different valid relocation")
	}
	assertState := func(s *r.State, foot r.Cell, afterCollect bool) {
		t.Helper()
		i := s.Index(foot)
		if i < 0 {
			t.Fatal("moved station missing")
		}
		o := s.Objects[i]
		wantJobs := jobs
		wantSeq := oldSeq
		wantJuice := 0
		wantFree := 0
		wantReady := 1
		if afterCollect {
			wantJobs = jobs[1:]
			wantSeq++
			wantJuice = 1
			wantFree = 1
			wantReady = 0
		}
		if s.Version != fixture.Version || o.Processing == nil || o.Processing.StationID != oldObj.Processing.StationID || o.Processing.NextID != oldObj.Processing.NextID || s.NextProcessingStationID != oldCounter || !reflect.DeepEqual(s.ProcessingJobs(i), wantJobs) || o.Work != oldObj.Work || o.Stored != oldObj.Stored || s.Economy.TransactionSeq != wantSeq || s.Minutes != oldMinute || s.Stock != oldStock || s.Coins != oldCoins || s.Wood != oldWood || s.BagQty(r.ProduceItem(r.CropApple)) != 0 || s.BagQty(r.FruitJuiceItem) != wantJuice {
			t.Fatalf("durable state lost or replayed after move/reload: %+v", o)
		}
		fleet := s.ProcessingFleet()
		if fleet.Mill != (r.ProcessingFleetTotals{Placed: 1, Working: 1, Ready: wantReady, Free: wantFree}) || len(fleet.Stations) != 1 || fleet.Stations[0].Foot != foot || fleet.Stations[0].StationID != oldObj.Processing.StationID {
			t.Fatalf("fleet projection %+v", fleet)
		}
		if _, status := s.PreviewBuildingReturn(foot); status != r.BuildingReturnHasPayload {
			t.Fatal("busy reclaim accepted", status)
		}
	}
	assertState(native, nativeFoot, false)
	assertState(web, webFoot, false)
	if err := SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err := write(web); err != nil {
		t.Fatal(err)
	}
	currentNative, currentWeb := readProcessingFleetSave(t, path), bytes.Clone(store.primary)
	staleRev := oldRev
	oldNative.Coins++
	if err := SaveRiverObserved(path, oldNative, &oldRev); !errors.Is(err, ErrRiverSaveConflict) || oldRev != staleRev || !bytes.Equal(currentNative, readProcessingFleetSave(t, path)) {
		t.Fatal("stale native writer replaced moved jobs", err)
	}
	oldWeb.Coins++
	if err := oldWrite(oldWeb); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(currentWeb, store.primary) {
		t.Fatal("stale browser writer replaced moved jobs", err)
	}
	native, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	web, write, err = OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct {
		s    *r.State
		foot r.Cell
	}{{native, nativeFoot}, {web, webFoot}} {
		assertState(pair.s, pair.foot, false)
		i := pair.s.Index(pair.foot)
		q, err := pair.s.PreviewStationCollect(i, jobs[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pair.s.CommitStationCollect(i, q); err != nil {
			t.Fatal(err)
		}
		if _, err = pair.s.CommitStationCollect(i, q); err == nil {
			t.Fatal("collect replay")
		}
		assertState(pair.s, pair.foot, true)
	}
	if err := SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err := write(web); err != nil {
		t.Fatal(err)
	}
	native, _, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	web, _, err = OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	assertState(native, nativeFoot, true)
	assertState(web, webFoot, true)
}
