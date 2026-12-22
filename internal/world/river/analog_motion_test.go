package river_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/internal/world/river"
)

func TestRiverMotionPreservesProportionalAnalogSpeed(t *testing.T) {
	for _, row := range []struct {
		name        string
		in          world.Vec
		run, aiming bool
		want        float64
	}{
		{"half", world.Vec{X: .5}, false, false, .875},
		{"diagonal half", world.Vec{X: .3, Y: .4}, false, false, .875},
		{"half run", world.Vec{X: .5}, true, false, 1.45},
		{"half aiming", world.Vec{X: .5}, true, true, .35},
		{"digital diagonal", world.Vec{X: 1, Y: 1}, false, false, 1.75},
		{"digital straight", world.Vec{X: 1}, false, false, 1.75},
	} {
		t.Run(row.name, func(t *testing.T) {
			start := river.At(30, 30).Center()
			s := river.State{Player: start}
			var v world.Vec
			for range 24 {
				v = s.MoveWithInertia(v, row.in, row.run, row.aiming)
			}
			if got := math.Hypot(v.X, v.Y); math.Abs(got-row.want) > 1e-9 || s.Player == start {
				t.Fatalf("speed %.3f want %.3f, player %v", got, row.want, s.Player)
			}
		})
	}
}
func TestRiverMotionAnalogRespectsRiverCollision(t *testing.T) {
	s := river.New()
	s.Player = river.At(56, 170).Center()
	var v world.Vec
	for range 90 {
		v = s.MoveWithInertia(v, world.Vec{Y: .5}, false, false)
	}
	if cell := river.Locate(s.Player); cell != river.At(57, 170) || !s.Fits(s.Player) || math.Abs(v.Y) > 1e-9 {
		t.Fatalf("partial stick moved across the river rail: %v v=%v", cell, v)
	}
}
