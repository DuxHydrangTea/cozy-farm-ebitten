package save

import (
	"bytes"
	"cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func stageLivestockFixture(t *testing.T, s *river.State) *river.State {
	t.Helper()
	if s.Version < preRealtimeVersion {
		s = realtimeMigrationFixture(t, s)
	}
	next, e := s.StageLivestockMigration()
	if e != nil || next.Version != preLivestockVersion || !next.LivestockLifecycle {
		t.Fatal("stage livestock", e)
	}
	return next
}
func assertLivestockMigrationHerd(t *testing.T, before, after *river.State) {
	t.Helper()
	for i, o := range before.Objects {
		if !o.Kind.Pen() {
			continue
		}
		n := after.Objects[i]
		if o.Feed != n.Feed || o.Stored != n.Stored || len(o.Herd) != len(n.Herd) {
			t.Fatal("pen goods/feed changed")
		}
		meals, life := 2, 14*river.Day
		if o.Kind == river.Barn {
			meals, life = 3, 21*river.Day
		}
		for j, a := range o.Herd {
			x := n.Herd[j]
			if x.ID != a.ID || x.Goods != a.Goods || x.NextReadyMinute != a.NextReadyMinute || x.LifeStage != river.AnimalAdult || x.GrowthMeals != meals || x.MatureMinute != after.Minutes || x.RetireMinute != after.Minutes+life {
				t.Fatal("migrated herd changed", a, x)
			}
		}
	}
}
func TestRiverLivestockV10MigrationBackupCAS(t *testing.T) {
	p := filepath.Join(t.TempDir(), "farm.json")
	before := realtimeMigrationFixture(t, river.New())
	for i := range before.Objects {
		o := &before.Objects[i]
		if o.Kind.Pen() && len(o.Herd) > 0 {
			o.Feed = 3
			o.Herd[0].Goods = 2
		}
	}
	// Deliberately noncanonical formatting; archive must equal raw bytes.
	raw, e := json.MarshalIndent(before, "", " ")
	if e != nil {
		t.Fatal(e)
	}
	raw = append(raw, '\n', ' ')
	writeRT(t, p, raw)
	s, rev, e := OpenRiverObserved(p)
	if e != nil {
		t.Fatal(e)
	}
	stale, staleRev, e := OpenRiverObserved(p)
	if e != nil {
		t.Fatal(e)
	}
	migrated := stageLivestockFixture(t, s)
	other := stageLivestockFixture(t, stale)
	assertLivestockMigrationHerd(t, s, migrated)
	if s.Version != 10 || s.LivestockLifecycle {
		t.Fatal("source migration mutation")
	}
	// Already-identical archive is safe interrupted-publish retry.
	writeRT(t, p+riverLivestockSuffix, raw)
	if e = SaveRiverObserved(p, migrated, &rev); e != nil {
		t.Fatal(e)
	}
	assertRTBytes(t, p+riverLivestockSuffix, raw)
	if _, e = os.Stat(p + riverRealtimeSuffix); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("invented pre-realtime backup", e)
	}
	if e = SaveRiverObserved(p, other, &staleRev); !errors.Is(e, ErrRiverSaveConflict) {
		t.Fatal("stale", e)
	}
	latest, _, e := OpenRiverObserved(p)
	if e != nil || latest.Version != 11 || !latest.LivestockLifecycle {
		t.Fatal(e)
	}
	assertLivestockMigrationHerd(t, s, latest)
	current, _ := os.ReadFile(p)
	if e = SaveRiver(p, before); !errors.Is(e, ErrProtected) {
		t.Fatal("downgrade writer", e)
	}
	assertRTBytes(t, p, current)
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if opened, _, e := OpenRiverObserved(p); opened != nil || !errors.Is(e, ErrProtected) {
		t.Fatal("orphan archive", e)
	}
}
func TestRiverLivestockLegacyJumpAndWrongBackup(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "jump", true: "different"}[conflict], func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "farm.json")
			raw := rawRealtimeLegacy(t, true)
			writeRT(t, p, raw)
			s, rev, e := OpenRiverObserved(p)
			if e != nil {
				t.Fatal(e)
			}
			next := stageLivestockFixture(t, s)
			if conflict {
				writeRT(t, p+riverLivestockSuffix, []byte("different"))
				oldRev := rev
				if e = SaveRiverObserved(p, next, &rev); !errors.Is(e, ErrProtected) || rev != oldRev {
					t.Fatal(e)
				}
				assertRTBytes(t, p, raw)
				for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix} {
					if _, e = os.Stat(p + suffix); !errors.Is(e, os.ErrNotExist) {
						t.Fatal("early archive", suffix, e)
					}
				}
				return
			}
			if e = SaveRiverObserved(p, next, &rev); e != nil {
				t.Fatal(e)
			}
			for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix} {
				assertRTBytes(t, p+suffix, raw)
			}
			if reopened, _, e := OpenRiverObserved(p); e != nil || reopened.Version != 11 {
				t.Fatal(e)
			}
		})
	}
}
func TestRiverLivestockMigrationOnlyAfterReconciliation(t *testing.T) {
	s := realtimeMigrationFixture(t, river.New())
	now := time.Unix(s.Realtime.AppliedUnix, 0).Add(25 * time.Hour)
	oldMinute := s.Minutes
	for {
		chunk, e := s.Realtime.Plan(now, 720)
		if e != nil {
			t.Fatal(e)
		}
		s, e = s.StageRealtimeChunk(chunk)
		if e != nil {
			t.Fatal(e)
		}
		if chunk.RemainingMinutes == 0 {
			break
		}
	}
	if s.Minutes != oldMinute+1500 || s.Version != 10 {
		t.Fatal("catchup")
	}
	next := stageLivestockFixture(t, s)
	assertLivestockMigrationHerd(t, s, next)
	if next.Minutes != s.Minutes || next.Realtime.AppliedUnix != now.Unix() {
		t.Fatal("fresh lifetime missing")
	}
}
func TestRiverLivestockMarkerAndBrowserFailClosed(t *testing.T) {
	s := realtimeMigrationFixture(t, river.New())
	raw, _ := json.Marshal(s)
	if bytes.Contains(raw, []byte("livestockLifecycle")) || bytes.Contains(raw, []byte("LivestockLifecycle")) {
		t.Fatal("legacy V10 serialized V11 marker")
	}
	store := &memoryRealtimeRecord{memoryRiverRecord: memoryRiverRecord{primary: raw}}
	loaded, write, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	next := stageLivestockFixture(t, loaded)
	if e = write(next); !errors.Is(e, ErrProtected) || !bytes.Equal(raw, store.primary) || store.realtime != nil {
		t.Fatal("browser V11 upgrade", e)
	}
	// Marker cannot be removed while retaining V11, and cannot appear in V10.
	next.LivestockLifecycle = false
	if e = next.Validate(); e == nil {
		t.Fatal("missing marker permitted")
	}
	s.LivestockLifecycle = true
	if e = s.Validate(); e == nil {
		t.Fatal("V10 marker permitted")
	}
	s.LivestockLifecycle = false
	again := stageLivestockFixture(t, s)
	b, _ := json.Marshal(again)
	if !bytes.Contains(b, []byte(`"livestockLifecycle":true`)) || bytes.Contains(b, []byte("LivestockLifecycle")) {
		t.Fatal("noncanonical lifecycle marker")
	}
	store.primary = b
	if opened, w, e := OpenRiverRecord(store); opened != nil || w != nil || !errors.Is(e, ErrProtected) {
		t.Fatal("browser V11 opened", e)
	}
}
