package protocol

import (
	"math"
	"testing"
)

func TestMoveDirectionsNormalizedPublicFacing(t *testing.T) {
	for _, d := range []Direction{DirectionUp, DirectionDown, DirectionLeft, DirectionRight, DirectionUpLeft, DirectionUpRight, DirectionDownLeft, DirectionDownRight} {
		x, y := DirectionVector(d)
		if !IsMoveDirection(d) || !IsFacingDirection(FacingDirection(d)) || math.Abs(math.Hypot(x, y)-1) > 1e-12 {
			t.Fatal(d, x, y, FacingDirection(d))
		}
		b := MovementSelf{Generation: 1, AcceptedSeq: 1, ProcessedSeq: 1, ProcessedTick: 1, ActorStep: 1, EffectiveDirection: d, EffectiveSinceTick: 1, Gate: MovementReady}
		if !b.Valid(1, true) {
			t.Fatal("private movement rejected", d)
		}
		b.Gate = MovementBlocked
		if !b.Valid(1, false) {
			t.Fatal("blocked movement rejected", d)
		}
	}
	if IsMoveDirection(DirectionStop) || IsMoveDirection("northwest") || IsFacingDirection(DirectionDownRight) {
		t.Fatal("bad direction accepted")
	}
}
