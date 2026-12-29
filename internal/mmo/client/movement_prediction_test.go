package client

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"testing"
	"time"
)

func TestMovementInputRingBoundedConfirmedAndImmutable(t *testing.T) {
	var r MovementInputRing
	start := time.Now()
	r.Begin(1, protocol.DirectionRight, start)
	pending := r.Snapshot()
	if pending.Count != 0 || pending.InFlight.Seq != 1 || !pending.InFlight.CompletedAt.IsZero() {
		t.Fatal("unconfirmed write recorded", pending)
	}
	if !r.Confirm(1, start.Add(time.Millisecond)) {
		t.Fatal("confirmed")
	}
	for seq := uint64(2); seq <= 25; seq++ {
		now := start.Add(time.Duration(seq) * 50 * time.Millisecond)
		r.Begin(seq, protocol.DirectionLeft, now)
		if !r.Confirm(seq, now.Add(time.Millisecond)) {
			t.Fatal("write", seq)
		}
	}
	got := r.Snapshot()
	if got.Count != MovementPredictionHistorySize || got.Samples[0].Seq != 10 || got.Samples[15].Seq != 25 || got.InFlight.Seq != 0 {
		t.Fatal("ring bounds", got)
	}
	got.Samples[0].Seq = 1
	if r.Snapshot().Samples[0].Seq != 10 {
		t.Fatal("snapshot aliases ring")
	}
	r.Begin(26, protocol.DirectionStop, start.Add(2*time.Second))
	if r.Confirm(27, start.Add(2*time.Second)) {
		t.Fatal("wrong reservation confirmed")
	}
	if r.Snapshot().Samples[15].Seq != 25 {
		t.Fatal("failed write overwrote history")
	}
	r.Begin(26, protocol.DirectionStop, start.Add(3*time.Second))
	if r.Confirm(26, start.Add(2*time.Second)) {
		t.Fatal("backwards time accepted")
	}
}

func TestMovementInputRingExactLocalBinding(t *testing.T) {
	var ring MovementInputRing
	now := time.Now()
	ring.BeginBound(1, protocol.DirectionRight, now, 10, 1)
	if s := ring.Snapshot(); s.InFlight.BindingEpoch != 10 || s.InFlight.IntentID != 1 || s.Count != 0 {
		t.Fatal(s)
	}
	if !ring.Confirm(1, now.Add(time.Millisecond)) {
		t.Fatal("confirm")
	}
	// Reused intent ID under a different local predictor scope must remain
	// distinguishable, even when the actual cardinal direction is identical.
	ring.BeginBound(2, protocol.DirectionRight, now.Add(time.Second), 11, 1)
	if !ring.Confirm(2, now.Add(time.Second+time.Millisecond)) {
		t.Fatal("confirm")
	}
	s := ring.Snapshot()
	if s.Samples[0].BindingEpoch != 10 || s.Samples[1].BindingEpoch != 11 || s.Samples[0].IntentID != s.Samples[1].IntentID {
		t.Fatal(s)
	}
	ring.BeginBound(3, protocol.DirectionRight, now.Add(2*time.Second), 11, 0)
	if !ring.Confirm(3, now.Add(2*time.Second+time.Millisecond)) {
		t.Fatal("unbound confirm")
	}
	s = ring.Snapshot()
	if s.Samples[2].IntentID != 0 || s.Samples[2].BindingEpoch != 0 {
		t.Fatal("partial binding trusted")
	}
}
