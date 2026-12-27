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

func hiveSaveBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func hiveLegacyFixture(t *testing.T, version int) *r.State {
	t.Helper()
	if version < 8 {
		return forestryLegacyFixture(t, version)
	}
	// A valid V8 codec witness (existing forestry lane supplies real
	// action-driven roundtrip separately).
	s, _ := forestryCodecFixture(t, 7)
	return s
}

// Synthetic codec fixtures only; real Buy/Place/Advance/Collect/Upgrade
// actions are verified independently after the shared domain hook lands.
func hiveCodecPlace(t *testing.T, s *r.State, level, honey, due int) int {
	t.Helper()
	for row := 70; row < 94; row++ {
		for col := 103; col < 147; col++ {
			p := r.At(row, col)
			if r.Land(p) != r.Grass || s.Index(p) >= 0 {
				continue
			}
			if _, ok := s.Fields[p.ID()]; ok {
				continue
			}
			s.Hives.NextHiveID++
			o := r.Object{Kind: r.Hive, Foot: p, Hive: &r.HiveMeta{ID: s.Hives.NextHiveID, Level: level, Honey: honey, NextReadyMinute: due}}
			s.Objects = append(s.Objects, o)
			if err := s.ValidateLoaded(); err == nil {
				return len(s.Objects) - 1
			}
			s.Objects = s.Objects[:len(s.Objects)-1]
			s.Hives.NextHiveID--
			if err := s.ValidateLoaded(); err != nil {
				t.Fatal("failed to restore test fixture", err)
			}
		}
	}
	t.Fatal("no valid fixture site")
	return -1
}
func hiveCodecFixture(t *testing.T, legacy int) (*r.State, int, int) {
	t.Helper()
	s := hiveLegacyFixture(t, legacy)
	if s.InTown() {
		gardenLeave(t, s)
	}
	s.Hives = &r.HiveState{}
	s.Version = r.HiveSaveVersion
	s.Stock[r.Hive] = 2
	a := hiveCodecPlace(t, s, 1, 3, s.Minutes+r.Day)
	b := hiveCodecPlace(t, s, 3, 18, s.Minutes+r.Day/2)
	s.Economy.Bag[r.HoneyItem] = 1
	s.Economy.Shipping[r.HoneyItem] = 2
	if s.Warehouse != nil {
		s.Warehouse.Goods = map[r.FarmItem]int{r.HoneyItem: 3}
	}
	if err := s.Validate(); err != nil {
		t.Fatal("invalid hive codec fixture", err)
	}
	return s, a, b
}

func TestRiverHiveLegacyV1ThroughV8NoMigrationOnOpen(t *testing.T) {
	fx.Activate(t)
	for v := 1; v <= 8; v++ {
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) {
			s := hiveLegacyFixture(t, v)
			path := filepath.Join(t.TempDir(), "legacy.json")
			if err := SaveRiver(path, s); err != nil {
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
			for _, x := range []*r.State{native, web} {
				before := hiveSaveBytes(t, x)
				if x.Version != v || x.Hives != nil || x.Stock[r.Hive] != 0 || x.ValidateHives() != nil || !bytes.Equal(before, hiveSaveBytes(t, x)) {
					t.Fatal("legacy read migrated")
				}
				for _, o := range x.Objects {
					if o.Hive != nil || o.Kind == r.Hive {
						t.Fatal("legacy gained hive")
					}
				}
			}
			if !bytes.Equal(raw, penSaveFileBytes(t, path)) || !bytes.Equal(raw, record.primary) {
				t.Fatal("read rewrote primary")
			}
			if err = SaveRiverObserved(path, native, &rev); err != nil {
				t.Fatal(err)
			}
			if err = write(web); err != nil {
				t.Fatal(err)
			}
			x, _, err := OpenRiverObserved(path)
			if err != nil || x.Version != v || x.Hives != nil {
				t.Fatal("ordinary save migrated", err)
			}
			y, _, err := OpenRiverRecord(record)
			if err != nil || y.Version != v || y.Hives != nil {
				t.Fatal("ordinary record migrated", err)
			}
		})
	}
}

