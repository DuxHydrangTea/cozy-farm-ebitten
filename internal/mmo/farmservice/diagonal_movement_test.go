package farmservice

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"math"
	"testing"
)

func TestFarmAuthorityDiagonalStepAndStop(t *testing.T) {
	s, repo, _ := testService(t)
	l, p := openTest(t, s, owner, farmID, "diag")
	_, view := stateAt(t, repo, owner, farmID)
	dirs := []protocol.Direction{protocol.DirectionUpLeft, protocol.DirectionUpRight, protocol.DirectionDownLeft, protocol.DirectionDownRight}
	seq := uint64(0)
	start := world.Vec{X: p.X, Y: p.Y}
	done := 0
	for _, d := range dirs {
		dx, dy := protocol.DirectionVector(d)
		goal := start.Add(world.Vec{X: dx * MovementStepPixels, Y: dy * MovementStepPixels})
		if !view.FarmSweepClear(start, goal) {
			continue
		}
		seq++
		q := move(t, s, l, seq, d, 1)
		if !q.Moving || q.Facing != protocol.FacingDirection(d) || q.Prediction.EffectiveDirection != d || math.Hypot(q.X-goal.X, q.Y-goal.Y) > 1e-8 || math.Abs(math.Hypot(q.X-start.X, q.Y-start.Y)-MovementStepPixels) > 1e-8 {
			t.Fatal(d, q, goal)
		}
		seq++
		qstop := move(t, s, l, seq, protocol.DirectionStop, 1)
		if qstop.Moving || qstop.X != q.X || qstop.Y != q.Y || qstop.Prediction.EffectiveDirection != protocol.DirectionStop {
			t.Fatal("Stop", qstop)
		}
		start = goal
		done++
	}
	if done == 0 {
		t.Fatal("no open diagonal fixture")
	}
	if repo.commits != 0 {
		t.Fatal("movement tick wrote storage")
	}
}
func TestFarmAllDiagonalAuthorityAtOpenSpot(t *testing.T) {
	st := r.New()
	start := st.Player
	for _, d := range []protocol.Direction{protocol.DirectionUpLeft, protocol.DirectionUpRight, protocol.DirectionDownLeft, protocol.DirectionDownRight} {
		dx, dy := protocol.DirectionVector(d)
		end := start.Add(world.Vec{X: dx * MovementStepPixels, Y: dy * MovementStepPixels})
		if !st.FarmSweepClear(start, end) {
			t.Fatal("fixture blocked", d)
		}
		a := movementActor{view: st, pos: start, direction: d}
		a.step(1)
		if a.pos != end || !a.moving || a.facing != protocol.FacingDirection(d) {
			t.Fatal(d, a.pos, end, a.facing)
		}
	}
}
