package protocol

import "math"

// The new self envelope is used only when both endpoints explicitly negotiate
// this WebSocket subprotocol. The existing V1 move request and response DTOs
// must not acquire unnegotiated fields.
const MovementPredictionSubprotocol = "cozyfarm.move.predict.v1"
const FarmPredictionMessageType = "farm_prediction"

type MovementGate string

const (
	MovementReady     MovementGate = "ready"
	MovementBlocked   MovementGate = "blocked"
	MovementBusy      MovementGate = "busy"
	MovementTimeout   MovementGate = "timeout"
	MovementSuspended MovementGate = "suspended"
)

// MovementSelf is private to the authenticated connection. It contains no
// account/farm/session IDs and must never be appended to public peer records.
// ActorStep counts actual processed simulation ticks, including stops, not
// messages, displacement or global ticks that skipped this actor's lock.
type MovementSelf struct {
	Generation         uint64       `json:"generation" required:"true"`
	AcceptedSeq        uint64       `json:"accepted_seq" required:"true"`
	ProcessedSeq       uint64       `json:"processed_seq" required:"true"`
	ProcessedTick      uint64       `json:"processed_tick" required:"true"`
	ActorStep          uint64       `json:"actor_step" required:"true"`
	EffectiveDirection   Direction    `json:"effective_direction" required:"true"`
	EffectiveSinceTick   uint64       `json:"effective_since_tick" required:"true"`
	Gate                 MovementGate `json:"gate" required:"true"`
	PoseOnlyFromRevision int64        `json:"pose_only_from_revision,omitempty"`
}

func (s MovementSelf) Valid(serverTick uint64, moving bool) bool {
	if s.Generation == 0 || s.AcceptedSeq > math.MaxInt64 || s.ProcessedSeq > s.AcceptedSeq ||
		s.ProcessedTick > serverTick || s.ActorStep > s.ProcessedTick ||
		s.EffectiveSinceTick > s.ProcessedTick || s.PoseOnlyFromRevision < 0 {
		return false
	}
	if s.ActorStep == 0 {
		return s.ProcessedSeq == 0 && s.ProcessedTick == 0 && s.EffectiveSinceTick == 0 &&
			s.PoseOnlyFromRevision == 0 &&
			s.EffectiveDirection == DirectionStop && !moving && (s.Gate == MovementReady || s.Gate == MovementBusy)
	}
	if s.ProcessedTick == 0 || s.EffectiveSinceTick == 0 {
		return false
	}
	if s.EffectiveDirection.IsMoving() {
		return (s.Gate == MovementReady && moving) || (s.Gate == MovementBlocked && !moving)
	}
	if s.EffectiveDirection == DirectionStop {
		return !moving && (s.Gate == MovementReady || s.Gate == MovementBusy || s.Gate == MovementTimeout || s.Gate == MovementSuspended)
	}
	return false
}

// Validate monotonic metadata from the same negotiated private stream. A
// missing global tick is legal, but the consumer must not replay those
// omitted actor steps. Initial anchor is the only zero-step frame.
func (s MovementSelf) Follows(prev MovementSelf) bool {
	if s.Generation != prev.Generation || s.AcceptedSeq < prev.AcceptedSeq ||
		s.ProcessedSeq < prev.ProcessedSeq || s.ActorStep < prev.ActorStep ||
		s.ProcessedTick < prev.ProcessedTick || s.EffectiveSinceTick < prev.EffectiveSinceTick {
		return false
	}
	// Town can republish a snapshot in the same global tick (peer joins,
	// leaves) after another input is accepted. No processed boundary may
	// change in that case. Farm wire independently requires a new step.
	if s.ActorStep == prev.ActorStep {
		return s.ProcessedSeq == prev.ProcessedSeq && s.ProcessedTick == prev.ProcessedTick &&
			s.EffectiveDirection == prev.EffectiveDirection && s.EffectiveSinceTick == prev.EffectiveSinceTick && s.Gate == prev.Gate
	}
	if s.ProcessedTick <= prev.ProcessedTick || s.ActorStep-prev.ActorStep > s.ProcessedTick-prev.ProcessedTick {
		return false
	}
	if (s.ProcessedSeq != prev.ProcessedSeq || s.EffectiveDirection != prev.EffectiveDirection || s.Gate != prev.Gate) &&
		s.EffectiveSinceTick <= prev.ProcessedTick {
		return false
	}
	return true
}
