package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

// Velocity is in world pixels per 60 Hz update. The caller owns it so that
// loading a farm never resumes a slide.
func (s *State) MoveWithInertia(v, input world.Vec, run, aiming bool) world.Vec {
	v = motionVelocity(v, input, run, aiming)
	before := s.Player
	s.Move(v.X, v.Y)
	if before.X == s.Player.X {
		v.X = 0
	}
	if before.Y == s.Player.Y {
		v.Y = 0
	}
	return v
}

func motionVelocity(v, input world.Vec, run, aiming bool) world.Vec {
	speed := 1.75
	if run {
		speed = 2.9
	}
	if aiming {
		speed = .7
	}
	target := world.Vec{}
	if n := math.Hypot(input.X, input.Y); n > 0 {
		// Preserve the magnitude of an analog stick, but keep digital
		// diagonals and full sticks within the same top-speed envelope.
		target = input.Scale(speed / max(1., n))
	}
	accel := .35
	if target == (world.Vec{}) {
		accel = .48
	} else if v.X*target.X+v.Y*target.Y < 0 {
		accel = .62
	}
	delta := target.Sub(v)
	if n := math.Hypot(delta.X, delta.Y); n <= accel {
		v = target
	} else {
		v = v.Add(delta.Scale(accel / n))
	}
	return v
}
