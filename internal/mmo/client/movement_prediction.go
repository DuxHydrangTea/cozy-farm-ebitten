package client

import (
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

const MovementPredictionHistorySize = 16

// SentAt is the local monotonic reservation time immediately before Write.
// CompletedAt is nonzero only after Write succeeded. These observations are
// local visual reconciliation inputs, never authority and never wire fields.
type MovementInputSample struct {
	Seq uint64
	// Only an explicitly bound local edge can justify replay. IDs can restart
	// after scope reset, so the caller supplies a different opaque epoch.
	BindingEpoch, IntentID uint64
	Direction              protocol.Direction
	SentAt, CompletedAt    time.Time
}

type MovementInputHistory struct {
	Samples  [MovementPredictionHistorySize]MovementInputSample
	Count    int
	InFlight MovementInputSample
}

// The owning connection serializes all methods under its existing mutex.
// Freshness, authority, and connection lifetime remain the caller's gates.
type MovementInputRing struct {
	samples     [MovementPredictionHistorySize]MovementInputSample
	next, count int
	inFlight    MovementInputSample
}

func (r *MovementInputRing) Begin(seq uint64, d protocol.Direction, at time.Time) {
	r.BeginBound(seq, d, at, 0, 0)
}

// BeginBound records the edge captured under the same lock as the actual
// direction/seq reservation. Neither local ID is serialized into MoveRequest.
func (r *MovementInputRing) BeginBound(seq uint64, d protocol.Direction, at time.Time, bindingEpoch, intentID uint64) {
	if bindingEpoch == 0 || intentID == 0 {
		bindingEpoch, intentID = 0, 0
	}
	r.inFlight = MovementInputSample{Seq: seq, Direction: d, SentAt: at, BindingEpoch: bindingEpoch, IntentID: intentID}
}
func (r *MovementInputRing) Confirm(seq uint64, at time.Time) bool {
	v := r.inFlight
	r.inFlight = MovementInputSample{}
	if seq == 0 || v.Seq != seq || v.SentAt.IsZero() || at.IsZero() || at.Before(v.SentAt) {
		return false
	}
	if r.count > 0 && seq <= r.samples[(r.next+MovementPredictionHistorySize-1)%MovementPredictionHistorySize].Seq {
		return false
	}
	v.CompletedAt = at
	r.samples[r.next] = v
	r.next = (r.next + 1) % MovementPredictionHistorySize
	r.count = min(r.count+1, MovementPredictionHistorySize)
	return true
}
func (r *MovementInputRing) Snapshot() (out MovementInputHistory) {
	out.Count = r.count
	out.InFlight = r.inFlight
	first := (r.next - r.count + MovementPredictionHistorySize) % MovementPredictionHistorySize
	for i := range r.count {
		out.Samples[i] = r.samples[(first+i)%MovementPredictionHistorySize]
	}
	return
}
