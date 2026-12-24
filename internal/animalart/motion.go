package animalart

import (
	"cozyfarm.local/golang/internal/farm"
	"math"
)

// Motion is render-only: Facing uses the real dominant axis while Side
// retains the last horizontal direction for profiles without front/back art.
type Motion struct {
	Facing, Side int
	Moving       bool
}

func DefaultMotion() Motion { return Motion{Facing: farm.West, Side: farm.West} }

const headingEpsilon = .0002 // native world px per simulation tick

// ResolveMotion takes actual post-movement world displacement. A small
// near-zero step retains heading; on a near diagonal retain the last axis
// until the other one wins by 20%, but never keep a reversed sign.
func ResolveMotion(prior Motion, dx, dy float64) Motion {
	if prior.Side != farm.West && prior.Side != farm.East {
		prior.Side = farm.West
	}
	if prior.Facing < farm.South || prior.Facing > farm.East {
		prior.Facing = prior.Side
	}
	x, y := math.Abs(dx), math.Abs(dy)
	prior.Moving = false
	if math.IsNaN(x+y) || math.IsInf(x+y, 0) || max(x, y) < headingEpsilon {
		return prior
	}
	prior.Moving = true
	if x >= headingEpsilon {
		prior.Side = farm.West
		if dx > 0 {
			prior.Side = farm.East
		}
	}
	horizontal := prior.Facing == farm.West || prior.Facing == farm.East
	if x > 1.2*y {
		horizontal = true
	}
	if y > 1.2*x {
		horizontal = false
	}
	if horizontal {
		prior.Facing = prior.Side
	} else {
		prior.Facing = farm.North
		if dy > 0 {
			prior.Facing = farm.South
		}
	}
	return prior
}

func selectMotionFrame(species int, elapsed float64, index int, m Motion, shelter float64) (frame, bool) {
	// Invalid visual time cannot animate, but a stopped actor still faces
	// the side it reached. No independent oscillating clock sets the flip.
	if !supported(species) {
		return frame{}, false
	}
	if elapsed < 0 || elapsed >= 1e7 || math.IsNaN(elapsed) || index < 0 {
		m.Moving = false
	}
	s := specs[species]
	face := m.Facing
	side := m.Side
	if face == farm.West || face == farm.East {
		side = face
	}
	flip := (side == farm.East) != s.sideRight
	if species == farm.Bee {
		if !m.Moving {
			return frame{}, flip
		}
		return frame{0, (int(elapsed*8) + index%4) % 4}, flip
	}
	if s.vertical && (face == farm.North || face == farm.South) {
		idle, walk := 1, 4
		if face == farm.North {
			idle, walk = 2, 5
		}
		if !m.Moving {
			return frame{idle, 0}, false
		}
		return frame{walk, motionColumn(elapsed, index, s.walkCount)}, false
	}
	row, count := s.walkRow, s.walkCount
	wet := species == farm.Duck && float32(shelter) < .55
	if !m.Moving {
		if wet {
			return frame{7, 0}, flip
		}
		return frame{}, flip
	}
	if wet {
		row, count = 8, 4
	}
	return frame{row, motionColumn(elapsed, index, count)}, flip
}
func motionColumn(elapsed float64, index, count int) int {
	steps := math.Trunc(float64(float32(elapsed)*5 + float32(index)*.65))
	return int(math.Mod(steps, float64(count)))
}
