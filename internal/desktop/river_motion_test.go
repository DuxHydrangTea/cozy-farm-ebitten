package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"math"
	"testing"
)

func TestRiverCoastAndSettle(t *testing.T) {
	for _, run := range []bool{false, true} {
		g := riverGame{s: &r.State{Player: r.At(76, 90).Center()}, moving: -1}
		top := 1.75
		if run {
			top = 2.9
		}
		for tick := 0; tick < 45; tick++ {
			g.stepRiver(riverInput{dx: 1}, 0, 0, run)
			if tick == 0 && (g.velocity.X <= 0 || g.velocity.X >= top) {
				t.Fatal("instant start")
			}
		}
		if g.velocity.X != top || g.follow.center.X >= g.s.Player.X {
			t.Fatal("missing inertia")
		}
		release := g.s.Player.X
		for tick := 0; tick < 60; tick++ {
			before := g.follow.center.X
			g.stepRiver(riverInput{}, 0, 0, run)
			if g.follow.center.X < before || g.follow.center.X > g.s.Player.X {
				t.Fatal("camera overshoot")
			}
		}
		drift := g.s.Player.X - release
		if drift <= 0 || drift >= r.Tile/2 || g.walk || g.follow.center != g.s.Player {
			t.Fatal("failed to settle", drift)
		}
		t.Logf("run=%v travel after release %.2f px", run, drift)
		for range 12 {
			g.stepRiver(riverInput{dx: 1}, 0, 0, run)
		}
		g.stepRiver(riverInput{dx: -1}, 0, 0, run)
		if g.velocity.X <= 0 || g.velocity.X >= top {
			t.Fatal("instant reversal")
		}
		for range 12 {
			g.stepRiver(riverInput{dx: -1}, 0, 0, run)
		}
		if math.Abs(g.velocity.X+top) > 1e-6 {
			t.Fatal("reversal never reached speed")
		}
		g.s.Player = r.At(54, 92).Center()
		g.stepRiver(riverInput{}, 0, 0, false)
		if g.follow.center != g.s.Player || g.velocity != (world.Vec{}) {
			t.Fatal("teleport retained motion")
		}
	}
}

func TestRiverSlideAlongWall(t *testing.T) {
	s := r.New()
	s.Player = s.Objects[0].Door().Center()
	s.Player.Y -= 8 // front wall now ends at +6; the top of the sole touches it here
	v := s.MoveWithInertia(world.Vec{X: 1, Y: -1}, world.Vec{X: 1, Y: -1}, false, false)
	if v.Y != 0 || v.X <= 0 || !s.Fits(s.Player) {
		t.Fatal("wall velocity", v)
	}
}
