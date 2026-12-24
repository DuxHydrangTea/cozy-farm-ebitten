package animalart

import (
	"cozyfarm.local/golang/internal/farm"
	"testing"
)

type motionCase struct {
	species       int
	heading, side int
	moving        bool
	shelter       float64
	row           int
	flip          bool
}

var motionCases = []motionCase{
	{farm.Chicken, farm.East, farm.East, true, 0, 1, true},
	{farm.Chicken, farm.West, farm.West, true, 0, 1, false},
	{farm.Chicken, farm.East, farm.East, false, 0, 0, true},
	{farm.Chicken, farm.North, farm.East, false, 0, 0, true},
	{farm.Duck, farm.East, farm.East, true, 0, 8, true},
	{farm.Duck, farm.West, farm.West, true, 0, 8, false},
	{farm.Duck, farm.West, farm.West, false, 0, 7, false},
	{farm.Duck, farm.East, farm.East, false, 0, 7, true},
	{farm.Duck, farm.East, farm.East, true, 1, 1, true},
	{farm.Cow, farm.West, farm.West, true, 0, 3, false},
	{farm.Cow, farm.East, farm.East, true, 0, 3, true},
	{farm.Cow, farm.North, farm.East, true, 0, 5, false},
	{farm.Cow, farm.South, farm.West, true, 0, 4, false},
	{farm.Cow, farm.North, farm.East, false, 0, 2, false},
	{farm.Cow, farm.South, farm.West, false, 0, 1, false},
	{farm.Sheep, farm.East, farm.East, true, 0, 3, true},
	{farm.Sheep, farm.North, farm.West, true, 0, 5, false},
	{farm.Sheep, farm.South, farm.West, false, 0, 1, false},
	{farm.Bee, farm.East, farm.East, true, 0, 0, false},
	{farm.Bee, farm.West, farm.West, true, 0, 0, true},
	{farm.Bee, farm.West, farm.West, false, 0, 0, true},
}

func TestActualMotionSelectsAuthoredDirectionOnly(t *testing.T) {
	for _, p := range motionCases {
		m := Motion{Facing: p.heading, Side: p.side, Moving: p.moving}
		for _, clock := range []float64{0, .1, 5, 19, 120} {
			f, flip := selectMotionFrame(p.species, clock, 0, m, p.shelter)
			if f.row != p.row || flip != p.flip {
				t.Fatalf("direction changed with clock: %+v %v %t", p, f, flip)
			}
			if !p.moving && f.col != 0 {
				t.Fatal("idle advanced")
			}
			found := false
			for _, allowed := range framesFor(p.species) {
				if allowed == f {
					found = true
				}
			}
			if !found {
				t.Fatal("missing authored frame", p, f)
			}
		}
	}
}
func TestMotionHeadingActualDisplacementAndIdleHysteresis(t *testing.T) {
	m := DefaultMotion()
	m = ResolveMotion(m, .1, 0)
	if m.Facing != farm.East || !m.Moving {
		t.Fatal(m)
	}
	m = ResolveMotion(m, 0, 0)
	if m.Facing != farm.East || m.Moving {
		t.Fatal("idle lost heading", m)
	}
	m = ResolveMotion(m, -.00001, .00001)
	if m.Facing != farm.East || m.Moving {
		t.Fatal("subpixel jitter flipped", m)
	}
	m = ResolveMotion(m, -.1, 0)
	if m.Facing != farm.West || !m.Moving {
		t.Fatal("reversal lost", m)
	}
	m = ResolveMotion(m, -.095, .1)
	if m.Facing != farm.West {
		t.Fatal("small diagonal changed axis", m)
	}
	m = ResolveMotion(m, -.07, .13)
	if m.Facing != farm.South || m.Side != farm.West {
		t.Fatal(m)
	}
	m = ResolveMotion(m, 0, -.1)
	if m.Facing != farm.North || m.Side != farm.West {
		t.Fatal(m)
	}
	m = ResolveMotion(m, 0, 0)
	if m.Facing != farm.North || m.Moving {
		t.Fatal(m)
	}
}
