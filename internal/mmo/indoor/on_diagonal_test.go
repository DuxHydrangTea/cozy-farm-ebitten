package indoor

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

func TestOnIndoorDiagonalNormalizedAndStop(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	l, p := open(t, s, Identity{"account-diagonal", "farm-diagonal", "session-diagonal"}, e.Anchor, 1)
	origin := posePos(p)
	// The authored entrance must admit at least one diagonal away from the door.
	for _, d := range []struct {
		dir    protocol.Direction
		x, y   float64
		facing protocol.Direction
	}{
		{"up_left", -1, -1, protocol.DirectionUp}, {"up_right", 1, -1, protocol.DirectionUp},
		{"down_left", -1, 1, protocol.DirectionDown}, {"down_right", 1, 1, protocol.DirectionDown},
	} {
		target := origin.Add(world.Vec{X: d.x * StepPixels / math.Sqrt2, Y: d.y * StepPixels / math.Sqrt2})
		if !e.Anchor.Geometry().SweepClear(origin, target) {
			continue
		}
		if err := s.MoveInput(l, 1, d.dir); err != nil {
			t.Fatal(err)
		}
		s.Tick()
		q := snap(t, s, l)
		if math.Abs(math.Hypot(q.X-p.X, q.Y-p.Y)-StepPixels) > 1e-8 || math.Abs(q.X-target.X) > 1e-8 || math.Abs(q.Y-target.Y) > 1e-8 || q.Facing != d.facing || !q.Moving {
			t.Fatalf("invalid indoor diagonal: %v -> %v", p, q)
		}
		if err := s.MoveInput(l, 2, protocol.DirectionStop); err != nil {
			t.Fatal(err)
		}
		runTicks(s, 3)
		stop := snap(t, s, l)
		if stop.X != q.X || stop.Y != q.Y || stop.Moving || stop.AckSeq != 2 {
			t.Fatal("indoor stop drift", stop)
		}
		return
	}
	t.Fatal("no clear diagonal at indoor entrance")
}
