package river

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	"encoding/json"
	"math"
	"testing"
)

func TestTownYardsClockMotionContactAndEconomy(t *testing.T) {
	s := lifeTown(t)
	d := c.Active().TownAnimals
	if d == nil || len(d.Animals) < 6 {
		t.Fatal("expected inhabited residential yards")
	}
	savedMinutes := s.Minutes
	before, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	moved, rested := map[string]bool{}, map[string]bool{}
	// Sample every actual simulation tick through dawn, dusk, and midnight;
	// check continuity, real facing, walk frames vs stationary activity, and
	// ground/portal restrictions. No hidden clock or private pen state.
	for i := range d.Animals {
		a := &d.Animals[i]
		l := &d.Looks[a.LookIndex()]
		var prev YardPose
		var visible bool
		frames := map[int]bool{}
		for tick := 0; tick < Day*TownLifeTicksPerMinute; tick++ {
			p, ok := yardPose(a, l, tick)
			if !ok {
				visible = false
				continue
			}
			if p.Look != a.LookIndex() || p.ID != a.ID || p.Column >= l.Clips[p.Clip].Count || p.Column < 0 {
				t.Fatal(p)
			}
			cell := At(int(p.Y)/16, int(p.X)/16)
			if c.Active().Town.GroundAt(cell.Row, cell.Col) != "grass" || !s.Fits(cell.Center()) {
				t.Fatal("animal in inaccessible ground", cell, p)
			}
			if visible {
				dist := math.Abs(p.X-prev.X) + math.Abs(p.Y-prev.Y)
				if dist > 16/float64(a.Travel)+1e-8 {
					t.Fatalf("actor teleported at %d %s %f", tick, p.ID, dist)
				}
				if p.Moving && prev.Moving && p.Clip == prev.Clip && dist > 0 {
					if (p.X > prev.X) != p.Flip {
						t.Fatal("facing backward", p)
					}
					moved[p.ID] = true
					frames[p.Column] = true
				}
				if !p.Moving && !prev.Moving && p.Clip == prev.Clip {
					if dist != 0 {
						t.Fatal("sliding at rest", p)
					}
					rested[p.ID] = true
				}
			}
			prev, visible = p, true
		}
		if !moved[a.ID] || !rested[a.ID] || len(frames) < 2 {
			t.Fatalf("no real walk/rest for %s", a.ID)
		}
	}
	s.Minutes = 11 * 60
	af := s.TownAnimals(46)
	if af.Count != len(d.Animals) || af != s.TownAnimals(46) {
		t.Fatal("not deterministic midday")
	}
	s.Minutes = savedMinutes
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("ambient observation mutated state")
	}
	if New().TownAnimals(0).Count != 0 {
		t.Fatal("residential animals leaked into farm zone")
	}
}
