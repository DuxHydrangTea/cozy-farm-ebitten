package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
)

// Codec fixtures deliberately create metadata directly. These tests exercise
// durable validation, native observations and browser CAS, not TREE domain
// purchase/placement/harvest. Those get separate action-driven integration tests.
func forestryLegacyFixture(t *testing.T, version int) *r.State {
	t.Helper()
	if version <= 5 {
		return freshLegacyPenSave(t, version)
	}
	s := freshLegacyPenSave(t, 5)
	gardenLeave(t, s)
	i := penSaveIndex(t, s, r.Coop)
	s.Player = s.Objects[i].Door().Center()
	if !s.BuyAnimal(i) || s.Version != 6 {
		t.Fatal("real V6 fixture")
	}
	if version == 7 {
		if s.Acquire(r.Shed, false) != "Đã thêm vào kho xây dựng" || s.Version != 7 {
			t.Fatal("real V7 fixture")
		}
	}
	return s
}

func forestryBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func forestryCodecFixture(t *testing.T, version int) (*r.State, int) {
	t.Helper()
	s := forestryLegacyFixture(t, version)
	// Re-tag one existing whole tree in this synthetic codec fixture;
	// no player's trees or save are touched.
	for i, o := range s.Objects {
		if o.IsTree() && o.TypeID == "tree.oak" {
			s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 2, "tree.birch": 1}, NextTreeID: 1}
			s.Objects[i].PlantedTree = &r.PlantedTreeMeta{
				ID: 1, PlantedMinute: s.Minutes,
				MidDawn: s.NextDawnDay(), MatureDawn: s.NextDawnDay() + 2,
			}
			s.Version = r.ForestrySaveVersion
			if err := s.Validate(); err != nil {
				t.Fatal("invalid codec fixture", err)
			}
			return s, i
		}
	}
	t.Fatal("missing authored oak")
	return nil, -1
}

func TestRiverForestryLegacyV1ThroughV7NoMigrationOnOpen(t *testing.T) {
	fx.Activate(t)
	for version := 1; version <= 7; version++ {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			fixture := forestryLegacyFixture(t, version)
			path := filepath.Join(t.TempDir(), "legacy.json")
			if err := SaveRiver(path, fixture); err != nil {
				t.Fatal(err)
			}
			raw := penSaveFileBytes(t, path)
			native, rev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			record := &memoryRiverRecord{primary: bytes.Clone(raw)}
			web, write, err := OpenRiverRecord(record)
			if err != nil {
				t.Fatal(err)
			}
			for _, loaded := range []*r.State{native, web} {
				before := forestryBytes(t, loaded)
				if loaded.Version != version || loaded.Forestry != nil || loaded.ValidateForestry() != nil ||
					!bytes.Equal(before, forestryBytes(t, loaded)) {
					t.Fatal("legacy view created forestry data")
				}
				for _, o := range loaded.Objects {
					if o.PlantedTree != nil {
						t.Fatal("natural tree migrated")
					}
				}
			}
			if !bytes.Equal(raw, penSaveFileBytes(t, path)) || !bytes.Equal(raw, record.primary) {
				t.Fatal("reader wrote primary")
			}
			if err := SaveRiverObserved(path, native, &rev); err != nil {
				t.Fatal(err)
			}
			if err := write(web); err != nil {
				t.Fatal(err)
			}
			reloaded, _, err := OpenRiverObserved(path)
			if err != nil || reloaded.Version != version || reloaded.Forestry != nil {
				t.Fatal("ordinary save upgraded legacy slot", err)
			}
			again, _, err := OpenRiverRecord(record)
			if err != nil || again.Version != version || again.Forestry != nil {
				t.Fatal("ordinary record upgraded legacy slot", err)
			}
		})
	}
}

