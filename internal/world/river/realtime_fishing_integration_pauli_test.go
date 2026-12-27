package river

import (
	"cozyfarm.local/golang/internal/realtime"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// Must execute against the canonical V10 clock and migration, not a mock
// session. The whole-second UTC cutoff is one second conservatively rounded.
func TestPauliRealtimeFishingActualCooldown(t *testing.T) {
	spot := fishingStateSpot(t, FishingLakePier)
	legacy := fishingStateWithSeed(t, spot, 720, 0, 1243)
	now := time.Unix(1800000000, 0).UTC()
	s, e := legacy.StageRealtimeMigration(now, realtime.FarmZone{Name: "UTC", OffsetMinutes: 0}, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	p := fishingStateCatch(t, s, spot, 0)
	due := s.Fishing.Progress.CooldownUntilUTC[spot.ID]
	if due != now.Unix()+15 || len(s.Fishing.Progress.CooldownUntil) != 0 || p.CastID != 1 {
		t.Fatal(due, p)
	}
	if changed, e := s.FishingRelease(p.CastID, true); e != nil || !changed {
		t.Fatal(e)
	}
	s.ObserveRealtimeUnix(due - 1)
	in := FishingInput{Facing: spot.Facing, ActionDown: true}
	if e := s.FishingCast(spot.ID, spot.Targets[0], in, FishingEasy, 1000, true); !errors.Is(e, ErrFishingCooldown) {
		t.Fatal("early cast", e)
	}
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	var reload State
	if e = json.Unmarshal(b, &reload); e != nil {
		t.Fatal(e)
	}
	if e = reload.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	reload.ObserveRealtimeUnix(due - 1)
	if e = reload.FishingCast(spot.ID, spot.Targets[0], in, FishingEasy, 1000, true); !errors.Is(e, ErrFishingCooldown) {
		t.Fatal("reload bypass", e)
	}
	reload.ObserveRealtimeUnix(due)
	if e = reload.FishingCast(spot.ID, spot.Targets[0], in, FishingEasy, 1000, true); e != nil || reload.Fishing.Progress.CastSerial != 2 {
		t.Fatal(e)
	}
}
