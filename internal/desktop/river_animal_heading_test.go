package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPenAnimalsFollowAuthoritativePose(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 10000
	g.s.PreparePenLayouts()
	seen := map[int]map[r.LivestockAction]bool{}
	for tick := 0; tick < 1800; tick += 9 {
		g.s.Minutes = 720 + tick/120
		g.frame = tick
		for i, o := range g.s.Objects {
			if !o.Kind.Pen() {
				continue
			}
			for j, a := range o.Herd {
				p, visible := g.s.LivestockPoseAt(i, j, float64(tick%120)/120)
				actual, ok := g.riverLivestockPose(i, j)
				if ok != visible || actual != p {
					t.Fatal("renderer changed authoritative pose", a.ID, p, actual)
				}
				if !ok {
					continue
				}
				m := riverLivestockMotion(p)
				if (m.Action == animalart.LivestockWalk) != (p.Action == r.LivestockWalk) {
					t.Fatal("walk diverged", p, m)
				}
				if m.Distance != p.Distance || m.Elapsed != p.Elapsed {
					t.Fatal("clock/distance diverged", p, m)
				}
				if seen[a.ID] == nil {
					seen[a.ID] = map[r.LivestockAction]bool{}
				}
				seen[a.ID][p.Action] = true
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no actual livestock")
	}
	for id, acts := range seen {
		if !acts[r.LivestockWalk] || (!acts[r.LivestockIdle] && !acts[r.LivestockForage]) {
			t.Fatalf("animal %d missing stop/walk states: %v", id, acts)
		}
	}
}
func TestRiverPenProjectionPauseReducedAndWeather(t *testing.T) {
	g := farmCheckGame()
	for _, mode := range []struct{ minute, phase int }{{720, 0}, {720, 3}, {1320, 0}} {
		g.s.Minutes, g.s.Phase, g.s.Remaining = mode.minute, mode.phase, 500
		g.frame = 137
		g.s.PreparePenLayouts()
		before, _ := json.Marshal(g.s)
		for i, o := range g.s.Objects {
			if !o.Kind.Pen() {
				continue
			}
			for j := range o.Herd {
				a, ok := g.riverLivestockPose(i, j)
				g.ui = &Game{reduced: true}
				b, ok2 := g.riverLivestockPose(i, j)
				if ok != ok2 || a != b {
					t.Fatal("Reduced Motion changed world pose", a, b)
				}
				g.ui = &Game{}
				c, ok3 := g.riverLivestockPose(i, j)
				if ok3 != ok || a != c {
					t.Fatal("paused frame not deterministic", a, c)
				}
			}
		}
		after, _ := json.Marshal(g.s)
		if !bytes.Equal(before, after) {
			t.Fatal("pose mutated save")
		}
	}
}
func TestWildRiverDucksBothActualSwimDirections(t *testing.T) {
	for j := range 3 {
		flags := 0
		last, _ := riverLakeDuckPose(j, 0)
		for f := 1; f < 900; f++ {
			p, m := riverLakeDuckPose(j, f)
			dx := p.X - last.X
			if math.Abs(dx) >= .0003 {
				want, bit := farm.West, 1
				if dx > 0 {
					want, bit = farm.East, 2
				}
				if m.Facing != want || !m.Moving {
					t.Fatalf("duck %d backward at frame %d", j, f)
				}
				flags |= bit
			}
			last = p
		}
		if flags != 3 {
			t.Fatal("did not reverse on actual lake path", j)
		}
	}
}
func TestPenRepositionRejectsStaleIdentity(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 1000
	for _, o := range g.s.Objects {
		if !o.Kind.Pen() || len(o.Herd) == 0 {
			continue
		}
		o.Foot = r.At(-1, -1)
		if p, m := g.riverPenAnimalPose(o, 0); p != (world.Vec{}) || m.Moving {
			t.Fatal("stale object generated pose", p, m)
		}
	}
}