func TestRiverForestryV8CodecCASAndStableMarker(t *testing.T) {
	fx.Activate(t)
	old := forestryLegacyFixture(t, 7)
	path := filepath.Join(t.TempDir(), "slot.json")
	if err := SaveRiver(path, old); err != nil {
		t.Fatal(err)
	}
	raw := penSaveFileBytes(t, path)
	stale, staleRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	_, newRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	record := &memoryRiverRecord{primary: bytes.Clone(raw)}
	oldWeb, staleWrite, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	_, write, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}

	// Stock-only acquisition must be representable as V8 before placement.
	stockOnly := forestryLegacyFixture(t, 7)
	stockOnly.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 1}}
	stockOnly.Version = r.ForestrySaveVersion
	if err := SaveRiverObserved(path, stockOnly, &newRev); err != nil {
		t.Fatal(err)
	}
	if err := write(stockOnly); err != nil {
		t.Fatal(err)
	}
	first, _, err := OpenRiverObserved(path)
	if err != nil || first.Version != 8 || first.Forestry == nil || first.Forestry.Stock["tree.oak"] != 1 || first.Forestry.NextTreeID != 0 {
		t.Fatal("stock-only reload", err)
	}
	updated := penSaveFileBytes(t, path)
	stale.Coins++
	if err := SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(updated, penSaveFileBytes(t, path)) {
		t.Fatal("stale native overwrite", err)
	}
	oldWeb.Coins++
	if err := staleWrite(oldWeb); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(updated, record.primary) {
		t.Fatal("stale browser overwrite", err)
	}

	full, i := forestryCodecFixture(t, 7)
	full.Advance(3 * r.Day) // a mature tree can have a partial hit
	full.Objects[i].ChopDamage = 1
	_, newRev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	_, write, err = OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	if err = SaveRiverObserved(path, full, &newRev); err != nil {
		t.Fatal(err)
	}
	if err = write(full); err != nil {
		t.Fatal(err)
	}
	native, nrev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	web, webWrite, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(penSaveFileBytes(t, path), record.primary) {
		t.Fatal("record/native bytes differ")
	}
	for _, s := range []*r.State{native, web} {
		if s.Version != 8 || !reflect.DeepEqual(s.Forestry, full.Forestry) || !reflect.DeepEqual(s.Objects[i].PlantedTree, full.Objects[i].PlantedTree) || s.Objects[i].ChopDamage != 1 || !reflect.DeepEqual(s.Warehouse, full.Warehouse) || !reflect.DeepEqual(s.CommunityGarden, full.CommunityGarden) {
			t.Fatal("V8 snapshot lost durable data")
		}
		// Synthetic retired state: simulate all TREE stock/IDs having been
		// removed. A real terminal action is covered by the domain lane.
		s.Objects[i].PlantedTree = nil
		s.Objects[i].ChopDamage = 0
		s.Forestry.Stock = nil
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() || s.Version != 8 {
			t.Fatal("town trip downgraded V8")
		}
		s.Player = r.TownExit().Center()
		if !s.TryTravel() || s.Version != 8 {
			t.Fatal("farm return downgraded V8")
		}
	}
	if err = SaveRiverObserved(path, native, &nrev); err != nil {
		t.Fatal(err)
	}
	if err = webWrite(web); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := OpenRiverObserved(path)
	if err != nil || reopened.Version != 8 || reopened.Forestry == nil || reopened.Forestry.NextTreeID != 1 {
		t.Fatal("retired ID/marker lost", err)
	}
	wagain, _, err := OpenRiverRecord(record)
	if err != nil || wagain.Version != 8 || wagain.Forestry == nil || wagain.Forestry.NextTreeID != 1 {
		t.Fatal("retired record marker lost", err)
	}
}

