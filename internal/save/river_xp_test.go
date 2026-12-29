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

func TestRiverXPBackwardCompatibleRoundTrip(t *testing.T) {
	for _, version := range []string{"legacy_v1", "current_v12"} {
		t.Run(version, func(t *testing.T) {
			s := river.New()
			if version == "current_v12" {
				s = stageUnitEconomyFixture(t, s)
			}
			// Legacy watering level is unrelated to XP.
			s.Level, s.Can, s.Coins = 2, 43, 71
			p := filepath.Join(t.TempDir(), "river.json")
			if err := SaveRiver(p, s); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(before, []byte("\"total_xp\"")) {
				t.Fatal("zero XP changed legacy JSON format")
			}
			loaded, rev, err := OpenRiverObserved(p)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.TotalXP != 0 || river.XPProgress(loaded.TotalXP).Level != 1 {
				t.Fatal("legacy save gained retroactive XP")
			}
			stale, staleRev, err := OpenRiverObserved(p)
			if err != nil {
				t.Fatal(err)
			}
			loaded.AwardXP(246)
			if err = SaveRiverObserved(p, loaded, &rev); err != nil {
				t.Fatal(err)
			}
			got, _, err := OpenRiverObserved(p)
			if err != nil {
				t.Fatal(err)
			}
			if got.TotalXP != 246 || got.Level != 2 || got.Can != 43 || got.Coins != 71 || got.Version != s.Version {
				t.Fatalf("roundtrip changed XP or old fields: xp=%d level=%d can=%d coins=%d version=%d",
					got.TotalXP, got.Level, got.Can, got.Coins, got.Version)
			}
			if want := (river.XPProgressView{Level: 3, Current: 1, Required: 200, Total: 246}); river.XPProgress(got.TotalXP) != want {
				t.Fatal("derived progress changed after reload")
			}
			// The exact JSON delta adds only total_xp, not persisted level
			// progress, changes to the watering upgrade, or unrelated data.
			after, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			var oldFields, newFields map[string]json.RawMessage
			if err = json.Unmarshal(before, &oldFields); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(after, &newFields); err != nil {
				t.Fatal(err)
			}
			if string(newFields["total_xp"]) != "246" {
				t.Fatal("XP not canonical")
			}
			delete(newFields, "total_xp")
			wantBytes, _ := json.Marshal(oldFields)
			gotBytes, _ := json.Marshal(newFields)
			if !bytes.Equal(wantBytes, gotBytes) {
				t.Fatal("saving XP rewrote unrelated fields")
			}
			stale.AwardXP(99)
			if err = SaveRiverObserved(p, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) {
				t.Fatalf("stale writer not rejected: %v", err)
			}
			live, err := os.ReadFile(p)
			if err != nil || !bytes.Equal(live, after) {
				t.Fatal("stale writer changed live save", err)
			}

			// New independent save cannot inherit another owner's scalar XP.
			other, err := OpenRiver(filepath.Join(t.TempDir(), "other.json"))
			if err != nil || other == nil || other.TotalXP != 0 {
				t.Fatal("fresh slot inherited XP", err)
			}
		})
	}
}

func TestRiverXPRejectsInvalidSaveAndWrite(t *testing.T) {
	s := river.New()
	p := filepath.Join(t.TempDir(), "river.json")
	if err := SaveRiver(p, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, total := range []int64{-1, river.MaxTotalXP + 1} {
		s.TotalXP = total
		if err = SaveRiver(p, s); err == nil {
			t.Fatalf("wrote invalid XP %d", total)
		}
		live, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(live, raw) {
			t.Fatal("invalid write changed save", err)
		}
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"-1", "1000000000001", "9223372036854775808", "1.25", "\"9\""} {
		t.Run(invalid, func(t *testing.T) {
			fields["total_xp"] = json.RawMessage(invalid)
			invalidRaw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(p, invalidRaw, 0600); err != nil {
				t.Fatal(err)
			}
			if state, err := OpenRiver(p); err == nil || state != nil {
				t.Fatalf("loaded invalid XP %s", invalid)
			}
			got, err := os.ReadFile(p)
			if err != nil || !bytes.Equal(got, invalidRaw) {
				t.Fatal("invalid read rewrote save", err)
			}
		})
	}
}

func TestRiverXPSurvivesExistingMigrations(t *testing.T) {
	s := river.New()
	s.AwardXP(246)
	got := stageUnitEconomyFixture(t, s)
	if got.TotalXP != 246 || s.TotalXP != 246 || s.Version != 1 {
		t.Fatal("existing version migration lost XP or mutated source")
	}
	got.AwardXP(river.MaxTotalXP)
	p := filepath.Join(t.TempDir(), "farm.json")
	if err := SaveRiver(p, got); err != nil {
		t.Fatal(err)
	}
	loaded, err := OpenRiver(p)
	if err != nil || loaded == nil || loaded.TotalXP != river.MaxTotalXP {
		t.Fatal("XP maximum did not roundtrip", err)
	}
}
