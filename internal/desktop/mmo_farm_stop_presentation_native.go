//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// A physical Stop must cancel prediction immediately, but switching to the
// intentionally 100ms-delayed V1 interpolator also jumps the visible player
// backwards. This bounded, render-only handoff preserves the actually drawn
// feet while a matching healthy authority catches up, then settles at its
// confirmed Stop. Never a movement, input, reach, or action witness.
type mmoFarmStopPresentation struct {
	ready                  bool
	last                   prediction.Visual
	dir                    protocol.Direction
	started, sampled, seen time.Time
	authority              world.Vec
	actorStep              uint64
	stopped, sawMove       bool
}

func (h *mmoFarmStopPresentation) reset() { *h = mmoFarmStopPresentation{} }

func (h *mmoFarmStopPresentation) begin(last prediction.Visual, dir protocol.Direction, sampled, now time.Time, authority world.Vec, actorStep uint64, received time.Time, effective protocol.Direction, sweep prediction.Sweep) {
	h.reset()
	if !softDirection(dir) || protocol.FacingDirection(dir) != last.Facing || sampled.IsZero() || now.Before(sampled) || now.Sub(sampled) >= prediction.MaxHorizon ||
		actorStep == 0 || (effective != dir && effective != protocol.DirectionStop) || !softAligned(dir, authority, last.Position) || !softBound(authority, last.Position, sweep) ||
		received.IsZero() || now.Before(received) || now.Sub(received) >= prediction.MaxHorizon {
		return
	}
	*h = mmoFarmStopPresentation{ready: true, last: last, dir: dir, started: now, sampled: sampled, seen: received, authority: authority, actorStep: actorStep, sawMove: effective == dir}
}

// Exact matched observation only; the start clock is NEVER extended by a
// repeat frame or a newer packet. A hard gate, unexpected direction or
// discontinuity (including a blocked path) discards the presentation.
func (h *mmoFarmStopPresentation) advance(now time.Time, authority world.Vec, actorStep uint64, received time.Time, effective protocol.Direction, sweep prediction.Sweep) {
	if !h.ready {
		return
	}
	if received.Before(h.seen) || now.Before(received) || now.Sub(received) >= prediction.MaxHorizon ||
		now.Before(h.started) || now.Sub(h.started) >= prediction.MaxHorizon ||
		(effective != h.dir && effective != protocol.DirectionStop) ||
		(h.stopped && h.sawMove && effective != protocol.DirectionStop) ||
		!softAuthorityEdge(h.dir, h.authority, authority, h.actorStep, actorStep, sweep) ||
		!softBound(authority, h.last.Position, sweep) {
		h.reset()
		return
	}
	h.authority, h.actorStep, h.seen, h.stopped = authority, actorStep, received, effective == protocol.DirectionStop
	h.sawMove = h.sawMove || effective == h.dir
}

func (h *mmoFarmStopPresentation) sample(now time.Time, sweep prediction.Sweep) (prediction.Visual, bool) {
	if !h.ready || now.Before(h.started) || now.Sub(h.started) >= prediction.MaxHorizon ||
		now.Before(h.seen) || now.Sub(h.seen) >= prediction.MaxHorizon ||
		now.Before(h.sampled) || now.Sub(h.sampled) >= prediction.MaxHorizon ||
		!softBound(h.authority, h.last.Position, sweep) {
		h.reset()
		return prediction.Visual{}, false
	}
	pos := h.last.Position
	// No extra steps after key release. Hold if the server is still
	// walking toward our previously drawn feet. Otherwise converge only
	// toward the latest confirmed position, never through a collider.
	if h.stopped || softAxis(h.dir, h.authority) >= softAxis(h.dir, pos) {
		delta := h.authority.Sub(pos)
		distance := math.Sqrt(world.Dist2(pos, h.authority))
		maxAdvance := math.Min(prediction.StepPixels, 105*now.Sub(h.sampled).Seconds())
		if distance <= maxAdvance+1e-6 {
			pos = h.authority
		} else if maxAdvance > 0 {
			next := pos.Add(delta.Scale(maxAdvance / distance))
			if softBound(h.authority, next, sweep) && sweep(pos, next) {
				pos = next
			}
		}
	}
	h.last = prediction.Visual{Position: pos, Facing: protocol.FacingDirection(h.dir)}
	h.sampled = now
	return h.last, true
}
