package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

func stageUnitEconomyFixture(t *testing.T, s *river.State) *river.State {
	t.Helper()
	if s.Version < preLivestockVersion {
		s = stageLivestockFixture(t, s)
	}
	n, e := s.StageUnitEconomyMigration()
	if e != nil || n == nil || n.Version != preUnitEconomyVersion || !n.UnitEconomy || !n.LivestockLifecycle {
		t.Fatal("stage V12", e)
	}
	return n
}

func TestRiverUnitEconomyExactV11ArchiveAndCAS(t *testing.T) {
	p := filepath.Join(t.TempDir(), "farm.json")
	prior := stageLivestockFixture(t, river.New())
	raw, e := json.MarshalIndent(prior, "", " ")
	if e != nil {
		t.Fatal(e)
	}
	raw = append(raw, '\n', ' ')
	writeRT(t, p, raw)
	// Earlier backups are existing independent archives, not V11 bytes.
	earlier := rawRealtimeLegacy(t, true)
	for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix} {
		writeRT(t, p+suffix, earlier)
	}
	first, rev, e := OpenRiverObserved(p)
	if e != nil {
		t.Fatal(e)
	}
	stale, oldRev, e := OpenRiverObserved(p)
	if e != nil {
		t.Fatal(e)
	}
	n := stageUnitEconomyFixture(t, first)
	other := stageUnitEconomyFixture(t, stale)
	if first.Version != 11 || first.UnitEconomy {
		t.Fatal("source mutated")
	}
	writeRT(t, p+riverUnitEconomySuffix, raw) // exact interrupted archive retry
	if e = SaveRiverObserved(p, n, &rev); e != nil {
		t.Fatal(e)
	}
	assertRTBytes(t, p+riverUnitEconomySuffix, raw)
	for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix} {
		assertRTBytes(t, p+suffix, earlier)
	}
	if e = SaveRiverObserved(p, other, &oldRev); !errors.Is(e, ErrRiverSaveConflict) {
		t.Fatal("stale", e)
	}
	reopened, _, e := OpenRiverObserved(p)
	if e != nil || !reopened.UnitEconomy || reopened.Version != 12 {
		t.Fatal("reload", e)
	}
	current, _ := os.ReadFile(p)
	if e = SaveRiver(p, prior); !errors.Is(e, ErrProtected) {
		t.Fatal("downlevel save", e)
	}
	assertRTBytes(t, p, current)
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix} {
		if e = os.Remove(p + suffix); e != nil {
			t.Fatal(e)
		}
	}
	if got, _, e := OpenRiverObserved(p); got != nil || !errors.Is(e, ErrProtected) {
		t.Fatal("orphan V12 archive", e)
	}
	if e = SaveRiver(p, river.New()); !errors.Is(e, ErrProtected) {
		t.Fatal("orphan overwritten", e)
	}
}

func TestRiverUnitEconomyLegacyJumpAllArchivesAndConflict(t *testing.T) {
	for _, tc := range []struct {
		version  int
		conflict bool
	}{{1, false}, {1, true}, {10, false}, {10, true}} {
		t.Run(map[int]string{1: "V1", 10: "V10"}[tc.version]+map[bool]string{false: "/direct", true: "/mismatch"}[tc.conflict], func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "farm.json")
			raw := rawRealtimeLegacy(t, true)
			if tc.version == 10 {
				old := realtimeMigrationFixture(t, river.New())
				raw, _ = json.MarshalIndent(old, "", " ")
				raw = append(raw, '\n')
			}
			writeRT(t, p, raw)
			s, rev, e := OpenRiverObserved(p)
			if e != nil {
				t.Fatal(e)
			}
			n := stageUnitEconomyFixture(t, s)
			if tc.conflict {
				writeRT(t, p+riverUnitEconomySuffix, []byte("different"))
				oldRev := rev
				if e = SaveRiverObserved(p, n, &rev); !errors.Is(e, ErrProtected) || oldRev != rev {
					t.Fatal(e)
				}
				assertRTBytes(t, p, raw)
				assertRTBytes(t, p+riverUnitEconomySuffix, []byte("different"))
				for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix} {
					if _, e = os.Stat(p + suffix); !errors.Is(e, os.ErrNotExist) {
						t.Fatal("created lower archive before conflict", suffix, e)
					}
				}
				return
			}
			if e = SaveRiverObserved(p, n, &rev); e != nil {
				t.Fatal(e)
			}
			for _, suffix := range []string{riverLivestockSuffix, riverUnitEconomySuffix} {
				assertRTBytes(t, p+suffix, raw)
			}
			if tc.version == 1 {
				for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix} {
					assertRTBytes(t, p+suffix, raw)
				}
			}
			if reopened, _, e := OpenRiverObserved(p); e != nil || reopened.Version != 12 {
				t.Fatal(e)
			}
		})
	}
}
func TestRiverUnitEconomyStrictMarkersAndBrowserFailClosed(t *testing.T) {
	v11 := stageLivestockFixture(t, river.New())
	s := stageUnitEconomyFixture(t, v11)
	s.UnitEconomy = false
	if e := s.Validate(); e == nil {
		t.Fatal("missing V12 marker accepted")
	}
	s.UnitEconomy = true
	s.LivestockLifecycle = false
	if e := s.Validate(); e == nil {
		t.Fatal("missing V11 marker accepted")
	}
	s.LivestockLifecycle = true
	v11.UnitEconomy = true
	if e := v11.Validate(); e == nil {
		t.Fatal("V11 with V12 marker accepted")
	}
	v11.UnitEconomy = false
	v10 := realtimeMigrationFixture(t, river.New())
	raw, _ := json.Marshal(v10)
	store := &memoryRealtimeRecord{memoryRiverRecord: memoryRiverRecord{primary: raw}}
	_, write, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	if e = write(s); !errors.Is(e, ErrProtected) || !bytes.Equal(raw, store.primary) || store.realtime != nil {
		t.Fatal("browser upgrade", e)
	}
	b, _ := json.Marshal(s)
	store.primary = b
	if got, w, e := OpenRiverRecord(store); got != nil || w != nil || !errors.Is(e, ErrProtected) {
		t.Fatal("V12 browser opened", e)
	}
}
