//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// Detached last-displayed visual. Holds only the feet actually sampled for
// presentation, not a simulation step or any authoritative state. Update
// grants a one-frame permit after checking the exact current scope/gates;
// Draw can only keep or interpolate toward an already-bounded core sample.
type mmoSoftPresentation struct {
	last                                   prediction.Visual
	have, paused, ready, waiting, resuming bool
	rebase                                 bool
	haveAuthority                          bool
	previousAuthority                      world.Vec
	previousActorStep                      uint64
	dir                                    protocol.Direction
	authoritative, newest                  world.Vec
	received, sampled                      time.Time
}

func (h *mmoSoftPresentation) reset() { *h = mmoSoftPresentation{} }
func softDirection(d protocol.Direction) bool {
	return d.IsMoving()
}
func softAxis(d protocol.Direction, p world.Vec) float64 {
	ux, uy := d.UnitVector()
	return ux*p.X + uy*p.Y
}
func softFinite(p world.Vec) bool {
	return !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0)
}
func softSweep(a, b world.Vec, sweep prediction.Sweep) bool {
	if sweep == nil || !softFinite(a) || !softFinite(b) {
		return false
	}
	if a.X == b.X || a.Y == b.Y {
		return sweep(a, b)
	}
	midX := world.Vec{X: b.X, Y: a.Y}
	if sweep(a, midX) && sweep(midX, b) {
		return true
	}
	midY := world.Vec{X: a.X, Y: b.Y}
	return sweep(a, midY) && sweep(midY, b)
}

// Cardinal inputs keep exact axis alignment. Diagonal inputs permit forward
// or backward movement in the same quadrant (including axis-separated wall
// slides), while rejecting transverse jumps.
func softAligned(d protocol.Direction, a, b world.Vec) bool {
	if !d.IsDiagonal() {
		return (d == protocol.DirectionLeft || d == protocol.DirectionRight) && a.Y == b.Y ||
			(d == protocol.DirectionUp || d == protocol.DirectionDown) && a.X == b.X
	}
	ux, uy := d.UnitVector()
	dx, dy := b.X-a.X, b.Y-a.Y
	const eps = 1e-6
	return (dx*ux >= -eps && dy*uy >= -eps) || (dx*ux <= eps && dy*uy <= eps)
}

// Each validated ActorStep allows at most one existing server step. This
// checks discontinuities only; it never derives local simulation coverage
// or extends the prediction horizon.
func softAuthorityEdge(d protocol.Direction, a, b world.Vec, from, to uint64, sweep prediction.Sweep) bool {
	if !softDirection(d) || !softAligned(d, a, b) || to < from || sweep == nil {
		return false
	}
	maxDist := float64(to-from)*prediction.StepPixels + 1e-6
	if d.IsDiagonal() {
		ux, uy := d.UnitVector()
		dx, dy := b.X-a.X, b.Y-a.Y
		if dx*ux < -1e-6 || dy*uy < -1e-6 || math.Hypot(dx, dy) > maxDist {
			return false
		}
		return a == b || softSweep(a, b, sweep)
	}
	distance := softAxis(d, b) - softAxis(d, a)
	return distance >= 0 && distance <= maxDist && (a == b || softSweep(a, b, sweep))
}

// Record only an independently consumed healthy pair. A rejected edge
// clears visual memory; authority and core continue on their existing path.
func (h *mmoSoftPresentation) proveMotion(actual, newest world.Vec, actualStep, newestStep uint64, sweep prediction.Sweep) bool {
	if actualStep == 0 || !softAuthorityEdge(h.dir, actual, newest, actualStep, newestStep, sweep) ||
		h.haveAuthority && !softAuthorityEdge(h.dir, h.previousAuthority, actual, h.previousActorStep, actualStep, sweep) {
		h.reset()
		return false
	}
	h.previousAuthority, h.previousActorStep, h.haveAuthority = actual, actualStep, true
	return true
}

func softWithin(a, p world.Vec) bool {
	return !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0) &&
		world.Dist2(a, p) <= prediction.MaxAheadPixels*prediction.MaxAheadPixels+1e-6
}
func softBound(a, p world.Vec, sweep prediction.Sweep) bool {
	return sweep != nil && softWithin(a, p) && softSweep(a, p, sweep)
}
func (h *mmoSoftPresentation) begin(dir protocol.Direction) {
	h.ready = false
	if !softDirection(dir) || h.have && h.last.Facing != dir {
		h.reset()
		return
	}
	h.dir = dir
}

