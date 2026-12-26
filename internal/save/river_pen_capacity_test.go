package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
)

// All fixtures here are synthesized by the engine in temporary slots. They
// deliberately go through both native observed saves and browser record CAS.
func penSaveIndex(t testing.TB, s *r.State, kind r.Kind) int {
	t.Helper()
	for i := range s.Objects {
		if s.Objects[i].Kind == kind {
			return i
		}
	}
	t.Fatalf("missing starter pen: %v", kind)
	return -1
}

func penSaveRaw(t testing.TB, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func penSaveFileBytes(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func freshLegacyPenSave(t testing.TB, version int) *r.State {
	t.Helper()
	s := r.New()
	s.Coins = 500
	switch version {
	case 1:
	case 2:
		gardenTown(t, s)
	case 3:
		s.Player = s.Objects[0].Door().Center()
		if !s.EnterInterior() {
			t.Fatal("enter interior")
		}
	case 4:
		gardenTown(t, s)
		s.Player = r.At(16, 6).Center()
		if id, _ := s.GreetResident(0); id != r.KitchenChef {
			t.Fatal("greet chef", id)
		}
	case 5:
		gardenTown(t, s)
		gardenDonate(t, s, r.GardenWood, 1)
	default:
		t.Fatal("unexpected legacy version", version)
	}
	if s.Version != version || s.NextPenID != 0 {
		t.Fatalf("fixture isn't a legacy V%d: %d counter %d", version, s.Version, s.NextPenID)
	}
	return s
}

func assertLegacyPenPreview(t testing.TB, s *r.State, version int) {
	t.Helper()
	before := penSaveRaw(t, s)
	for _, kind := range []r.Kind{r.Coop, r.Barn} {
		idx := penSaveIndex(t, s, kind)
		for range 4 {
			status, ok := s.PenStatusAt(idx)
			if !ok || status.Capacity != 4 || status.HerdCount != len(s.Objects[idx].Herd) {
				t.Fatalf("V%d legacy Standard status unavailable/wrong: %+v", version, status)
			}
		}
		ref, ok := s.PenRefAt(idx)
		if !ok {
			t.Fatalf("V%d legacy PenRef unavailable", version)
		}
		// Viewing any action is legal/read-only even when the action itself
		// is unavailable (e.g. upgrade before converting to Custom).
		for _, action := range []r.PenAction{r.PenBuyAnimal, r.PenUpgrade, r.PenConvertCustom} {
			_ = s.QuotePenAction(ref, action)
		}
		if s.Objects[idx].Pen != nil {
			t.Fatalf("V%d preview allocated pen metadata", version)
		}
	}
	if s.Version != version || s.NextPenID != 0 || !bytes.Equal(before, penSaveRaw(t, s)) {
		t.Fatalf("V%d read-only preview changed durable state/schema", version)
	}
}

func TestRiverPenSaveLegacyV1ThroughV5StayUnchangedOnOpenPreview(t *testing.T) {
	fx.Activate(t)
	for version := 1; version <= 5; version++ {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			fixture := freshLegacyPenSave(t, version)
			raw := penSaveRaw(t, fixture)
			path := filepath.Join(t.TempDir(), "legacy.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			s, revision, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			assertLegacyPenPreview(t, s, version)
			if !bytes.Equal(raw, penSaveFileBytes(t, path)) || revision != riverRevision(path, raw) {
				t.Fatal("native open/preview changed primary or observed revision")
			}
			if _, err := os.Stat(path + riverLegacySuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("read-only open created backup: %v", err)
			}
			// Even a normal save without any pen transaction must remain in the
			// old schema and not fabricate an ID.
			if err := SaveRiverObserved(path, s, &revision); err != nil {
				t.Fatal(err)
			}
			s, _, err = OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			assertLegacyPenPreview(t, s, version)

			store := &memoryRiverRecord{primary: bytes.Clone(raw)}
			b, write, err := OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			assertLegacyPenPreview(t, b, version)
			if !bytes.Equal(raw, store.primary) || store.legacy != nil {
				t.Fatal("browser open/preview changed durable bytes")
			}
			if err := write(b); err != nil {
				t.Fatal(err)
			}
			b, _, err = OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			assertLegacyPenPreview(t, b, version)
		})
	}
}

// The first real buy allocates an ID; a failed buy must not upgrade a legacy
// slot. Existing observers of a v1 snapshot cannot overwrite its v6 successor.
func TestRiverPenSaveFirstCommitVersionAndCAS(t *testing.T) {
	fixture := r.New()
	fixture.Coins = 500
	raw := penSaveRaw(t, fixture)
	path := filepath.Join(t.TempDir(), "migration.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	first, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	stale, staleRev, err := OpenRiverObserved(path)
	if err != nil || staleRev != rev {
		t.Fatal("old readers differ", err)
	}
	store := &memoryRiverRecord{primary: bytes.Clone(raw)}
	browser, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	oldBrowser, oldWrite, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []*r.State{first, browser} {
		idx := penSaveIndex(t, state, r.Coop)
		state.Player = state.Objects[idx].Door().Center()
		state.Coins = 0
		before := penSaveRaw(t, state)
		if state.BuyAnimal(idx) || state.NextPenID != 0 || state.Version != 1 || !bytes.Equal(before, penSaveRaw(t, state)) {
			t.Fatal("failed purchase changed legacy snapshot")
		}
		state.Coins = 500
		if !state.BuyAnimal(idx) || state.Version != r.PenSaveVersion || state.Objects[idx].Pen == nil || state.Objects[idx].Pen.ID == 0 || state.Coins != 464 {
			t.Fatalf("successful buy didn't allocate durable Pen ID: version %d meta %+v coins %d", state.Version, state.Objects[idx].Pen, state.Coins)
		}
		if !bytes.Equal(raw, penSaveFileBytes(t, path)) || !bytes.Equal(raw, store.primary) {
			t.Fatal("in-memory transaction modified persisted save without Save")
		}
	}
	if err := SaveRiverObserved(path, first, &rev); err != nil {
		t.Fatal(err)
	}
	if err := write(browser); err != nil {
		t.Fatal(err)
	}
	newDesk := penSaveFileBytes(t, path)
	newWeb := bytes.Clone(store.primary)
	oldToken := staleRev
	stale.Coins++
	if err := SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) || staleRev != oldToken || !bytes.Equal(newDesk, penSaveFileBytes(t, path)) {
		t.Fatalf("stale legacy writer changed primary/revision: %v", err)
	}
	oldBrowser.Coins++
	if err := oldWrite(oldBrowser); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(newWeb, store.primary) {
		t.Fatalf("stale browser writer changed v6 record: %v", err)
	}
	loadedDesk, nextRev, err := OpenRiverObserved(path)
	if err != nil || nextRev != rev {
		t.Fatal("native reload", err)
	}
	loadedWeb, _, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal("record reload", err)
	}
	for _, pair := range [][2]*r.State{{first, loadedDesk}, {browser, loadedWeb}} {
		a, b := pair[0], pair[1]
		idx := penSaveIndex(t, b, r.Coop)
		if b.Version != r.PenSaveVersion || b.NextPenID != a.NextPenID || b.Coins != a.Coins || !reflect.DeepEqual(a.Objects[idx].Pen, b.Objects[idx].Pen) || !reflect.DeepEqual(a.Objects[idx].Herd, b.Objects[idx].Herd) {
			t.Fatal("reload lost stable ID/herd/resources")
		}
		ref, ok := a.PenRefAt(idx)
		if !ok {
			t.Fatal("saved session ref unavailable")
		}
		ticket, err := a.BeginPenAction(ref, r.PenBuyAnimal)
		if err != nil {
			t.Fatal("old session quote for last slot", err)
		}
		beforeReloaded := penSaveRaw(t, b)
		if _, err := b.CommitPenAction(ticket); !errors.Is(err, r.ErrPenActionStale) || !bytes.Equal(beforeReloaded, penSaveRaw(t, b)) {
			t.Fatal("old session ticket accepted by reload", err)
		}
		if q := b.QuotePenAction(ref, r.PenBuyAnimal); q.Enabled || q.Reason != r.PenActionStale || !bytes.Equal(beforeReloaded, penSaveRaw(t, b)) {
			t.Fatalf("old session ref accepted by reload: %+v", q)
		}
		b.Player = r.FarmTownGate().Center()
		if !b.TryTravel() || b.Version != r.PenSaveVersion {
			t.Fatal("town trip downgraded pen schema")
		}
		b.Player = r.TownExit().Center()
		if !b.TryTravel() || b.Version != r.PenSaveVersion {
			t.Fatal("town exit downgraded pen schema")
		}
	}
	if !bytes.Equal(newDesk, penSaveFileBytes(t, path)) || !bytes.Equal(newWeb, store.primary) {
		t.Fatal("reload/expired ticket modified primary bytes")
	}
}

