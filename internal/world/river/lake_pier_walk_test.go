package river

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

// Unlike the separate river bridge, this six-by-two-cell pier terminates in
// the lake. Both rows of plank tops are accessible from the western path.
func TestLakePierWalkTheWholeDeckAndBack(t *testing.T) {
	s := New()
	for _, row := range []int{94, 95} {
		start := At(row, 141).Center()
		s.Player = start
		for col := 142; col <= 147; col++ {
			p := At(row, col)
			if Land(p) != Dock {
				t.Fatalf("pier surface missing at %v", p)
			}
			for range Tile * 2 {
				s.Move(.5, 0)
			}
			if s.Player != p.Center() {
				t.Fatalf("walking east on row %d stopped at %+v before %v", row, s.Player, p)
			}
		}
		for range 6 * Tile * 2 {
			s.Move(-.5, 0)
		}
		if s.Player != start {
			t.Fatalf("cannot return to western approach on row %d: %+v", row, s.Player)
		}
	}
}

// A registered 96x32 top carries the player; the side of the pier, support
// posts and the moored boat drawn over water do not add walkable surface.
func TestLakePierSoleStopsAtTheActualPlankEdges(t *testing.T) {
	s := New()
	sole := currentSole()
	north := float64(94*Tile - sole.Top)
	south := float64(96*Tile - sole.Bottom)
	east := float64(148*Tile - sole.Right)
	insideSouth := math.Nextafter(south, math.Inf(-1))
	insideEast := math.Nextafter(east, math.Inf(-1))
	// The neighbouring northern water ends (exclusive) at the pier's top;
	// southern and eastern water begin (inclusive) at their near edges.
	stop := func(ok, no world.Vec) {
		t.Helper()
		if !s.Fits(ok) || s.Fits(no) {
			t.Fatalf("wrong resting edge: inside=%+v beyond=%+v", ok, no)
		}
		s.Player = ok
		s.Move(no.X-ok.X, no.Y-ok.Y)
		if s.Player != ok {
			t.Fatalf("crossed the plank edge from %+v to %+v", ok, s.Player)
		}
	}
	for col := 144; col <= 147; col++ {
		x := At(94, col).Center().X + .25
		stop(world.Vec{X: x, Y: north}, world.Vec{X: x, Y: math.Nextafter(north, math.Inf(-1))})
		stop(world.Vec{X: x, Y: insideSouth}, world.Vec{X: x, Y: south})
		for _, row := range []int{93, 96} {
			if p := At(row, col); Land(p) != Water || s.Walkable(p) {
				t.Fatalf("side trim/post extends walks into %v", p)
			}
		}
	}
	for _, y := range []float64{north, At(94, 147).Center().Y, At(95, 147).Center().Y, insideSouth} {
		stop(world.Vec{X: insideEast, Y: y}, world.Vec{X: east, Y: y})
	}
	// Both the closest mooring line and the solid-colored hull are over water.
	for _, q := range []world.Vec{{X: 2378, Y: 1522}, {X: 2397, Y: 1534}} {
		if Land(Locate(q)) != Water || s.Fits(q) {
			t.Fatalf("decorative boat became a floating platform at %+v", q)
		}
		start := At(95, 147).Center()
		s.Player = start
		s.Move(q.X-start.X, 0)
		if s.Player != start {
			t.Fatalf("fast input skipped lake between pier and hull: %+v", s.Player)
		}
	}
}
