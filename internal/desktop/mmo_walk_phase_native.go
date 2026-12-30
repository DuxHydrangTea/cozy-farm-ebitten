//go:build !js

package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// One visual-only walk clock per local actor. Prediction and authority
// select the visible feet, never separate animation phases. A held direction
// with a moving authority may freeze the current cel on a short visual hold.
// Neither the phase nor the facing override participates in action authority.
type mmoWalkPhase struct {
	generation    uint64
	last          world.Vec
	stride        float64
	have, focused bool
}

func (w *mmoWalkPhase) present(generation uint64, pos world.Vec, visualFacing protocol.Direction, visualMoving, authorityMoving bool, held protocol.Direction, focused bool) (walk bool, stride float64, facing protocol.Direction) {
	reset := !w.have || w.generation != generation || w.focused != focused || world.Dist2(w.last, pos) > 32*32
	delta := pos.Sub(w.last)
	w.generation, w.last, w.focused, w.have = generation, pos, focused, true
	if reset {
		w.stride = 0
		delta = world.Vec{}
	}
	movingInput := protocol.IsMoveDirection(held)
	walk = focused && (visualMoving || (movingInput && authorityMoving))
	facing = visualFacing
	if walk && movingInput {
		facing = protocol.FacingDirection(held)
	}
	if !walk {
		w.stride = 0
		return false, 0, facing
	}
	axis := held
	if !movingInput {
		axis = visualFacing
	}
	dx, dy := protocol.DirectionVector(axis)
	// Only forward progress contributes; backward correction doesn't rewind
	// or speed up the animation. Diagonal steps use their full unit vector.
	along := math.Max(0, delta.X*dx+delta.Y*dy)
	w.stride = math.Mod(w.stride+along, 63)
	return true, w.stride, facing
}
