package river

import (
	"math"

	"cozyfarm.local/golang/internal/world"
)

// DetourAssist is transient controller state, never part of State or a save.
// A single short, collision-witnessed sidestep is chosen only when held
// movement meets an obstacle. The player never follows a distant target.
type DetourAssist struct {
	owner     *State
	interior  bool
	town      bool
	direction world.Vec
	side      world.Vec
	remaining float64
	last      world.Vec
	origin    world.Vec
	attempted bool
	speed     float64
	active    bool
}

func (a *DetourAssist) Active() bool { return a != nil && a.active }
func (a *DetourAssist) Reset() {
	if a != nil {
		*a = DetourAssist{}
	}
}

type detourSweep func(world.Vec, world.Vec) bool

const (
	detourRange = 2 * Tile
	// A visible strip of forward progress must be available beyond the
	// corner. A long solid wall with no nearby edge does not cause drift.
	detourForwardClear = 8.
)

func detourDirection(input world.Vec) world.Vec {
	x, y := math.Abs(input.X), math.Abs(input.Y)
	if max(x, y) < .12 {
		return world.Vec{}
	}
	// Diagonal control already slides on the unblocked axis. Do not
	// override that intent, or small analogue deviations near 45 degrees.
	if y <= x*.2 {
		return world.Vec{X: math.Copysign(1, input.X)}
	}
	if x <= y*.2 {
		return world.Vec{Y: math.Copysign(1, input.Y)}
	}
	return world.Vec{}
}

func detourPlan(p, forward world.Vec, sweep detourSweep) (world.Vec, float64) {
	if forward == (world.Vec{}) || !sweep(p, p) {
		return world.Vec{}, 0
	}
	// A stable signed perpendicular tie-break; only choose a path whose
	// whole lateral leg AND forward leg fit the ordinary swept sole.
	side := world.Vec{X: -forward.Y, Y: forward.X}
	for d := 1; d <= detourRange; d++ {
		for _, k := range [...]float64{1, -1} {
			dir := side.Scale(k)
			q := p.Add(dir.Scale(float64(d)))
			if sweep(p, q) && sweep(q, q.Add(forward.Scale(detourForwardClear))) {
				return dir, float64(d)
			}
		}
	}
	return world.Vec{}, 0
}

func detourMagnitude(input world.Vec, run bool) float64 {
	speed := 1.75
	if run {
		speed = 2.9
	}
	return speed * min(1., math.Hypot(input.X, input.Y))
}

// detourDrySweep distinguishes solid props from world boundaries and
// water. Walking deliberately into a bank (for example to line up a
// fishing cast) must not make the player drift along the shore. The actual
// move still uses the fully authoritative object + terrain sweep.
func (s *State) detourDrySweep(a, b world.Vec) bool {
	sole := currentSole()
	l := min(a.X, b.X) + float64(sole.Left)
	r := max(a.X, b.X) + float64(sole.Right)
	t := min(a.Y, b.Y) + float64(sole.Top)
	d := max(a.Y, b.Y) + float64(sole.Bottom)
	w, h := Cols, Rows
	if s.InTown() {
		w, h = TownDimensions()
	}
	if !(l >= 0 && t >= 0 && r < float64(w*Tile) && d < float64(h*Tile)) {
		return false
	}
	if s.InTown() {
		return !townWaterBlocks(l, t, r, d)
	}
	for row := int(t) / Tile; row <= int(d)/Tile; row++ {
		for col := int(l) / Tile; col <= int(r)/Tile; col++ {
			if waterHitsBounds(At(row, col), l, t, r, d, currentGround) {
				return false
			}
		}
	}
	return true
}

