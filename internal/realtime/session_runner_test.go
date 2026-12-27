package realtime

import (
	"errors"
	"testing"
	"time"
)

func TestSessionRunnerPinnedChunkAndNoDuplicateCommit(t *testing.T) {
	at := instant(t, "2026-12-27T05:59:59+07:00")
	clock := NewFakeClock(at)
	cur, m := cursorAt(t, 5000, at, Vietnam)
	runner, err := NewSessionRunner(clock, 60)
	if err != nil {
		t.Fatal(err)
	}
	minute, commits := m.NewMinute, 0
	commit := func(p Chunk) error {
		if p.Before != cur {
			t.Fatal("stale input")
		}
		minute += p.Minutes
		if p.After.ValidateStateMinute(minute) != nil {
			t.Fatal("cursor/state split")
		}
		cur = p.After
		commits++
		return nil
	}
	clock.Advance(5 * time.Hour)
	p, err := runner.Step(cur, commit)
	if err != nil || p.RemainingMinutes != 240 {
		t.Fatal(p, err)
	}
	target := p.TargetUnix
	// New wall time while catching up does not expand the pinned work.
	clock.Advance(5 * time.Minute)
	for p.RemainingMinutes > 0 {
		p, err = runner.Step(cur, commit)
		if err != nil || p.TargetUnix != target {
			t.Fatal(p, err)
		}
	}
	if commits != 5 || minute != m.NewMinute+300 {
		t.Fatalf("%d %d", commits, minute)
	}
	p, err = runner.Step(cur, commit)
	if err != nil || p.RemainingMinutes != 0 || minute != m.NewMinute+305 || commits != 6 {
		t.Fatal(p, err, minute, commits)
	}
	p, err = runner.Step(cur, commit)
	if err != nil || commits != 6 {
		t.Fatal("no-op committed", p, err)
	}
}

func TestSessionRunnerRetryAndReplacedCursor(t *testing.T) {
	at := instant(t, "2026-12-27T12:00:20+07:00")
	clock := NewFakeClock(at)
	cur, _ := cursorAt(t, 5000, at, Vietnam)
	run, _ := NewSessionRunner(clock, 1)
	clock.Advance(2 * time.Minute)
	original := cur
	transient := errors.New("commit failed")
	p, err := run.Step(cur, func(Chunk) error { return transient })
	if !errors.Is(err, transient) || cur != original || p.AppliedUnix != original.AppliedUnix || p.RemainingMinutes != 2 {
		t.Fatal(p, err)
	}
	ok := func(c Chunk) error { cur = c.After; return nil }
	p, err = run.Step(cur, ok)
	if err != nil || p.RemainingMinutes != 1 || cur == original {
		t.Fatal(p, err)
	}
	if _, err = run.Step(original, ok); !errors.Is(err, ErrSessionChanged) {
		t.Fatal("stale owner replayed", err)
	}
	run.Reset()
	if _, err = run.Step(cur, ok); err != nil {
		t.Fatal(err)
	}
}

func TestSessionRunnerRollbackAndSubminute(t *testing.T) {
	at := instant(t, "2026-12-27T13:00:11+07:00")
	clock := NewFakeClock(at)
	cur, _ := cursorAt(t, 5000, at, Vietnam)
	run, _ := NewSessionRunner(clock, 1)
	calls := 0
	ok := func(c Chunk) error { cur = c.After; calls++; return nil }
	clock.Advance(2 * time.Second)
	p, err := run.Step(cur, ok)
	if err != nil || calls != 1 || p.AppliedUnix != at.Unix()+2 {
		t.Fatal("lost subminute", p, err)
	}
	clock.Advance(10 * time.Minute)
	p, err = run.Step(cur, ok)
	if err != nil || p.RemainingMinutes != 9 {
		t.Fatal(p, err)
	}
	// A local wall-clock correction cannot grant the rest of an old future
	// observation. Freeze at the last applied UTC cursor.
	clock.Set(at)
	high := cur
	p, err = run.Step(cur, ok)
	if err != nil || !p.ClockBackwards || cur != high || calls != 2 {
		t.Fatal(p, err)
	}
	clock.Set(time.Unix(high.AppliedUnix, 0).Add(time.Second))
	p, err = run.Step(cur, ok)
	if err != nil || p.ClockBackwards || p.RemainingMinutes != 0 || calls != 3 {
		t.Fatal(p, err)
	}
}
