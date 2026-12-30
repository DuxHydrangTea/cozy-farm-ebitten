//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOSnapshotWarmsDetachedPenPresentation(t *testing.T) {
	fixture, _, gap := customRenderPenFixture(t, r.Barn)
	now := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)
	s, err := fixture.StageRealtimeMigration(now, realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	s, err = s.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	s, err = s.StageUnitEconomyMigration()
	if err != nil {
		t.Fatal(err)
	}
	// Include an actual changed enclosure as well as an unchanged one.
	for _, opened := range []bool{false, true} {
		if opened && !s.Remove(s.Index(gap)) {
			t.Fatal("open fence")
		}
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		cursor := time.Unix(s.Realtime.AppliedUnix, 0).UTC()
		f := client.Farm{SchemaVersion: 12, Snapshot: raw, LastSimulatedAt: cursor, ServerTime: cursor}
		got, err := decodeMMOFarm(f)
		if err != nil {
			t.Fatal(err)
		}
		var cold r.State
		if err = json.Unmarshal(raw, &cold); err != nil {
			t.Fatal(err)
		}
		if err = cold.ValidateLoaded(); err != nil {
			t.Fatal(err)
		}
		before, _ := json.Marshal(got)
		for i, o := range got.Objects {
			if !o.Kind.Pen() {
				continue
			}
			for slot := range o.Herd {
				a, ok := got.LivestockPoseAtCosmeticRealtime(i, slot, 20)
				b, want := cold.LivestockPoseAtCosmeticRealtime(i, slot, 20)
				if a != b || ok != want {
					t.Fatalf("opened=%v pen=%d slot=%d: %v/%v want %v/%v", opened, i, slot, a, ok, b, want)
				}
			}
		}
		// The original must already be warm BEFORE any borrowed draw. Re-decode
		// and use a fresh shallow scratch on every iteration (as in movement).
		// Without worker warmup, every borrow builds the entire transient grid.
		got, err = decodeMMOFarm(f)
		if err != nil {
			t.Fatal(err)
		}
		scratch := new(r.State)
		allocs := testing.AllocsPerRun(5, func() {
			*scratch = *got
			for i, o := range scratch.Objects {
				if o.Kind.Pen() {
					for slot := range o.Herd {
						_, _ = scratch.LivestockPoseAtCosmeticRealtime(i, slot, 20)
					}
				}
			}
			*scratch = r.State{}
		})
		if allocs > 5 {
			t.Fatalf("fresh borrowed pose rebuilt pen layout: %.0f allocs", allocs)
		}
		after, _ := json.Marshal(got)
		if !bytes.Equal(before, after) {
			t.Fatal("warming changed durable snapshot")
		}
	}
}