// moveDetour keeps normal inertia and collision semantics untouched unless
// a current held direction cannot advance at all. The successful sidestep
// is executed through the exact same movement function in small increments.
func (s *State) moveDetour(v, input world.Vec, run, enabled, interior bool, a *DetourAssist, position func() world.Vec, sweep, dry detourSweep, move func(float64, float64), normal func(world.Vec) world.Vec) (world.Vec, bool) {
	forward := detourDirection(input)
	p := position()
	town := s.InTown()
	if a == nil {
		return normal(v), false
	}
	probe := forward.Scale(min(1., detourMagnitude(input, run)))
	blockedTerrain := func(at world.Vec) bool { return dry != nil && !dry(at, at.Add(probe)) }
	if a.attempted && (!enabled || (forward != (world.Vec{}) && blockedTerrain(p)) || forward != a.direction || a.owner != s || a.interior != interior || a.town != town || p != a.last || (a.Active() && v == (world.Vec{}))) {
		// Existing ordinary coast stays untouched, but a released/reversed
		// assisted step must not coast farther sideways or resume a route.
		if a.Active() {
			v = world.Vec{}
		}
		a.Reset()
	}
	stop := func() {
		// Do not reconsider another lateral plan until manual input changes
		// or the player genuinely progresses forward. This prevents
		// chaining 32-pixel flanks around an evolving/long blocker.
		a.active = false
		a.remaining = 0
		a.last = position()
	}
	step := func() (world.Vec, bool) {
		if a.remaining <= 0 {
			stop()
			return world.Vec{}, false
		}
		a.speed = min(detourMagnitude(input, run), a.speed+.35)
		n := min(a.speed, a.remaining)
		delta := a.side.Scale(n)
		if !sweep(p, p.Add(delta)) {
			stop()
			return world.Vec{}, false
		}
		move(delta.X, delta.Y)
		actual := position().Sub(p)
		if actual == (world.Vec{}) {
			stop()
			return world.Vec{}, false
		}
		a.remaining = max(0., a.remaining-math.Hypot(actual.X, actual.Y))
		a.last = position()
		return actual, true
	}
	if a.Active() {
		// Finish as soon as the local forward strip is open. No automatic
		// return to the old lane, and no continuation on button release.
		if a.remaining <= 0 || sweep(p, p.Add(forward.Scale(detourForwardClear))) {
			stop()
			v = world.Vec{}
		} else {
			return step()
		}
	}
	next := normal(v)
	q := position()
	if a.attempted {
		a.last = q
		progress := q.Sub(a.origin)
		if progress.X*forward.X+progress.Y*forward.Y >= 4 {
			a.Reset()
		}
	}
	if !enabled || forward == (world.Vec{}) || q != p || a.attempted {
		return next, false
	}
	// Do not steer when the input direction isn't actually blocked.
	// This also avoids redirecting a stationary/invalid action as a walk.
	if blockedTerrain(q) || sweep(q, q.Add(probe)) {
		return next, false
	}
	side, distance := detourPlan(q, forward, sweep)
	if distance == 0 {
		return next, false
	}
	*a = DetourAssist{owner: s, interior: interior, town: town, direction: forward, side: side, remaining: distance, last: q, origin: q, attempted: true, active: true}
	p = q
	return step()
}

// MoveWithDetour is the outdoor player controller. State.Move and the
// original MoveWithInertia remain the only ordinary movement primitives.
func (s *State) MoveWithDetour(v, input world.Vec, run, aiming, allowed bool, a *DetourAssist) (world.Vec, bool) {
	return s.moveDetour(v, input, run, allowed && !aiming && !s.InInterior(), false, a,
		func() world.Vec { return s.Player }, s.activeSweep, s.detourDrySweep, s.Move,
		func(v world.Vec) world.Vec { return s.MoveWithInertia(v, input, run, aiming) })
}

// MoveInteriorWithDetour shares the same bounded assist, but uses the
// interior's actual furniture/door/sole sweep and existing interior move.
func (s *State) MoveInteriorWithDetour(v, input world.Vec, run, allowed bool, a *DetourAssist) (world.Vec, bool) {
	if !s.InInterior() {
		a.Reset()
		return world.Vec{}, false
	}
	room, p := ActiveInteriorRoom(), s.Interior
	return s.moveDetour(v, input, run, allowed, true, a, s.InteriorPosition,
		func(from, to world.Vec) bool { return interiorSweep(room, p.Placements, from, to) }, nil,
		s.MoveInterior, func(v world.Vec) world.Vec {
			next := motionVelocity(v, input, run, false)
			before := s.InteriorPosition()
			s.MoveInterior(next.X, next.Y)
			after := s.InteriorPosition()
			if before.X == after.X {
				next.X = 0
			}
			if before.Y == after.Y {
				next.Y = 0
			}
			return next
		})
}