// A synthetic durable snapshot exercises over-capacity recovery independently
// of topology construction: a broken/open Custom enclosure must never delete
// herd or stored goods during load. The same data must validate in native/web.
func densePenSaveFixture(t testing.TB) *r.State {
	t.Helper()
	s := r.New()
	for j, tc := range []struct {
		kind r.Kind
		n    int
	}{{r.Coop, 12}, {r.Barn, 8}} {
		i := penSaveIndex(t, s, tc.kind)
		o := &s.Objects[i]
		o.Pen = &r.PenMeta{ID: uint64(j + 1), Mode: r.PenCustom, Level: 3, Schema: r.PenMetaSchema}
		for len(o.Herd) < tc.n {
			s.NextAnimal++
			o.Herd = append(o.Herd, r.Animal{ID: s.NextAnimal})
		}
		for k := range o.Herd {
			o.Herd[k].Goods = k % 4
		}
		o.Feed = 3 * tc.n
	}
	s.NextPenID = 2
	s.Version = r.PenSaveVersion
	return s
}

func TestRiverPenSaveDenseOvercapacityRoundtrip(t *testing.T) {
	fixture := densePenSaveFixture(t)
	path := filepath.Join(t.TempDir(), "dense-pen.json")
	if err := SaveRiver(path, fixture); err != nil {
		t.Fatal("dense overcapacity snapshot rejected", err)
	}
	native, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	store := &memoryRiverRecord{primary: penSaveFileBytes(t, path)}
	browser, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	assertPenState := func(s *r.State) {
		t.Helper()
		if s.Version != r.PenSaveVersion || s.NextPenID != fixture.NextPenID {
			t.Fatal("schema/counter mismatch")
		}
		for _, kind := range []r.Kind{r.Coop, r.Barn} {
			i := penSaveIndex(t, s, kind)
			expected := fixture.Objects[penSaveIndex(t, fixture, kind)]
			if s.Objects[i].Feed != expected.Feed || !reflect.DeepEqual(s.Objects[i].Herd, expected.Herd) || !reflect.DeepEqual(s.Objects[i].Pen, expected.Pen) {
				t.Fatalf("reload lost herd/feed/goods/level/mode/ID: %+v", s.Objects[i])
			}
			status, ok := s.PenStatusAt(i)
			if !ok || !status.Overcrowded() || status.Capacity >= len(expected.Herd) || status.HerdCount != len(expected.Herd) {
				t.Fatalf("open Custom enclosure not reported as overcapacity after load: %+v", status)
			}
		}
	}
	assertPenState(native)
	assertPenState(browser)
	if err := SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err := write(browser); err != nil {
		t.Fatal(err)
	}
	native, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	browser, write, err = OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	assertPenState(native)
	assertPenState(browser)

	// Even while the enclosure is open and cap is zero, the loaded herd
	// remains careable. Exercise the production collection, dawn settlement,
	// and trough refill methods before another native and record roundtrip.
	care := func(s *r.State) {
		for _, kind := range []r.Kind{r.Coop, r.Barn} {
			i := penSaveIndex(t, s, kind)
			before := penSaveRaw(t, s)
			if s.BuyAnimal(i) || !bytes.Equal(before, penSaveRaw(t, s)) {
				t.Fatal("open enclosure admitted a new animal or mutated save")
			}
			expected := 0
			for _, a := range s.Objects[i].Herd {
				expected += a.Goods
			}
			plan := s.PenCollection(i)
			oldBag := s.BagQty(plan.Item)
			if got := s.CollectPenYield(i); got.Taken() != expected || got.Left() != 0 || s.BagQty(plan.Item) != oldBag+expected {
				t.Fatalf("overcapacity collection failed: %+v expected %d", got, expected)
			}
			if f := s.NextPenDawn(i); f.Producing != len(s.Objects[i].Herd) || f.NeedsFeed != 0 || f.Full != 0 {
				t.Fatalf("overcapacity dawn forecast lost herd: %+v", f)
			}
		}
		s.Advance(r.Day)
		oldRation := s.BagQty(r.RationItem)
		if !s.BuyFeed(20) || s.BagQty(r.RationItem) != oldRation+20 {
			t.Fatal("could not buy refill ration")
		}
		for _, kind := range []r.Kind{r.Coop, r.Barn} {
			i := penSaveIndex(t, s, kind)
			o := s.Objects[i]
			if o.Feed != 2*len(o.Herd) {
				t.Fatalf("dawn charge mismatch: feed=%d herd=%d", o.Feed, len(o.Herd))
			}
			for _, a := range o.Herd {
				if a.Goods != 1 {
					t.Fatalf("settlement skipped overcapacity animal: %+v", a)
				}
			}
			if got := s.FeedPen(i); got != len(o.Herd) || s.Objects[i].Feed != 3*len(o.Herd) {
				t.Fatalf("overcapacity refill failed: %+v; transferred=%d", o, got)
			}
		}
		if s.BagQty(r.RationItem) != oldRation {
			t.Fatal("refill ration conservation violated")
		}
	}
	care(native)
	care(browser)
	if err := SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err := write(browser); err != nil {
		t.Fatal(err)
	}
	loadedNative, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	loadedBrowser, _, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]*r.State{{native, loadedNative}, {browser, loadedBrowser}} {
		before, after := pair[0], pair[1]
		if before.Version != after.Version || before.NextPenID != after.NextPenID || before.Minutes != after.Minutes || !reflect.DeepEqual(before.Economy.Bag, after.Economy.Bag) {
			t.Fatal("care transaction did not survive save/reload")
		}
		for _, kind := range []r.Kind{r.Coop, r.Barn} {
			i := penSaveIndex(t, after, kind)
			o := before.Objects[penSaveIndex(t, before, kind)]
			status, ok := after.PenStatusAt(i)
			if !ok || !status.Overcrowded() || !reflect.DeepEqual(o, after.Objects[i]) {
				t.Fatalf("care reload lost overcapacity herd, feed or goods: %+v", after.Objects[i])
			}
		}
	}
}

