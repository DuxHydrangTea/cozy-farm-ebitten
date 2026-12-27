package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"testing"
	"time"
)

func TestRiverLivestockStartupSingleUpgradeAndRetry(t *testing.T) {
	g, _ := newRealtimeAdapterTest(t)
	g.realtimeSession.upgradeLivestock = true
	original := g.s
	calls := 0
	write := func(_ string, s *r.State) error {
		calls++
		if s.Version != r.LivestockSaveVersion || !s.LivestockLifecycle || s.Validate() != nil {
			t.Fatal("writer received invalid V11")
		}
		if calls == 1 {
			return errors.New("injected writer")
		}
		return nil
	}
	if !g.stepRiverRealtime(write) || g.s != original || calls != 1 {
		t.Fatal("failed write published")
	}
	g.realtimeSession.retryTicks = 0
	if !g.stepRiverRealtime(write) || g.s == original || calls != 2 || g.s.Version != 11 {
		t.Fatal("retry not one V11 commit")
	}
	if g.stepRiverRealtime(write) || calls != 2 {
		t.Fatal("post-upgrade duplicate write")
	}
}
func TestRiverLivestockStartupV10DetachedCatchupOneCAS(t *testing.T) {
	g, clock := newRealtimeAdapterTest(t)
	if g.stepRiverRealtime(func(_ string, _ *r.State) error { return nil }) || g.s.Version != 10 {
		t.Fatal("legacy fixture")
	}
	original := g.s
	start := original.Minutes
	clock.Advance(25 * time.Hour)
	g.realtimeSession.upgradeLivestock = true
	writes := 0
	write := func(_ string, s *r.State) error {
		writes++
		if s.Version != 11 || s.Minutes != start+1500 || !s.LivestockLifecycle {
			t.Fatal("wrong migration minute/version")
		}
		for _, o := range s.Objects {
			for _, a := range o.Herd {
				if a.MatureMinute != s.Minutes || a.LifeStage != r.AnimalAdult {
					t.Fatal("premature aging")
				}
			}
		}
		return s.Validate()
	}
	for k := 0; k < 2; k++ {
		if !g.stepRiverRealtime(write) || g.s != original || g.s.Minutes != start || writes != 0 {
			t.Fatal("intermediate publish", k, writes)
		}
	}
	if !g.stepRiverRealtime(write) || g.s == original || writes != 1 || g.s.Version != 11 {
		t.Fatal("final upgrade", writes)
	}
	if g.stepRiverRealtime(write) || writes != 1 {
		t.Fatal("replayed catch-up")
	}
}
