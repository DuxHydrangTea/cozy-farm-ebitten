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
	legacy := map[string]string{"courtyard-hen": "hen", "courtyard-rooster": "rooster", "yard-duck": "duck", "yard-goose": "goose", "west-ewe": "ewe", "west-pig": "pig", "garden-pollinator": "honeybee"}
	// Sample every actual simulation tick through dawn, dusk, and midnight;
	// check continuity, real facing, walk frames vs stationary activity, and
	// ground/portal restrictions. No hidden clock or private pen state.
	for i := range d.Animals {
		a := &d.Animals[i]
		l := &d.Looks[a.LookIndex()]
		if a.Mode == "water-static" || a.Mode == "land-static" {
			continue
		}
		if legacy[a.ID] != l.ID {
			t.Fatalf("unexpected legacy actor/look %s/%s", a.ID, l.ID)
		}
		delete(legacy, a.ID)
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
					if dx := p.X - prev.X; p.Flip != (dx != 0 && ((dx > 0) != (l.NativeSide == "east"))) {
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
	if len(legacy) != 0 {
		t.Fatal("missing legacy actors", legacy)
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

// Independently pin the headings read from the supplied source PNGs. A test
// that only trusts native_side would pass accidentally if an atlas were mislabeled.
func TestTownYardFacingOnActualLegAndAtRest(t *testing.T) {
	d := c.Active().TownAnimals
	side := map[string]string{"hen": "west", "rooster": "west", "duck": "west", "goose": "west", "ewe": "west", "pig": "west", "honeybee": "east"}
	for ai := range d.Animals {
		a := &d.Animals[ai]
		l := &d.Looks[a.LookIndex()]
		if a.Mode == "water-static" || a.Mode == "land-static" {
			continue
		}
		t.Run(l.ID, func(t *testing.T) {
			if side[l.ID] != l.NativeSide || side[l.ID] == "" {
				t.Fatal("sheet faces", side[l.ID], "configured", l.NativeSide)
			}
			vertical := l.ID == "ewe" || l.ID == "pig"
			if vertical && (l.Clips[l.North].Row != 5 || l.Clips[l.South].Row != 4 || l.Clips[l.NorthIdle].Row != 2 || l.Clips[l.SouthIdle].Row != 1) {
				t.Fatal("shipped front/rear sheet rows misregistered")
			}
			dawn := 6 * 60 * TownLifeTicksPerMinute
			dusk := 19 * 60 * TownLifeTicksPerMinute
			now := dawn + a.Delay
			for i, h := range a.Stops {
				prev := a.Stops[(i+len(a.Stops)-1)%len(a.Stops)]
				next := a.Stops[(i+1)%len(a.Stops)]
				ix, iy := h.Cell[1]-prev.Cell[1], h.Cell[0]-prev.Cell[0]
				for _, tick := range []int{now, now + h.Hold/2, now + h.Hold} {
					p, ok := yardPose(a, l, tick)
					if !ok || p.Moving || p.X != float64(h.Cell[1]*16+8) || p.Y != float64(h.Cell[0]*16+8) {
						t.Fatalf("still/arrival anchor tick %d: %+v", tick, p)
					}
					if iy != 0 {
						expect := 2
						if iy > 0 {
							expect = 1
						}
						if p.Flip || l.Clips[p.Clip].Row != expect {
							t.Fatalf("stop facing wrong way: %+v", p)
						}
					} else if p.Clip != h.Clip || p.Flip != ((ix > 0) != (side[l.ID] == "east")) {
						t.Fatalf("side rest/action changed heading %+v", p)
					}
				}
				duration := yardDistance(h, next) * a.Travel
				for _, phase := range []int{1, duration / 2, duration - 1} {
					p, _ := yardPose(a, l, now+h.Hold+phase)
					q, _ := yardPose(a, l, now+h.Hold+phase-1)
					dx, dy := p.X-q.X, p.Y-q.Y
					wantRow := l.Clips[l.Stride].Row
					if dy < 0 {
						wantRow = 5
					}
					if dy > 0 {
						wantRow = 4
					}
					if (dx == 0) == (dy == 0) || !p.Moving || l.Clips[p.Clip].Row != wantRow || p.Flip != (dx != 0 && ((dx > 0) != (side[l.ID] == "east"))) {
						t.Fatalf("displacement (%f,%f) disagrees with walk frame %+v", dx, dy, p)
					}
				}
				now += h.Hold + duration
			}
			p, _ := yardPose(a, l, dawn+a.Delay)
			for _, tick := range []int{dawn, dawn + a.Delay - 1, dusk - 1} {
				q, ok := yardPose(a, l, tick)
				if !ok || q.Moving || p.Clip != q.Clip || q.Flip != p.Flip || q.X != p.X || q.Y != p.Y {
					t.Fatalf("home pose jumps at %d %+v", tick, q)
				}
			}
			for _, tick := range []int{dawn - 1, dusk} {
				q, ok := yardPose(a, l, tick)
				if ok != (l.Night != "") || ok && (q.Moving || q.Clip != l.Night || q.X != p.X || q.Y != p.Y) {
					t.Fatal("wrong sleeping/shelter pose", q)
				}
			}
		})
		delete(side, l.ID)
	}
	if len(side) != 0 {
		t.Fatal("missing legacy look headings", side)
	}
}