func TestRiverHiveV9StockOnlyCASAndStableMarker(t *testing.T) {
	fx.Activate(t)
	for _, version := range []int{1, 8} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			old := hiveLegacyFixture(t, version)
			path := filepath.Join(t.TempDir(), "slot.json")
			if err := SaveRiver(path, old); err != nil {
				t.Fatal(err)
			}
			raw := penSaveFileBytes(t, path)
			stale, staleRev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			_, rev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			store := &memoryRiverRecord{primary: bytes.Clone(raw)}
			oldWeb, oldWrite, err := OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			_, write, err := OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			newState := hiveLegacyFixture(t, version)
			newState.Hives = &r.HiveState{}
			newState.Stock[r.Hive] = 1
			newState.Version = 9
			if err = SaveRiverObserved(path, newState, &rev); err != nil {
				t.Fatal(err)
			}
			if err = write(newState); err != nil {
				t.Fatal(err)
			}
			saved := penSaveFileBytes(t, path)
			if !bytes.Equal(saved, store.primary) {
				t.Fatal("stock-only bytes differ")
			}
			fresh, _, err := OpenRiverObserved(path)
			if err != nil || fresh.Version != 9 || fresh.Stock[r.Hive] != 1 || fresh.Hives == nil || fresh.Hives.NextHiveID != 0 {
				t.Fatal("stock-only V9 reload", err)
			}
			stale.Coins++
			if err = SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(saved, penSaveFileBytes(t, path)) {
				t.Fatal("old writer changed V9", err)
			}
			oldWeb.Coins++
			if err = oldWrite(oldWeb); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(saved, store.primary) {
				t.Fatal("old record changed V9", err)
			}
			full, a, b := hiveCodecFixture(t, version)
			_, rev, err = OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			_, write, err = OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			if err = SaveRiverObserved(path, full, &rev); err != nil {
				t.Fatal(err)
			}
			if err = write(full); err != nil {
				t.Fatal(err)
			}
			native, nrev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			web, webWrite, err := OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []*r.State{native, web} {
				if !reflect.DeepEqual(s.Hives, full.Hives) || !reflect.DeepEqual(s.Objects[a].Hive, full.Objects[a].Hive) || !reflect.DeepEqual(s.Objects[b].Hive, full.Objects[b].Hive) || !reflect.DeepEqual(s.Forestry, full.Forestry) || !reflect.DeepEqual(s.Warehouse, full.Warehouse) || s.BagQty(r.HoneyItem) != 1 || s.ShipQty(r.HoneyItem) != 2 {
					t.Fatal("V9 reload lost ID, timer, stock or cross-lane data")
				}
				s.Player = r.FarmTownGate().Center()
				if !s.TryTravel() || s.Version != 9 {
					t.Fatal("town travel downgraded V9")
				}
				s.Player = r.TownExit().Center()
				if !s.TryTravel() || s.Version != 9 {
					t.Fatal("farm travel downgraded V9")
				}
				// Synthetic retired state: return/remove only fixture objects;
				// no domain test should treat this as a legitimate live reclaim.
				s.Objects = append(s.Objects[:b], s.Objects[b+1:]...)
				s.Objects = append(s.Objects[:a], s.Objects[a+1:]...)
				s.Stock[r.Hive] = 0
				delete(s.Economy.Bag, r.HoneyItem)
				delete(s.Economy.Shipping, r.HoneyItem)
				if s.Warehouse != nil {
					delete(s.Warehouse.Goods, r.HoneyItem)
				}
				s.Hives.NextHiveID = math.MaxUint64
				if err = s.ValidateLoaded(); err != nil {
					t.Fatal("retired state", err)
				}
			}
			if err = SaveRiverObserved(path, native, &nrev); err != nil {
				t.Fatal(err)
			}
			if err = webWrite(web); err != nil {
				t.Fatal(err)
			}
			for _, check := range []func() (*r.State, error){func() (*r.State, error) { return OpenRiver(path) }, func() (*r.State, error) { s, _, e := OpenRiverRecord(store); return s, e }} {
				s, e := check()
				if e != nil || s.Version != 9 || s.Hives == nil || s.Hives.NextHiveID != math.MaxUint64 || s.Stock[r.Hive] != 0 {
					t.Fatal("retired marker or exhausted counter lost", e)
				}
			}
		})
	}
}

