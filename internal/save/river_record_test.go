package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

type memoryRiverRecord struct {
	primary, legacy []byte
	writeErr        error
}

func (m *memoryRiverRecord) Read() ([]byte, []byte, error) {
	return bytes.Clone(m.primary), bytes.Clone(m.legacy), nil
}

func (m *memoryRiverRecord) CompareAndSwap(observed, next, newLegacy []byte) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	if (m.primary == nil) != (observed == nil) || !bytes.Equal(m.primary, observed) {
		return ErrRiverSaveConflict
	}
	m.primary = bytes.Clone(next)
	if m.legacy == nil {
		m.legacy = bytes.Clone(newLegacy)
	}
	return nil
}

func TestRiverRecordRoundTripAndStaleWriter(t *testing.T) {
	m := &memoryRiverRecord{}
	a, saveA, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	b, saveB, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	a.Coins += 17
	if err := saveA(a); err != nil {
		t.Fatal(err)
	}
	if err := saveB(b); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatalf("stale writer error = %v", err)
	}
	a.Coins += 3
	if err := saveA(a); err != nil {
		t.Fatal(err)
	}
	reloaded, _, err := OpenRiverRecord(m)
	if err != nil || reloaded.Coins != a.Coins {
		t.Fatalf("reload failed: %v", err)
	}
}

func TestRiverRecordBadDataDoesNotOpen(t *testing.T) {
	for _, m := range []*memoryRiverRecord{
		{primary: []byte("invalid")},
		{primary: []byte{}},
		{legacy: []byte("orphan")},
		{primary: bytes.Repeat([]byte(" "), RiverRecordLimit+1)},
	} {
		original := bytes.Clone(m.primary)
		state, writer, err := OpenRiverRecord(m)
		if state != nil || writer != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(original, m.primary) {
			t.Fatalf("opened invalid slot or altered it: %v", err)
		}
	}
}

func TestRiverRecordWriteFailureDoesNotAdvanceObservation(t *testing.T) {
	ioErr := errors.New("quota exceeded")
	m := &memoryRiverRecord{writeErr: ioErr}
	state, writer, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer(state); !errors.Is(err, ioErr) || m.primary != nil {
		t.Fatalf("failed write mutated record: %v", err)
	}
	m.writeErr = nil
	if err := writer(state); err != nil {
		t.Fatalf("retry used a revision that was not committed: %v", err)
	}
}

func TestRiverRecordRejectsInvalidNewState(t *testing.T) {
	m := &memoryRiverRecord{}
	_, writer, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	state := river.New()
	state.Level = 5
	if err := writer(state); err == nil || m.primary != nil {
		t.Fatalf("invalid state committed: %v", err)
	}
}

