//go:build !js

package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// The renderer owns this phase, not the predictor and not the durable farm.
// In particular a legal short visual hold while authority moves freezes the
// previous walk frame, rather than switching to idle and restarting at col2.
type mmoFarmWalkVisual struct {
	scope         mmoFarmCameraScope
	last          world.Vec
	stride        float64
	have, focused bool
}

func (m *mmoMovementUI) presentationDirection(frame int, focused bool) protocol.Direction {
	if focused && m.socket != nil && m.renderInputFrame == frame && softDirection(m.renderInput) {
		return m.renderInput
	}
	return protocol.DirectionStop
}

func (w *mmoFarmWalkVisual) present(scope mmoFarmCameraScope, visual prediction.Visual, pose client.FarmPose, held protocol.Direction, focused, hard bool) (bool, float64) {
	reset := !w.have || w.scope != scope || w.focused != focused || hard || world.Dist2(w.last, visual.Position) > 32*32
	delta := visual.Position.Sub(w.last)
	w.scope, w.last, w.focused, w.have = scope, visual.Position, focused, true
	if reset {
		w.stride = 0
		delta = world.Vec{}
	}
	// The held direction is presentation-only. A stationary authority
	// plus no approved visual movement remains idle (wall/true Stop).
	hold := focused && softDirection(held) && held == visual.Facing && pose.Moving && pose.Facing == held
	walk := focused && (visual.Moving || hold)
	if !walk {
		w.stride = 0
		return false, 0
	}
	var along float64
	switch visual.Facing {
	case protocol.DirectionRight:
		along = delta.X
	case protocol.DirectionLeft:
		along = -delta.X
	case protocol.DirectionDown:
		along = delta.Y
	case protocol.DirectionUp:
		along = -delta.Y
	}
	// A reverse authority correction is not another forward footstep.
	w.stride = math.Mod(w.stride+max(0, along), 63)
	return true, w.stride
}
