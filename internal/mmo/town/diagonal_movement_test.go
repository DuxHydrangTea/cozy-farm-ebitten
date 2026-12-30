package town

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"math"
	"testing"
)

func TestTownDiagonalNavigatorAndStepValidation(t *testing.T) {
	n := RiverNavigator{}
	p := n.Spawn()
	for _, d := range []protocol.Direction{protocol.DirectionUpLeft, protocol.DirectionUpRight, protocol.DirectionDownLeft, protocol.DirectionDownRight} {
		dx, dy := protocol.DirectionVector(d)
		end := p.Add(world.Vec{X: dx * StepPixels, Y: dy * StepPixels})
		if !r.TownSweepClear(p, end) {
			t.Fatalf("spawn fixture blocked %s %v", d, p)
		}
		got := n.Step(p, d)
		if got != end || math.Abs(math.Hypot(got.X-p.X, got.Y-p.Y)-StepPixels) > 1e-8 || !validStep(p, got, d) {
			t.Fatal(d, got, end)
		}
		if validStep(p, p.Add(world.Vec{X: math.Copysign(StepPixels, dx), Y: math.Copysign(StepPixels, dy)}), d) || validStep(p, p.Add(world.Vec{X: dx * StepPixels, Y: -dy * StepPixels}), d) {
			t.Fatal("overspeed or wrong axis accepted", d)
		}
	}
}
func TestTownAuthorityDiagonalPublicFacingAndStop(t *testing.T) {
	s := NewService(RiverNavigator{})
	l, res := mustJoin(t, s, 1, "")
	first := peer(t, s, l, res.PublicActorID)
	d := protocol.DirectionUpRight
	if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 1, Direction: d}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	q := peer(t, s, l, res.PublicActorID)
	if math.Abs(math.Hypot(q.X-first.X, q.Y-first.Y)-2*StepPixels) > 1e-8 || q.Facing != protocol.DirectionUp || q.Motion != protocol.MotionWalk {
		t.Fatal(q, first)
	}
	if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 2, Direction: protocol.DirectionStop}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	qstop := peer(t, s, l, res.PublicActorID)
	if qstop.X != q.X || qstop.Y != q.Y || qstop.Motion != protocol.MotionIdle {
		t.Fatal(qstop)
	}
}
