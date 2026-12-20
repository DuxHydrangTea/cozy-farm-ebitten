package town

import (
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestFestivalAndEveningBoundaries(t *testing.T) {
	for _, c := range []struct {
		day    int
		second float64
		phase  Schedule
		next   int
	}{
		{1, 120, Patrol, 7}, {7, 119.999, Patrol, 7}, {7, 120, Fair, 7}, {7, 419.999, Fair, 7}, {7, 420, Patrol, 14}, {7, 437.999, Patrol, 14}, {7, 438, ToEvening, 14}, {7, 493.999, ToEvening, 14}, {7, 494, Evening, 14}, {28, 421, Patrol, 35}, {LastDay, 600, Evening, 0}, {0, 0, Unknown, 0}, {7, 601, Unknown, 0}, {7, math.NaN(), Unknown, 0}} {
		if got := Phase(c.day, c.second); got != c.phase {
			t.Fatal(c, got)
		}
		d, ok := NextFairDay(c.day, c.second)
		if d != c.next || ok != (c.next != 0) {
			t.Fatalf("next fair %+v got %d %v", c, d, ok)
		}
	}
	if p := Positions(7, 120); p != ([2]world.Vec{{X: 739, Y: 432}, {X: 879, Y: 432}}) {
		t.Fatal(p)
	}
	if p := Positions(1, 494); p != eveningSpots {
		t.Fatal(p)
	}
	if p := Positions(1, 0); p[0] != (world.Vec{X: 600, Y: 503}) {
		t.Fatal(p)
	}
	if p := Positions(7, 420); p == Positions(7, 419.999) {
		t.Fatal("closed fair")
	}
	if PhaseLabel(1, 600, Mira, true) != "Phía tây quảng trường" || PhaseLabel(7, 120, Theo, false) != "At the plaza fair" || PhaseLabel(0, 0, Mira, true) != "" {
		t.Fatal("schedule label")
	}
}
func TestEveningPathCollisionAndReach(t *testing.T) {
	for _, npc := range []int{Mira, Theo} {
		for e := 437.; e <= 495; e += .25 {
			a, b := Positions(3, e)[npc], Positions(3, e+.25)[npc]
			if world.Dist2(a, b) >= 16 {
				t.Fatal("discontinuous", npc, e)
			}
			if p := world.Slide(world.Town, a, b.Sub(a)); world.Dist2(p, b) > .00001 {
				t.Fatal("route clips a solid", npc, e, a, b)
			}
		}
		p := Positions(3, 496)[npc]
		if target := KeyboardTarget(p, 3, 496); target != (world.Target{Kind: world.KindNPC, Index: npc}) {
			t.Fatal(target)
		}
		if pose := PoseAt(3, 496, npc, p, false, false); pose.Moving {
			t.Fatal(pose)
		}
	}
	if !PoseAt(3, 432, Mira, world.Vec{}, false, false).Moving || PoseAt(3, 432, Mira, world.Vec{}, false, true).Moving || PoseAt(7, 120, Theo, world.Vec{}, false, false).Moving {
		t.Fatal("idle/walk gating")
	}
	p := Positions(3, 400)[Mira]
	s := PoseAt(3, 400, Mira, p.Add(world.Vec{X: -30}), true, true)
	if s.Facing != "west" || s.Moving || s.Column != 4 {
		t.Fatal(s)
	}
}
func TestTalkAndCounterPriority(t *testing.T) {
	p := Positions(7, 120)[Mira]
	for _, dx := range []float64{0, 75.99, 76., 76.01} {
		got := KeyboardTarget(p.Add(world.Vec{X: -dx}), 7, 120)
		if (got.Kind == world.KindNPC) != (dx < 76) {
			t.Fatal(dx, got)
		}
	}
	for _, tc := range []struct {
		dx, click float64
		kind      world.Kind
		reachable bool
	}{{92, 0, world.KindNPC, true}, {92.001, 0, world.KindNPC, false}, {5, 27.999, world.KindNPC, true}, {5, 28, world.KindNone, false}} {
		// Click upward away from the bulletin; don't accidentally pick another landmark.
		hit, ok := PointerTarget(p.Add(world.Vec{Y: tc.dx}), p.Add(world.Vec{Y: -tc.click}), 7, 120, nil)
		if hit.Kind != tc.kind || ok != tc.reachable {
			t.Fatalf("%+v got %v %v", tc, hit, ok)
		}
	}
	painted := Positions(7, 120)
	hit, ok := PointerTarget(p, p, 7, 420, &painted)
	if hit.Kind != world.KindNPC || ok {
		t.Fatal("stale position allowed remote interaction", hit, ok)
	}
	for i, s := range world.Stalls {
		if id, ok := CounterAt(s.Add(world.Vec{Y: 87})); !ok || id != i {
			t.Fatal(i, id, ok)
		}
		if _, ok := CounterAt(s.Add(world.Vec{Y: 87.01})); ok {
			t.Fatal("strict outside stall")
		}
		old := [2]world.Vec{s, world.FountainPos}
		hit, ok := PointerTarget(s.Add(world.Vec{Y: 105}), s, 1, 0, &old)
		if !ok || hit != (world.Target{Kind: world.KindStall, Index: i}) {
			t.Fatal("stall loses priority", hit, ok)
		}
	}
}
func TestTownGateWalkToFairAndBack(t *testing.T) {
	p := world.TownStart
	walk := func(dst world.Vec) {
		t.Helper()
		for frame := 0; frame < 1200; frame++ {
			d := dst.Sub(p)
			len := math.Hypot(d.X, d.Y)
			if len < .0001 {
				return
			}
			if len > world.WalkingSpeed/60 {
				d = d.Scale((world.WalkingSpeed / 60) / len)
			}
			q := world.Slide(world.Town, p, d)
			if world.Dist2(q, p) < .0000001 {
				t.Fatalf("blocked going from %v to %v", p, dst)
			}
			p = q
		}
		t.Fatal("route limit")
	}
	route := []struct {
		leg world.Vec
		who int
	}{{world.Vec{X: 739, Y: 510}, -1}, {world.Vec{X: 739, Y: 444}, Mira}, {world.Vec{X: 739, Y: 510}, -1}, {world.Vec{X: 879, Y: 510}, -1}, {world.Vec{X: 879, Y: 444}, Theo}, {world.Vec{X: 879, Y: 510}, -1}, {world.Vec{X: 165, Y: 510}, -1}}
	for _, s := range route {
		walk(s.leg)
		if s.who >= 0 {
			if t0 := KeyboardTarget(p, 7, 120); t0 != (world.Target{Kind: world.KindNPC, Index: s.who}) {
				t.Fatal(t0)
			}
		}
	}
	if KeyboardTarget(p, 7, 120).Kind != world.KindGate {
		t.Fatal("return path")
	}
}