func TestRiverPenSaveRejectsMalformedWithoutWriteCapability(t *testing.T) {
	fixture := densePenSaveFixture(t)
	coop, barn := penSaveIndex(t, fixture, r.Coop), penSaveIndex(t, fixture, r.Barn)
	// Invalid v6 data must never open a writer, nor be able to replace a good
	// primary with its current observation. Bumped version but no pen metadata
	// is checked separately from legacy-sized pens with a retained counter.
	cases := map[string]func(*r.State){
		"downgrade-v1":   func(s *r.State) { s.Version = 1 },
		"downgrade-v5":   func(s *r.State) { s.Version = 5 },
		"future":         func(s *r.State) { s.Version = 99 },
		"duplicate-id":   func(s *r.State) { s.Objects[coop].Pen.ID = s.Objects[barn].Pen.ID },
		"zero-id":        func(s *r.State) { s.Objects[coop].Pen.ID = 0 },
		"low-counter":    func(s *r.State) { s.NextPenID = 1 },
		"zero-counter":   func(s *r.State) { s.NextPenID = 0 },
		"bad-schema":     func(s *r.State) { s.Objects[coop].Pen.Schema = 99 },
		"bad-mode":       func(s *r.State) { s.Objects[coop].Pen.Mode = r.PenMode(255) },
		"zero-level":     func(s *r.State) { s.Objects[coop].Pen.Level = 0 },
		"herd-over-tier": func(s *r.State) { s.Objects[coop].Pen.Level = 2 },
		"high-level":     func(s *r.State) { s.Objects[coop].Pen.Level = 4 },
		"nonpen-meta": func(s *r.State) {
			copy := *s.Objects[coop].Pen
			s.NextPenID++
			copy.ID = s.NextPenID
			s.Objects[0].Pen = &copy
		},
		"feed-overflow":  func(s *r.State) { s.Objects[coop].Feed = 37 },
		"nil-meta-dense": func(s *r.State) { s.Objects[coop].Pen = nil },
	}
	for label, corrupt := range cases {
		t.Run(label, func(t *testing.T) {
			good := densePenSaveFixture(t)
			path := filepath.Join(t.TempDir(), "good.json")
			if err := SaveRiver(path, good); err != nil {
				t.Fatal(err)
			}
			orig := penSaveFileBytes(t, path)
			native, revision, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			store := &memoryRiverRecord{primary: bytes.Clone(orig)}
			browser, write, err := OpenRiverRecord(store)
			if err != nil {
				t.Fatal(err)
			}
			oldRev := revision
			corrupt(native)
			corrupt(browser)
			if err := SaveRiverObserved(path, native, &revision); err == nil || revision != oldRev || !bytes.Equal(orig, penSaveFileBytes(t, path)) {
				t.Fatalf("native write admitted corrupted pen or changed token/bytes: %v", err)
			}
			if err := write(browser); err == nil || !bytes.Equal(orig, store.primary) {
				t.Fatalf("browser write admitted corrupted pen or altered bytes: %v", err)
			}
			bad := penSaveRaw(t, native)
			badPath := filepath.Join(t.TempDir(), "bad.json")
			if err := os.WriteFile(badPath, bad, 0600); err != nil {
				t.Fatal(err)
			}
			if s, rev, err := OpenRiverForPlay(badPath); err == nil || s != nil || rev != (RiverRevision{}) || !bytes.Equal(bad, penSaveFileBytes(t, badPath)) {
				t.Fatalf("native corrupt snapshot admitted writer or modified bytes: %v", err)
			}
			badStore := &memoryRiverRecord{primary: bytes.Clone(bad)}
			if s, write, err := OpenRiverRecord(badStore); !errors.Is(err, ErrProtected) || s != nil || write != nil || !bytes.Equal(bad, badStore.primary) {
				t.Fatalf("browser corrupt snapshot admitted writer or modified bytes: %v", err)
			}
		})
	}
}

