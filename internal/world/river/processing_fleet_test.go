package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func fleetBytes(t testing.TB, s *State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func placeFleetStation(t testing.TB, s *State, kind Kind) int {
	t.Helper()
	s.Stock[kind]++
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 130; col++ {
			o := Object{Kind: kind, Foot: At(row, col)}
			if s.Fits(o.Door().Center()) && s.Place(o, -1, false) == "" && s.Place(o, -1, true) == "" {
				i := s.Index(o.Foot)
				s.Player = o.Door().Center()
				return i
			}
		}
	}
	t.Fatalf("no valid placed station kind %v", kind)
	return -1
}

func beginFleetJob(t testing.TB, s *State, i int) ProcessingJob {
	t.Helper()
	s.Player = s.Objects[i].Door().Center()
	ticket, err := s.PreviewStationStart(i, 1, CropApple, 1)
	if err != nil {
		t.Fatal(err)
	}
	job := ticket.Job()
	if _, err = s.CommitStationStart(i, ticket); err != nil {
		t.Fatal(err)
	}
	return job
}

func TestProcessingFleetIndependentPlacedStations(t *testing.T) {
	s := New()
	first := placeFleetStation(t, s, Mill)
	second := placeFleetStation(t, s, Mill)
	wind := placeFleetStation(t, s, Windmill)
	_ = placeFleetStation(t, s, Glass) // seed conversion, not a timed station
	s.Stock[Mill] += 9
	s.Stock[Windmill] += 5 // unplaced stock must not count
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropApple): 12}
	before := fleetBytes(t, s)
	fleet := s.ProcessingFleet()
	if fleet.Mill != (ProcessingFleetTotals{Placed: 2, Free: 4}) || fleet.Windmill != (ProcessingFleetTotals{Placed: 1, Free: 2}) || len(fleet.Stations) != 3 {
		t.Fatalf("placed capacity %+v", fleet)
	}
	for _, row := range fleet.Stations {
		if row.StationID != "" {
			t.Fatal("idle view allocated identity", row)
		}
	}
	fleet.Stations[0].Free = 99
	fleet.Stations[0].Foot = Cell{999, 999}
	if s.NextProcessingStationID != 0 || !bytes.Equal(before, fleetBytes(t, s)) || s.ProcessingFleet().Stations[0].Free != 2 {
		t.Fatal("fleet read changed world or returned an alias")
	}
	start := s.Minutes
	j0 := beginFleetJob(t, s, first)
	j1 := beginFleetJob(t, s, first)
	j2 := beginFleetJob(t, s, second)
	j3 := beginFleetJob(t, s, wind)
	if j0.StartMinute != start || j1.StartMinute != j0.ReadyMinute || j2.StartMinute != start || j3.StartMinute != start || j0.ReadyMinute != start+45 || j2.ReadyMinute != j0.ReadyMinute || j3.ReadyMinute != j0.ReadyMinute {
		t.Fatal("stations are not independent, or queue order changed", j0, j1, j2, j3)
	}
	ids := map[string]bool{}
	for _, row := range s.ProcessingFleet().Stations {
		if row.StationID == "" || ids[row.StationID] {
			t.Fatal("duplicate durable identity", row)
		}
		ids[row.StationID] = true
	}
	fleet = s.ProcessingFleet()
	if fleet.Mill != (ProcessingFleetTotals{Placed: 2, Working: 2, Waiting: 1, Free: 1}) || fleet.Windmill != (ProcessingFleetTotals{Placed: 1, Working: 1, Free: 1}) || s.BagQty(ProduceItem(CropApple)) != 4 {
		t.Fatalf("working fleet %+v", fleet)
	}
	s.Player = s.Objects[first].Door().Center()
	before = fleetBytes(t, s)
	if _, err := s.PreviewStationStart(first, 1, CropApple, 1); !errors.Is(err, ErrProcessingFull) || !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("third job accepted or mutated queue", err)
	}
	s.Advance(45)
	fleet = s.ProcessingFleet()
	if fleet.Mill != (ProcessingFleetTotals{Placed: 2, Working: 1, Ready: 2, Free: 1}) || fleet.Windmill != (ProcessingFleetTotals{Placed: 1, Ready: 1, Free: 1}) {
		t.Fatalf("ready fleet %+v", fleet)
	}
	collect, err := s.PreviewStationCollect(first, j0.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(first, collect); err != nil {
		t.Fatal(err)
	}
	fleet = s.ProcessingFleet()
	if fleet.Mill != (ProcessingFleetTotals{Placed: 2, Working: 1, Ready: 1, Free: 2}) || fleet.Windmill != (ProcessingFleetTotals{Placed: 1, Ready: 1, Free: 1}) || len(s.ProcessingJobs(second)) != 1 || len(s.ProcessingJobs(wind)) != 1 || s.BagQty(FruitJuiceItem) != 1 {
		t.Fatalf("collection leaked across stations: %+v", fleet)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func findFleetMove(t testing.TB, s *State, i int) Object {
	t.Helper()
	old := s.Objects[i]
	width, depth := old.FootprintSpec().Width, old.FootprintSpec().Depth
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 130; col++ {
			if abs(col-old.Foot.Col) < width+1 && abs(row-old.Foot.Row) < depth+1 {
				continue
			}
			candidate := Object{Kind: old.Kind, Foot: At(row, col)}
			if s.Fits(candidate.Door().Center()) && s.Place(candidate, i, false) == "" {
				return candidate
			}
		}
	}
	t.Fatal("no valid different-foot move")
	return Object{}
}

func TestProcessingBusyMovePreservesIdentityEscrowAndLegacyLane(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropApple): 8}
	if !s.StartLegacyBatch(i) {
		t.Fatal("legacy start")
	}
	s.Objects[i].Stored = 2 // supported legacy ready+running combination
	first := beginFleetJob(t, s, i)
	oldStart, err := s.PreviewStationStart(i, 1, CropApple, 1)
	if err != nil {
		t.Fatal(err)
	}
	oldFoot := s.Objects[i].Foot
	oldQueue := s.Objects[i].Processing
	oldJobs := s.ProcessingJobs(i)
	oldWood, oldCoins, oldStock, oldMinute, oldSeq := s.Wood, s.Coins, s.Stock, s.Minutes, s.Economy.TransactionSeq
	before := fleetBytes(t, s)
	blocked := Object{Kind: Mill, Foot: s.Objects[0].Foot}
	if why := s.Place(blocked, i, true); why == "" || !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("blocked move accepted/changed state", why)
	}
	candidate := findFleetMove(t, s, i)
	if !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("move previews modified durable world")
	}
	if why := s.Place(candidate, i, true); why != "" {
		t.Fatal(why)
	}
	if s.Index(oldFoot) >= 0 {
		t.Fatal("old disjoint footprint still occupied")
	}
	i = s.Index(candidate.Foot)
	s.Player = candidate.Door().Center()
	if s.Objects[i].Processing != oldQueue || !reflect.DeepEqual(s.ProcessingJobs(i), oldJobs) || s.NextProcessingStationID != 1 || s.Objects[i].Work != 6 || s.Objects[i].Stored != 2 || s.Wood != oldWood || s.Coins != oldCoins || s.Stock != oldStock || s.Minutes != oldMinute || s.Economy.TransactionSeq != oldSeq {
		t.Fatal("move dropped or changed payload/escrow/clock")
	}
	before = fleetBytes(t, s)
	if _, err = s.CommitStationStart(i, oldStart); !errors.Is(err, ErrProcessingStale) || !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("old start accepted after move", err)
	}
	second := beginFleetJob(t, s, i)
	if second.StartMinute != first.ReadyMinute {
		t.Fatal("serial order changed after relocation")
	}
	s.Advance(45)
	oldCollect, err := s.PreviewStationCollect(i, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldJobs = s.ProcessingJobs(i)
	before = fleetBytes(t, s)
	returnFoot := Object{Kind: Mill, Foot: oldFoot}
	if why := s.Place(returnFoot, i, false); why != "" || !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("return preview", why)
	}
	if why := s.Place(returnFoot, i, true); why != "" {
		t.Fatal("return move", why)
	}
	i = s.Index(oldFoot)
	s.Player = returnFoot.Door().Center()
	if s.Objects[i].Processing != oldQueue || !reflect.DeepEqual(s.ProcessingJobs(i), oldJobs) {
		t.Fatal("ready/working jobs lost after move back")
	}
	before = fleetBytes(t, s)
	if _, err = s.CommitStationCollect(i, oldCollect); !errors.Is(err, ErrProcessingStale) || !bytes.Equal(before, fleetBytes(t, s)) {
		t.Fatal("old collect accepted after move back", err)
	}
	if _, status := s.PreviewBuildingReturn(oldFoot); status != BuildingReturnHasPayload {
		t.Fatal("busy payload reclaim admitted", status)
	}
	fresh, err := s.PreviewStationCollect(i, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, fresh); err != nil || s.BagQty(FruitJuiceItem) != 1 || len(s.ProcessingJobs(i)) != 1 {
		t.Fatal("fresh collect", err)
	}
	if _, err = s.CommitStationCollect(i, fresh); err == nil {
		t.Fatal("collect replay")
	}
	if err = s.Validate(); err != nil {
		t.Fatal(err)
	}
}
