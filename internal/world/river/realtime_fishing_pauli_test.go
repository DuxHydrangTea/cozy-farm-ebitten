package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestPauliRealtimeFishingMigrationPreservesPending(t *testing.T) {
	s := New()
	s.RealtimeRules = &RealtimeProductionRules{FishingCooldownSeconds: 14}
	oldMinute := 800
	s.Minutes = 700 // deterministic backward local-hour alignment
	s.Fishing = &FishingSave{Version: fishingSaveVersion, Seed: 1243, Progress: FishingProgress{
		Rod: true, CastSerial: 7, Discovered: map[string]bool{"common": true}, Pending: &FishingCatch{CastID: 7, Spot: FishingLakePier, Species: "common", Quantity: 1},
		CooldownUntil: map[string]int{FishingLakePier: oldMinute + 6, FishingTownPond: oldMinute - 2, FishingRiverBridge: oldMinute + 1},
	}}
	prior := cloneFishingSave(s.Fishing)
	now := int64(1_800_000_000)
	if err := s.RebaseRealtimeFishing(oldMinute, now); err != nil {
		t.Fatal(err)
	}
	got := s.Fishing
	want := map[string]int64{FishingLakePier: now + 12, FishingTownPond: now, FishingRiverBridge: now + 2}
	if len(got.Progress.CooldownUntil) != 0 || !reflect.DeepEqual(got.Progress.CooldownUntilUTC, want) || !reflect.DeepEqual(got.Progress.Pending, prior.Progress.Pending) || got.Progress.CastSerial != 7 || got.Seed != prior.Seed || !reflect.DeepEqual(got.Progress.Discovered, prior.Progress.Discovered) {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(prior.Progress.CooldownUntil, map[string]int{FishingLakePier: 806, FishingTownPond: 798, FishingRiverBridge: 801}) {
		t.Fatal(prior)
	}
	// Copies must retain the proof but never alias it.
	copy := cloneFishingSave(got)
	copy.Progress.CooldownUntilUTC[FishingLakePier]++
	if fishingProgressEqual(got.Progress, copy.Progress) || got.Progress.CooldownUntilUTC[FishingLakePier] != want[FishingLakePier] {
		t.Fatal("UTC copy/equality")
	}
	if err := s.RebaseRealtimeFishing(oldMinute, now); !errors.Is(err, ErrFishingConfig) {
		t.Fatal("repeat migration", err)
	}
	// An expired pending proof persists without delaying eligibility.
	s.Fishing = prior
	s.Fishing.Progress.CooldownUntil[FishingLakePier] = oldMinute - 1
	if err := s.RebaseRealtimeFishing(oldMinute, now); err != nil || s.Fishing.Progress.CooldownUntilUTC[FishingLakePier] != now || s.Fishing.Progress.Pending == nil {
		t.Fatal("expired pending", s.Fishing, err)
	}
}

func TestPauliRealtimeFishingLegacyWireAndUTCMode(t *testing.T) {
	// Legacy wire shape unchanged, no emitted empty UTC map.
	p := FishingProgress{Rod: true, CastSerial: 1, CooldownUntil: map[string]int{FishingLakePier: 367}, Pending: &FishingCatch{CastID: 1, Spot: FishingLakePier, Species: "common", Quantity: 1}}
	raw, _ := json.Marshal(p)
	copyRaw, _ := json.Marshal(copyFishingProgress(p))
	if !bytes.Equal(raw, copyRaw) || bytes.Contains(raw, []byte("cooldownUntilUtc")) {
		t.Fatal(string(raw), string(copyRaw))
	}
	s := New()
	cfg := liveFishingConfig()
	items, _ := liveFishingItems(cfg)
	if _, err := newFishingAuthority(s, 1, cfg, p, items); err != nil {
		t.Fatal(err)
	}
	p.CooldownUntil = nil
	p.CooldownUntilUTC = map[string]int64{FishingLakePier: 1800000015}
	if _, err := newFishingAuthority(s, 1, cfg, p, items); !errors.Is(err, ErrFishingConfig) {
		t.Fatal("legacy accepted UTC", err)
	}
	s.RealtimeRules = &RealtimeProductionRules{FishingCooldownSeconds: 14}
	if _, err := newFishingAuthority(s, 1, cfg, p, items); err != nil {
		t.Fatal("valid pending UTC proof", err)
	}
	p.CooldownUntilUTC = nil
	if _, err := newFishingAuthority(s, 1, cfg, p, items); !errors.Is(err, ErrFishingConfig) {
		t.Fatal("pending without proof", err)
	}
	p.CooldownUntil = map[string]int{FishingLakePier: 367}
	if _, err := newFishingAuthority(s, 1, cfg, p, items); !errors.Is(err, ErrFishingConfig) {
		t.Fatal("realtime accepted legacy deadline", err)
	}
}
