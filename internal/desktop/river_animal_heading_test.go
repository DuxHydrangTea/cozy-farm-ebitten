package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"math"
	"testing"
)

func TestRiverPenAnimalsTurnWithActualLiveMovement(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 10000
	g.updateRiverAnimalHeadings()
	last := map[int]world.Vec{}
	signs := map[int]uint8{}
	for _, o := range g.s.Objects {
		if o.Kind.Pen() {
			for j, a := range o.Herd {
				last[a.ID] = g.s.AnimalPos(o, j, 0)
			}
		}
	}
	for range 1200 {
		g.advanceRiverFrame()
		for _, o := range g.s.Objects {
			if !o.Kind.Pen() {
				continue
			}
			for j, a := range o.Herd {
				p, m := g.riverPenAnimalPose(o, j)
				real := g.s.AnimalPos(o, j, float64(g.frame%120)/120)
				if p != real {
					t.Fatal("actual position changed")
				}
				dx := p.X - last[a.ID].X
				if math.Abs(dx) >= .0003 {
					want, mask := farm.West, uint8(1)
					if dx > 0 {
						want, mask = farm.East, 2
					}
					if m.Facing != want || !m.Moving {
						t.Fatalf("animal %d walks backward frame %d dx %g motion %+v", a.ID, g.frame, dx, m)
					}
					signs[a.ID] |= mask
				}
				last[a.ID] = p
			}
		}
	}
	for id := range last {
		if signs[id] != 3 {
			t.Fatal("did not see both actual directions", id, signs[id])
		}
	}
}
func TestRiverPenStopsRetainLastHeadingDuringShelter(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 1000
	g.updateRiverAnimalHeadings()
	// Advance the actual game clock into heavy rain. The real final pen
	// point snaps toward cover on this tick; never read the player's motion.
	for range 119 {
		g.advanceRiverFrame()
	}
	g.s.Phase, g.s.Remaining = 3, 100
	g.advanceRiverFrame()
	for _, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		for j, a := range o.Herd {
			_, m := g.riverPenAnimalPose(o, j)
			last := m.Facing
			side := m.Side
			g.advanceRiverFrame()
			_, stopped := g.riverPenAnimalPose(o, j)
			if stopped.Moving || stopped.Facing != last || stopped.Side != side {
				t.Fatalf("animal %d did not stay facing while sheltered: %v vs %v", a.ID, m, stopped)
			}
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
func TestPenRepositionDoesNotTurnFromTeleport(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 1000
	for range 200 {
		g.advanceRiverFrame()
	}
	for _, o := range g.s.Objects {
		if !o.Kind.Pen() || len(o.Herd) == 0 {
			continue
		}
		p, old := g.riverPenAnimalPose(o, 0)
		o.Foot = r.At(o.Foot.Row, o.Foot.Col+10)
		q, new := g.riverPenAnimalPose(o, 0)
		if q.X-p.X != 160 || q.Y != p.Y || old.Facing != new.Facing {
			t.Fatalf("teleport changed heading or path %v %v, %v %v", p, q, old, new)
		}
	}
}