func TestRiverForestryRejectMalformedWithoutWriteCapability(t *testing.T) {
	fx.Activate(t)
	cases := map[string]func(*r.State, int){
		"hidden-marker-v7":    func(s *r.State, i int) { s.Version = 7 },
		"future-version":      func(s *r.State, i int) { s.Version = 99 },
		"no-marker":           func(s *r.State, i int) { s.Forestry = nil },
		"unknown-stock":       func(s *r.State, i int) { s.Forestry.Stock["not-a-tree"] = 1 },
		"wild-stock":          func(s *r.State, i int) { s.Forestry.Stock["tree.fruit"] = 1 },
		"young-natural-stock": func(s *r.State, i int) { s.Forestry.Stock["tree.oak-young"] = 1 },
		"stock-zero":          func(s *r.State, i int) { s.Forestry.Stock["tree.oak"] = 0 },
		"stock-negative":      func(s *r.State, i int) { s.Forestry.Stock["tree.oak"] = -1 },
		"stock-over-cap":      func(s *r.State, i int) { s.Forestry.Stock["tree.oak"] = r.MaxTreeStock + 1 },
		"zero-id":             func(s *r.State, i int) { s.Objects[i].PlantedTree.ID = 0 },
		"stale-counter":       func(s *r.State, i int) { s.Forestry.NextTreeID = 0 },
		"future-plant":        func(s *r.State, i int) { s.Objects[i].PlantedTree.PlantedMinute = s.Minutes + 1 },
		"negative-plant":      func(s *r.State, i int) { s.Objects[i].PlantedTree.PlantedMinute = -1 },
		"bad-mid":             func(s *r.State, i int) { s.Objects[i].PlantedTree.MidDawn = -1 },
		"bad-mature":          func(s *r.State, i int) { p := s.Objects[i].PlantedTree; p.MatureDawn = p.MidDawn },
		"wrong-type":          func(s *r.State, i int) { s.Objects[i].TypeID = "tree.spruce" },
		"natural-type":        func(s *r.State, i int) { s.Objects[i].TypeID = "tree.oak-young" },
		"non-tree": func(s *r.State, i int) {
			s.Objects[0].PlantedTree = s.Objects[i].PlantedTree
			s.Objects[i].PlantedTree = nil
		},
		"foreign-payload":     func(s *r.State, i int) { s.Objects[i].Stored = 1 },
		"young-damage":        func(s *r.State, i int) { s.Objects[i].ChopDamage = 1 },
		"mid-damage":          func(s *r.State, i int) { s.Advance(r.Day); s.Objects[i].ChopDamage = 1 },
		"negative-damage":     func(s *r.State, i int) { s.Advance(3 * r.Day); s.Objects[i].ChopDamage = -1 },
		"mature-final-damage": func(s *r.State, i int) { s.Advance(3 * r.Day); s.Objects[i].ChopDamage = r.ForestryMatureBaseHits },
		"mature-over-damage":  func(s *r.State, i int) { s.Advance(3 * r.Day); s.Objects[i].ChopDamage = 15 },
		"duplicate-id": func(s *r.State, i int) {
			for j, o := range s.Objects {
				if j != i && o.IsTree() && o.TypeID == "tree.oak" {
					p := *s.Objects[i].PlantedTree
					s.Objects[j].PlantedTree = &p
					return
				}
			}
			t.Fatal("second authored oak absent")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s, i := forestryCodecFixture(t, 7)
			mutate(s, i)
			raw := forestryBytes(t, s)
			_ = s.ValidateForestry()
			if !bytes.Equal(raw, forestryBytes(t, s)) {
				t.Fatal("validator mutated snapshot")
			}
			path := filepath.Join(t.TempDir(), "bad.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			native, rev, err := OpenRiverForPlay(path)
			if err == nil || native != nil || rev != (RiverRevision{}) || !bytes.Equal(raw, penSaveFileBytes(t, path)) {
				t.Fatal("malformed native admitted or changed", err)
			}
			record := &memoryRiverRecord{primary: bytes.Clone(raw)}
			web, write, err := OpenRiverRecord(record)
			if web != nil || write != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(raw, record.primary) {
				t.Fatal("malformed record admitted or changed", err)
			}
		})
	}
}