// The browser backend uses the same validated State as desktop. Actual
// kitchen and journal acquisitions survive the new v3 room and CAS round
// trips; furnishings never invent a journal discovery or reset a reward.
func TestRiverRecordInteriorV4KitchenJournalCrossSave(t *testing.T) {
	m := &memoryRiverRecord{}
	s, write, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	p := river.At(59, 94)
	s.Fields[p.ID()] = river.Plot{Planted: true, Crop: river.CropWheat, Growth: 1, Moist: 90}
	if s.Use(river.Reap, p, river.At(0, 1), 0) != 1 || s.Collection == nil || s.Collection.Cursor != 1 {
		t.Fatal("actual harvest journal")
	}
	s.Economy.Bag[river.EggItem] = 2 // disposable stocked ingredient
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	old, stale, err := OpenRiverRecord(m)
	if err != nil || old.Version != 1 || old.Interior != nil {
		t.Fatal("v1 old tab", err)
	}
	s.Player = river.FarmTownGate().Center()
	if !s.TryTravel() || s.Version != 2 {
		t.Fatal("v2 town")
	}
	s.Player = river.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != river.KitchenChef {
		t.Fatal("chef", id)
	}
	s.Player = river.At(13, 24).Center()
	job, err := s.PreviewKitchenStart(river.CookingOmelette, []river.FarmItem{river.EggItem}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(job); err != nil {
		t.Fatal(err)
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	s, write, err = OpenRiverRecord(m)
	if err != nil || s.Version != river.AffinitySaveVersion || len(s.KitchenJobs()) != 1 || s.Collection.Cursor != 1 {
		t.Fatal("v4 queue reload", err)
	}
	jobs := s.KitchenJobs()
	journal, err := json.Marshal(s.Collection)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = river.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("return")
	}
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || s.Version != river.AffinitySaveVersion || len(s.InteriorPlacements()) != 1 {
		t.Fatal("v4 interior starter")
	}
	buy, err := s.PreviewInterior(river.InteriorRequest{Operation: river.InteriorBuy, Decor: "interior.chair"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitInterior(buy); err != nil {
		t.Fatal(err)
	}
	place, err := s.PreviewInterior(river.InteriorRequest{Operation: river.InteriorPlace, Decor: "interior.chair", X: 88, Y: 116})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitInterior(place); err != nil {
		t.Fatal(err)
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	exported := bytes.Clone(m.primary)
	if err = stale(old); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(exported, m.primary) {
		t.Fatal("stale tab overwrote v4", err)
	}
	path := filepath.Join(t.TempDir(), "v3-browser-to-desktop.json")
	if err = os.WriteFile(path, exported, 0600); err != nil {
		t.Fatal(err)
	}
	desk, rev, err := OpenRiverObserved(path)
	if err != nil || !desk.InInterior() || desk.Version != river.AffinitySaveVersion || len(desk.InteriorPlacements()) != 2 || !reflect.DeepEqual(jobs, desk.KitchenJobs()) || desk.Economy.TransactionSeq != 3 {
		t.Fatal("desktop decoded v4", err)
	}
	after, _ := json.Marshal(desk.Collection)
	if !bytes.Equal(after, journal) {
		t.Fatal("furniture changed prior journal")
	}
	// Move/reclaim in the real desktop writer and reopen with the same browser
	// decoder; this is byte-format interoperability, not public asset upload.
	o := desk.InteriorPlacements()[1]
	move, err := desk.PreviewInterior(river.InteriorRequest{Operation: river.InteriorMove, PlacementID: o.ID, X: 124, Y: 116})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = desk.CommitInterior(move); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiverObserved(path, desk, &rev); err != nil {
		t.Fatal(err)
	}
	imported, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := &memoryRiverRecord{primary: imported}
	s, write, err = OpenRiverRecord(other)
	if err != nil || !s.InInterior() || s.InteriorPlacements()[1].ID != o.ID || s.InteriorPlacements()[1].X != 124 || s.Version != river.AffinitySaveVersion {
		t.Fatal("browser decoded v4 desktop state", err)
	}
	if !s.LeaveInterior() {
		t.Fatal("leave")
	}
	s.Advance(river.Day)
	s.Player = river.FarmTownGate().Center()
	if !s.TryTravel() || s.Version != river.AffinitySaveVersion {
		t.Fatal("town with interior")
	}
	s.Player = river.At(13, 24).Center()
	ready, err := s.PreviewKitchenCollect(s.KitchenJobs()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(ready); err != nil || s.BagQty(river.OmeletteItem) != 1 || len(s.KitchenJobs()) != 0 {
		t.Fatal("preserved kitchen collect", err)
	}
	if _, err = s.CommitKitchen(ready); err == nil {
		t.Fatal("duplicated kitchen collect")
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	s, _, err = OpenRiverRecord(other)
	if err != nil || !s.InTown() || s.Version != river.AffinitySaveVersion || len(s.InteriorPlacements()) != 2 || s.BagQty(river.OmeletteItem) != 1 || s.Collection.Cursor != 2 || s.Collection.Discoveries["food.omelette"].Quantity != 1 {
		t.Fatal("v4 town persisted with exactly one new cooked-food discovery", err)
	}
}

func TestRiverRecordInteriorLegacyBackupAndVersionGate(t *testing.T) {
	legacy := river.New()
	legacy.Economy = nil // real prior v1 save has no farmEconomy
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	m := &memoryRiverRecord{primary: bytes.Clone(raw)}
	s, write, err := OpenRiverRecord(m)
	if err != nil || !s.LegacyEconomyLoaded || s.Interior != nil || !bytes.Equal(raw, m.primary) {
		t.Fatal("legacy open mutated", err)
	}
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("legacy entry")
	}
	// Failure to publish cannot advance observation or alter either record.
	m.writeErr = errors.New("quota exceeded")
	if err = write(s); err == nil || m.legacy != nil || !bytes.Equal(raw, m.primary) {
		t.Fatal("failed migration write changed store")
	}
	m.writeErr = nil
	if err = write(s); err != nil || !bytes.Equal(raw, m.legacy) {
		t.Fatal("legacy backup", err)
	}
	actual := bytes.Clone(m.primary)
	for _, version := range []int{1, 2, 4} {
		bad := *s
		bad.Version = version
		malformed, err := json.Marshal(&bad)
		if err != nil {
			t.Fatal(err)
		}
		candidate := &memoryRiverRecord{primary: malformed, legacy: bytes.Clone(raw)}
		got, w, err := OpenRiverRecord(candidate)
		if got != nil || w != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(candidate.primary, malformed) || !bytes.Equal(candidate.legacy, raw) {
			t.Fatal("invalid version accepted or rewritten", version, err)
		}
	}
	bad := *s
	bad.Interior = nil
	malformed, err := json.Marshal(&bad)
	if err != nil {
		t.Fatal(err)
	}
	candidate := &memoryRiverRecord{primary: malformed}
	if got, w, err := OpenRiverRecord(candidate); got != nil || w != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(candidate.primary, malformed) {
		t.Fatal("v3 without interior", err)
	}
	if !bytes.Equal(actual, m.primary) {
		t.Fatal("valid v3 altered")
	}
}
