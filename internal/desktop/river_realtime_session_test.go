package desktop

import (
	"errors"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func newRealtimeAdapterTest(t *testing.T) (*riverGame, *realtime.FakeClock) {
	t.Helper()
	clock := realtime.NewFakeClock(time.Date(2026, 12, 26, 22, 59, 59, 0, time.UTC))
	g := &riverGame{s: r.New(), path: "qa-only"}
	if err := g.startRiverRealtime(clock, func(s *r.State, now time.Time) (*r.State, error) {
		return s.StageRealtimeMigration(now, realtime.Vietnam, r.DefaultRealtimeProductionRules())
	}, func(s *r.State, chunk realtime.Chunk) error { return s.ApplyRealtimeLive(chunk) }); err != nil {
		t.Fatal(err)
	}
	return g, clock
}

func TestRiverRealtimeAdapterMigrationAndLiveCheckpoint(t *testing.T) {
	g, clock := newRealtimeAdapterTest(t)
	owner, oldMin := g.s, g.s.Minutes
	fail := errors.New("QA writer unavailable")
	writes := 0
	writer := func(_ string, s *r.State) error {
		writes++
		if s.Realtime == nil || s.Realtime.ValidateStateMinute(s.Minutes) != nil {
			t.Fatal("incoherent checkpoint")
		}
		if writes == 1 {
			return fail
		}
		return nil
	}
	if !g.stepRiverRealtime(writer) || g.s != owner || g.s.Realtime != nil || g.s.Minutes != oldMin {
		t.Fatal("failed migration mutated owner")
	}
	g.realtimeSession.retryTicks = 0
	if g.stepRiverRealtime(writer) || g.s == owner || g.s.Realtime == nil || writes != 2 {
		t.Fatalf("migration retry: writes=%d, view=%+v", writes, g.realtimeView())
	}
	before := g.s.Minutes
	clock.Advance(time.Second)
	if g.stepRiverRealtime(writer) || g.s.Minutes != before+1 || writes != 3 {
		t.Fatalf("one-second dawn boundary: writes=%d minute=%d", writes, g.s.Minutes)
	}
	paid := g.s.Economy.LastPaidDay
	clock.Advance(10 * time.Second)
	if g.stepRiverRealtime(writer) || g.s.Minutes != before+1 || writes != 3 || g.s.Economy.LastPaidDay != paid {
		t.Fatal("subminute replay or unexpected save")
	}
	for i := 0; i < 241; i++ {
		g.advanceRiverFrame()
	}
	if g.s.Minutes != before+1 {
		t.Fatal("legacy ticks advanced realtime")
	}
	clock.Set(clock.Now().Add(-time.Hour))
	if g.stepRiverRealtime(writer) || !g.realtimeView().ClockBackwards || g.s.Minutes != before+1 || writes != 3 {
		t.Fatal("rollback advanced")
	}
}

func TestRiverRealtimeAdapterCatchupRetryAndConflict(t *testing.T) {
	g, clock := newRealtimeAdapterTest(t)
	writes := 0
	writer := func(_ string, s *r.State) error {
		writes++
		if s.Realtime.ValidateStateMinute(s.Minutes) != nil {
			t.Fatal("cursor mismatch")
		}
		if writes == 2 {
			return errors.New("QA retry")
		}
		return nil
	}
	if g.stepRiverRealtime(writer) {
		t.Fatal(g.realtimeView())
	}
	owner, initial := g.s, g.s.Minutes
	clock.Advance(25 * time.Hour)
	if !g.stepRiverRealtime(writer) || g.s != owner || g.s.Minutes != initial {
		t.Fatal("failed detached chunk was installed")
	}
	g.realtimeSession.retryTicks = 0
	if !g.stepRiverRealtime(writer) || g.s == owner || g.s.Minutes != initial+720 {
		t.Fatal("first chunk did not commit")
	}
	owner = g.s
	if !g.stepRiverRealtime(writer) || g.s == owner || g.s.Minutes != initial+1440 {
		t.Fatal("second chunk did not commit")
	}
	owner = g.s
	if g.stepRiverRealtime(writer) || g.s == owner || g.s.Minutes != initial+1500 {
		t.Fatal("final chunk did not settle")
	}
	clock.Advance(2 * time.Minute)
	before := g.s.Minutes
	if !g.stepRiverRealtime(func(_ string, _ *r.State) error { return save.ErrRiverSaveConflict }) || !g.saveConflict || g.s.Minutes != before {
		t.Fatal("conflicting catchup must not install")
	}
	if !g.stepRiverRealtime(writer) || g.s.Minutes != before {
		t.Fatal("conflict must block input")
	}
}

func TestRiverRealtimeAdapterFailedLiveWritesRetryWithoutReplay(t *testing.T) {
	g, clock := newRealtimeAdapterTest(t)
	writes := 0
	writer := func(_ string, s *r.State) error {
		writes++
		if s.Realtime.ValidateStateMinute(s.Minutes) != nil {
			t.Fatal("cursor mismatch")
		}
		if writes == 2 {
			return errors.New("QA live busy")
		}
		return nil
	}
	if g.stepRiverRealtime(writer) {
		t.Fatal(g.realtimeView())
	}
	owner, start := g.s, g.s.Minutes
	clock.Advance(time.Second)
	if !g.stepRiverRealtime(writer) || !g.realtimeSession.liveDirty || g.s != owner || g.s.Minutes != start+1 {
		t.Fatal("live save failure was not blocked")
	}
	g.realtimeSession.retryTicks = 0
	if g.stepRiverRealtime(writer) || g.realtimeSession.liveDirty || writes != 3 || g.s.Minutes != start+1 {
		t.Fatal("retry replayed live minute")
	}
}

func TestRiverRealtimeNoSleepSkip(t *testing.T) {
	g, _ := newRealtimeAdapterTest(t)
	if g.stepRiverRealtime(func(_ string, _ *r.State) error { return nil }) {
		t.Fatal(g.realtimeView())
	}
	before := g.s.Minutes
	// House interaction through domain is covered even if a UI input bypasses the hint.
	door := g.s.Objects[0].Door()
	g.s.Player = door.Center()
	g.s.Interact(door)
	if g.s.Minutes != before || g.s.Realtime.ValidateStateMinute(before) != nil {
		t.Fatal("sleep advanced the real clock")
	}
}