func TestRiverHiveMalformedSnapshotsRejectWithoutWriteCapability(t *testing.T) {
	fx.Activate(t)
	cases := map[string]func(*r.State, int, int){
		"hidden-marker-v8":    func(s *r.State, a, b int) { s.Version = 8 },
		"no-marker":           func(s *r.State, a, b int) { s.Hives = nil },
		"future-version":      func(s *r.State, a, b int) { s.Version = 99 },
		"negative-stock":      func(s *r.State, a, b int) { s.Stock[r.Hive] = -1 },
		"stock-over-cap":      func(s *r.State, a, b int) { s.Stock[r.Hive] = r.MaxHiveStock + 1 },
		"zero-id":             func(s *r.State, a, b int) { s.Objects[a].Hive.ID = 0 },
		"counter-behind":      func(s *r.State, a, b int) { s.Hives.NextHiveID = 1 },
		"duplicate-id":        func(s *r.State, a, b int) { s.Objects[b].Hive.ID = s.Objects[a].Hive.ID },
		"no-hive-meta":        func(s *r.State, a, b int) { s.Objects[a].Hive = nil },
		"metadata-other-kind": func(s *r.State, a, b int) { s.Objects[0].Hive = s.Objects[a].Hive; s.Objects[a].Hive = nil },
		"level-zero":          func(s *r.State, a, b int) { s.Objects[a].Hive.Level = 0 },
		"level-four":          func(s *r.State, a, b int) { s.Objects[a].Hive.Level = 4 },
		"honey-negative":      func(s *r.State, a, b int) { s.Objects[a].Hive.Honey = -1 },
		"honey-over-cap":      func(s *r.State, a, b int) { s.Objects[a].Hive.Honey = 9 },
		"due-equal-now":       func(s *r.State, a, b int) { s.Objects[a].Hive.NextReadyMinute = s.Minutes },
		"due-overdue":         func(s *r.State, a, b int) { s.Objects[a].Hive.NextReadyMinute = s.Minutes - 1 },
		"due-too-far":         func(s *r.State, a, b int) { s.Objects[a].Hive.NextReadyMinute = s.Minutes + r.Day + 1 },
		"foreign-stored":      func(s *r.State, a, b int) { s.Objects[a].Stored = 1 },
		"foreign-work":        func(s *r.State, a, b int) { s.Objects[a].Work = 1 },
		"foreign-warehouse":   func(s *r.State, a, b int) { s.Objects[a].WarehouseID = 1 },
		"foreign-tree":        func(s *r.State, a, b int) { s.Objects[a].PlantedTree = &r.PlantedTreeMeta{ID: 1} },
		"autostall-honey": func(s *r.State, a, b int) {
			s.Economy.PlayerStall = &r.PlayerStall{}
			s.Economy.PlayerStall.Slots[0].Item = r.HoneyItem
		},
		"fair-honey": func(s *r.State, a, b int) {
			s.Economy.ProduceFair = &r.ProduceFair{Instances: map[int]r.FairInstance{1: {Day: 1, Entries: []r.FairEntry{{Item: r.HoneyItem}}}}}
		},
		"order-honey": func(s *r.State, a, b int) {
			s.Economy.ResidentOrders = &r.ResidentOrderProgress{Book: r.ResidentOrderBook{Offers: []r.ResidentOrderOffer{{Needs: []r.ResidentOrderNeed{{Item: r.HoneyItem}}}}}}
		},
		"kitchen-honey": func(s *r.State, a, b int) {
			s.Economy.Kitchen = &r.ProcessingQueue{Jobs: []r.ProcessingJob{{Inputs: []r.ItemAmount{{Item: r.HoneyItem, Quantity: 1}}}}}
		},
	}
	for label, mutate := range cases {
		t.Run(label, func(t *testing.T) {
			s, a, b := hiveCodecFixture(t, 8)
			mutate(s, a, b)
			raw := hiveSaveBytes(t, s)
			err := s.ValidateHives()
			if label != "future-version" && err == nil {
				t.Fatal("pure validator accepted malformed data")
			}
			if !bytes.Equal(raw, hiveSaveBytes(t, s)) {
				t.Fatal("validator changed snapshot")
			}
			assertHiveRefused(t, raw)
		})
	}
}
func assertHiveRefused(t *testing.T, raw []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverForPlay(path)
	if err == nil || s != nil || rev != (RiverRevision{}) || !bytes.Equal(raw, penSaveFileBytes(t, path)) {
		t.Fatal("invalid native snapshot opened or changed", err)
	}
	store := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, write, err := OpenRiverRecord(store)
	if web != nil || write != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(raw, store.primary) {
		t.Fatal("invalid record opened or changed", err)
	}
}