func TestRiverPenSaveRetainsCounterAfterLastIDRemoved(t *testing.T) {
	// Reclaiming the last identified empty pen must not permit a later pen
	// to reuse the previous identity. A retained allocation high-water mark
	// is the durable feature even when the current world contains no IDs.
	s := r.New()
	s.Version = r.PenSaveVersion
	s.NextPenID = 43
	path := filepath.Join(t.TempDir(), "retained-counter.json")
	if err := SaveRiver(path, s); err != nil {
		t.Fatal("retained counter invalid", err)
	}
	loaded, _, err := OpenRiverObserved(path)
	if err != nil || loaded.Version != r.PenSaveVersion || loaded.NextPenID != 43 {
		t.Fatal("retained counter lost", err)
	}
	i := penSaveIndex(t, loaded, r.Coop)
	loaded.Coins = 500
	loaded.Player = loaded.Objects[i].Door().Center()
	if !loaded.BuyAnimal(i) || loaded.Objects[i].Pen == nil || loaded.Objects[i].Pen.ID != 44 || loaded.NextPenID != 44 {
		t.Fatal("next identity reused after all prior IDs disappeared")
	}
	for _, tc := range []struct {
		name string
		v    int
		id   uint64
	}{{"counter-hidden-in-old-version", 1, 43}, {"v6-with-no-feature", r.PenSaveVersion, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			bad := r.New()
			bad.Version, bad.NextPenID = tc.v, tc.id
			raw := penSaveRaw(t, bad)
			store := &memoryRiverRecord{primary: bytes.Clone(raw)}
			if got, write, err := OpenRiverRecord(store); got != nil || write != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(raw, store.primary) {
				t.Fatal("version/counter mismatch admitted", err)
			}
		})
	}
}