// No receipt from a mismatched frame can extend existing proof: caller
// supplies the actually consumed receipt and both actual/newest verified
// positions. A changed direction, hard lock or unsafe geometry clears hold.
func (h *mmoSoftPresentation) prove(now time.Time, auth, newest world.Vec, received time.Time, sweep prediction.Sweep, checkSweep bool) bool {
	if !h.have || !softDirection(h.dir) || h.last.Facing != h.dir || now.Before(received) || received.IsZero() ||
		now.Sub(received) >= prediction.MaxHorizon || h.sampled.IsZero() || now.Before(h.sampled) || now.Sub(h.sampled) >= prediction.MaxHorizon ||
		!softAligned(h.dir, auth, h.last.Position) || !softAligned(h.dir, newest, h.last.Position) ||
		!softWithin(auth, h.last.Position) || !softWithin(newest, h.last.Position) || sweep == nil ||
		checkSweep && (!softSweep(auth, h.last.Position, sweep) || !softSweep(newest, h.last.Position, sweep)) {
		h.reset()
		return false
	}
	h.authoritative, h.newest, h.received = auth, newest, received
	h.ready = true
	return true
}

func (h *mmoSoftPresentation) prepare(now time.Time, auth, newest world.Vec, received time.Time, wait bool, sweep prediction.Sweep) bool {
	if !h.prove(now, auth, newest, received, sweep, true) {
		return false
	}
	h.paused, h.waiting = true, wait
	if wait {
		h.resuming = false
	}
	return true
}

// Matched healthy observations arm, but do not enter, a visual pause.
// Draw retains the previous actually displayed sample only if its valid
// current core candidate would move backward along the unchanged input.
func (h *mmoSoftPresentation) armRebase(now time.Time, auth, newest world.Vec, received time.Time, sweep prediction.Sweep) {
	if h.have {
		// Normal forward frames need no extra collision scan. The
		// permit is only usable after Draw checks the actual sweeps.
		h.prove(now, auth, newest, received, sweep, false)
	}
}
func (h *mmoSoftPresentation) permit(now time.Time, sweep prediction.Sweep) bool {
	return h.ready && !now.Before(h.received) && now.Sub(h.received) < prediction.MaxHorizon &&
		!now.Before(h.sampled) && now.Sub(h.sampled) < prediction.MaxHorizon &&
		softBound(h.authoritative, h.last.Position, sweep) && softBound(h.newest, h.last.Position, sweep)
}
func (h *mmoSoftPresentation) candidateSafe(v prediction.Visual, sweep prediction.Sweep) bool {
	return v.Facing == h.dir && softAligned(h.dir, h.last.Position, v.Position) &&
		softBound(h.authoritative, v.Position, sweep) && softBound(h.newest, v.Position, sweep) &&
		softSweep(h.last.Position, v.Position, sweep)
}
func (h *mmoSoftPresentation) sample(now time.Time, v prediction.Visual, ok bool, sweep prediction.Sweep) (prediction.Visual, bool) {
	if !h.paused {
		if !ok {
			h.reset()
			return v, false
		}
		if h.have && softAxis(h.dir, v.Position) < softAxis(h.dir, h.last.Position) &&
			h.permit(now, sweep) && h.candidateSafe(v, sweep) {
			h.paused, h.rebase, h.waiting, h.resuming = true, true, false, false
		} else {
			h.last, h.sampled, h.have = v, now, true
			return v, true
		}
	}
	if !h.permit(now, sweep) || h.rebase && !h.waiting && (!ok || !h.candidateSafe(v, sweep)) {
		h.reset()
		return v, ok
	}
	// During missing proof or budget wait never advance even a partial step.
	// Once the current server pose has caught up and a valid sampled edge is
	// available, move only toward that sample, never past it or backwards.
	pos := h.last.Position
	if !h.waiting && ok && h.candidateSafe(v, sweep) && (h.resuming || softAxis(h.dir, h.authoritative) >= softAxis(h.dir, pos)) && softAxis(h.dir, v.Position) >= softAxis(h.dir, pos) {
		h.resuming = true
		delta := v.Position.Sub(pos)
		distance := math.Sqrt(world.Dist2(pos, v.Position))
		// Presentation easing, not simulation: at most two normal display
		// ticks of already proven candidate distance; no extrapolation.
		maxAdvance := math.Min(prediction.StepPixels, 210*now.Sub(h.sampled).Seconds())
		if distance <= maxAdvance+1e-6 {
			h.paused, h.waiting, h.resuming, h.rebase = false, false, false, false
			h.last, h.sampled, h.have = v, now, true
			return v, true
		}
		if distance > 0 && maxAdvance > 0 {
			next := pos.Add(delta.Scale(maxAdvance / distance))
			if softBound(h.authoritative, next, sweep) && softBound(h.newest, next, sweep) && softSweep(pos, next, sweep) {
				pos = next
			}
		}
	}
	shown := prediction.Visual{Position: pos, Facing: h.dir, Moving: pos != h.last.Position || h.waiting || h.rebase}
	h.last, h.sampled = shown, now
	return shown, true
}