func TestRiverHiveLegacyRejectsHoney82EvenZero(t *testing.T) {
	fx.Activate(t)
	for v := 1; v <= 8; v++ {
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) {
			for _, where := range []string{"bag", "shipping", "stock", "receipt", "warehouse"} {
				t.Run(where, func(t *testing.T) {
					s := hiveLegacyFixture(t, v)
					switch where {
					case "bag":
						s.Economy.Bag[r.HoneyItem] = 0
					case "shipping":
						s.Economy.Shipping[r.HoneyItem] = 0
					case "stock":
						s.Stock[r.Hive] = 1
					case "receipt":
						s.Economy.LatestReceipt = &r.ShipmentReceipt{Lines: []r.ShipmentLine{{Item: r.HoneyItem, Quantity: 1, UnitPrice: 4}}}
					case "warehouse":
						// V1–6 cannot legitimately contain a warehouse marker either;
						// direct pure validation must nevertheless see the Honey key.
						if s.Warehouse == nil {
							s.Warehouse = &r.WarehouseState{}
						}
						s.Warehouse.Goods = map[r.FarmItem]int{r.HoneyItem: 0}
					}
					before := hiveSaveBytes(t, s)
					if err := s.ValidateHives(); err == nil || !bytes.Equal(before, hiveSaveBytes(t, s)) {
						t.Fatal("hidden hive/honey accepted or mutated")
					}
					assertHiveRefused(t, before)
				})
			}
		})
	}
}

// File-independent record tests can run on the actual Go WASM runtime.
func TestRiverHiveBrowserRecordWASM(t *testing.T) {
	fx.Activate(t)
	s, a, b := hiveCodecFixture(t, 8)
	original := hiveLegacyFixture(t, 8)
	raw := hiveSaveBytes(t, original)
	store := &memoryRiverRecord{primary: bytes.Clone(raw)}
	old, oldWrite, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	_, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	newer := bytes.Clone(store.primary)
	old.Coins++
	if err = oldWrite(old); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(newer, store.primary) {
		t.Fatal("old record overwrite", err)
	}
	fresh, _, err := OpenRiverRecord(store)
	if err != nil || fresh.Version != 9 || !reflect.DeepEqual(fresh.Objects[a].Hive, s.Objects[a].Hive) || !reflect.DeepEqual(fresh.Objects[b].Hive, s.Objects[b].Hive) || !reflect.DeepEqual(fresh.Forestry, s.Forestry) {
		t.Fatal("V9 browser re-open", err)
	}
	fresh.Version = 8
	bad := hiveSaveBytes(t, fresh)
	record := &memoryRiverRecord{primary: bytes.Clone(bad)}
	obj, writer, err := OpenRiverRecord(record)
	if obj != nil || writer != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(bad, record.primary) {
		t.Fatal("hidden V9 record accepted", err)
	}
}