// This second gate is file-independent so it runs under the actual Go WASM
// runtime as well as native. The browser JS CAS adapter is exercised later
// against the integrated game; this test does not claim Chromium coverage.
func TestRiverForestryBrowserRecordWASM(t *testing.T) {
	fx.Activate(t)
	for version := 1; version <= 7; version++ {
		s := forestryLegacyFixture(t, version)
		raw := forestryBytes(t, s)
		store := &memoryRiverRecord{primary: bytes.Clone(raw)}
		loaded, write, err := OpenRiverRecord(store)
		if err != nil || loaded.Version != version || loaded.Forestry != nil || !bytes.Equal(raw, store.primary) {
			t.Fatalf("V%d read-only record: %v", version, err)
		}
		if err := write(loaded); err != nil {
			t.Fatal(err)
		}
		fresh, _, err := OpenRiverRecord(store)
		if err != nil || fresh.Version != version || fresh.Forestry != nil {
			t.Fatal("ordinary record migration", err)
		}
	}
	legacy := forestryLegacyFixture(t, 7)
	raw := forestryBytes(t, legacy)
	store := &memoryRiverRecord{primary: bytes.Clone(raw)}
	stale, writeOld, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	_, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	s, i := forestryCodecFixture(t, 7)
	s.Advance(3 * r.Day)
	s.Objects[i].ChopDamage = 1
	s.Forestry.Stock["tree.oak"] = r.MaxTreeStock
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	current := bytes.Clone(store.primary)
	stale.Coins++
	if err = writeOld(stale); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(current, store.primary) {
		t.Fatal("stale record overwrite", err)
	}
	loaded, _, err := OpenRiverRecord(store)
	if err != nil || loaded.Version != 8 || !reflect.DeepEqual(loaded.Forestry, s.Forestry) || !reflect.DeepEqual(loaded.Objects[i].PlantedTree, s.Objects[i].PlantedTree) || loaded.Objects[i].ChopDamage != 1 {
		t.Fatal("browser V8 reload", err)
	}
	for _, v := range []int{7, 99} {
		loaded.Version = v
		bad := forestryBytes(t, loaded)
		broken := &memoryRiverRecord{primary: bytes.Clone(bad)}
		state, writer, err := OpenRiverRecord(broken)
		if state != nil || writer != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(bad, broken.primary) {
			t.Fatal("malformed version record admitted", v, err)
		}
	}
}

// Exhausted counters are valid durable history, not a reason to lose access
// to an old save. The domain allocation gate must reject creating a new ID
// at MaxUint64 before spending stock (covered after the real domain hook).
func TestRiverForestryMatureDamageAfterAxeUpgradeAndExhaustedCounter(t *testing.T) {
	fx.Activate(t)
	s, i := forestryCodecFixture(t, 7)
	s.Advance(3 * r.Day)
	s.Objects[i].ChopDamage = 2
	s.Forestry.NextTreeID = math.MaxUint64
	s.ToolUpgrades.Axe = 1
	// A naturally generated tree is not subject to the new planted invariant.
	for j, o := range s.Objects {
		if j != i && o.IsTree() && o.PlantedTree == nil {
			s.Objects[j].ChopDamage = 15
			break
		}
	}
	raw := forestryBytes(t, s)
	if err := s.ValidateForestry(); err != nil || !bytes.Equal(raw, forestryBytes(t, s)) {
		t.Fatal("mature or retired ID state invalid", err)
	}
	record := &memoryRiverRecord{primary: bytes.Clone(raw)}
	loaded, write, err := OpenRiverRecord(record)
	if err != nil || loaded.Forestry.NextTreeID != math.MaxUint64 || loaded.Objects[i].ChopDamage != 2 || loaded.ToolUpgrades.Axe != 1 || !bytes.Equal(raw, record.primary) {
		t.Fatal("valid damage/counter not retained", err)
	}
	if err = write(loaded); err != nil {
		t.Fatal(err)
	}
	again, _, err := OpenRiverRecord(record)
	if err != nil || again.Forestry.NextTreeID != math.MaxUint64 || again.Objects[i].ChopDamage != 2 {
		t.Fatal("save failed exhausted marker", err)
	}
}
