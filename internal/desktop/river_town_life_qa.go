package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	"math"
	"sort"

	r "cozyfarm.local/golang/internal/world/river"
)

// The clock is the only artificial part of these opt-in demonstrations. Residents
// and dialogue are sampled from the live schedule; the player approaches on foot.
func (g *riverGame) prepareTownLifeQA(scene string) error {
	if err := g.prepareTownQA("town-square"); err != nil {
		return err
	}
	if scene == "town-life-plaza" {
		return g.townPlazaLifeQA()
	}
	s := g.s
	base := s.Minutes / r.Day * r.Day
	set := func(min, sub int) { s.Minutes = base + min; g.frame = g.frame - g.frame%r.TownLifeTicksPerMinute + sub }
	start := 12 * 60
	if scene == "town-life-evening" {
		start = 20 * 60
	}
	bubble := scene == "town-life-bubble"
	walking := scene == "town-life-noon"
	var target r.TownLifeActor
	var home r.Cell
	when, phase := 0, 0
	found := false
	for minute := start; minute <= start+14 && !found; minute++ {
		for sub := 0; sub < r.TownLifeTicksPerMinute && !found; sub += 30 {
			set(minute, sub)
			f := s.TownLife(sub, false)
			if !f.Enabled {
				return fmt.Errorf("active town has no resident schedules")
			}
			var candidates []r.TownLifeActor
			for _, a := range f.Actors[:f.Count] {
				if a.Merchant || a.Opacity != 1 || a.Moving != walking {
					continue
				}
				candidates = append(candidates, a)
			}
			// Keep the first walkable ambient near the plaza, rather than keying this
			// proof to a particular resident or injecting an artificial line.
			dist := func(a r.TownLifeActor) float64 { x, y := a.Pos.X-s.Player.X, a.Pos.Y-s.Player.Y; return x*x + y*y }
			sort.SliceStable(candidates, func(i, j int) bool { return dist(candidates[i]) < dist(candidates[j]) })
			for _, a := range candidates {
				cell := r.Locate(a.Pos)
				for _, off := range [][2]int{{1, 1}, {1, -1}, {1, 0}, {0, 1}, {0, -1}, {-1, 0}} {
					dst := cell.Add(off[0], off[1])
					if !s.Fits(dst.Center()) {
						continue
					}
					if _, e := townQAPath(s, dst); e != nil {
						continue
					}
					if e := g.townQAWalk(dst); e != nil {
						return e
					}
					set(minute, sub)
					if bubble {
						rf := s.TownLife(sub, true)
						eligible := false
						for _, real := range rf.Actors[:rf.Count] {
							if real.ID == a.ID && real.Line != "" {
								a = real
								eligible = true
								break
							}
						}
						if !eligible {
							continue
						}
					}
					target, home, when, phase, found = a, dst, minute, sub, true
					break
				}
				if found {
					break
				}
			}
		}
	}
	if !found {
		return fmt.Errorf("could not witness an active resident for %s", scene)
	}
	set(when, phase)
	// Motion proof: show that the observed on-screen gait is physical displacement
	// in the next clock sample, not an idle animation wearing the walk sprites.
	if walking {
		advanced := false
		for delta := 1; delta <= 25; delta++ {
			tick := phase + delta
			set(when+tick/r.TownLifeTicksPerMinute, tick%r.TownLifeTicksPerMinute)
			later := s.TownLife(g.frame%r.TownLifeTicksPerMinute, false)
			for _, actor := range later.Actors[:later.Count] {
				if actor.ID == target.ID && actor.Pos != target.Pos {
					advanced = true
					break
				}
			}
			if advanced {
				break
			}
		}
		if !advanced {
			return fmt.Errorf("resident %s did not move between schedule samples", target.ID)
		}
	}
	set(when, phase)
	fmt.Printf("PASS: native %s game-clock %02d:%02d subtick=%d residents=%d actor=%s (%.1f,%.1f), moving=%t, line=%q; player walked to %v\n", scene, when/60, when%60, phase, s.TownLife(phase, true).Count, target.ID, target.Pos.X, target.Pos.Y, target.Moving, target.Line, home)
	return nil
}

// A reproducible screenshot of two actual passers-by, not an NPC placement
// preset. Use the live town config as the landmark; the only controls are the
// QA clock and the same player walking path as the merchant regression.
func (g *riverGame) townPlazaLifeQA() error {
	var centre r.Cell
	ok := false
	for _, f := range c.Active().Town.Fixtures {
		if f.ID == "square-fountain" {
			centre = r.At(f.Cell[0], f.Cell[1])
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("this content pack has no square fountain")
	}
	home := centre.Add(2, 2)
	if err := g.townQAWalk(home); err != nil {
		return err
	}
	s := g.s
	base := s.Minutes / r.Day * r.Day
	foot := centre.Center()
	var first, second r.TownLifeActor
	minute, tick := -1, 0
	best := math.Inf(1)
	for m := 10 * 60; m < 15*60; m++ {
		s.Minutes = base + m
		for sub := 0; sub < r.TownLifeTicksPerMinute; sub += 10 {
			frame := s.TownLife(sub, false)
			if !frame.Enabled {
				return fmt.Errorf("current town has no authored resident schedules")
			}
			near := func(a r.TownLifeActor) float64 { return math.Hypot(a.Pos.X-foot.X, a.Pos.Y-foot.Y) }
			visible := func(a r.TownLifeActor) bool {
				if a.Merchant || a.Opacity != 1 || !a.Moving || near(a) > float64(5*r.Tile) {
					return false
				}
				// An actor walking behind the fountain base, or sharing the player's
				// feet, would be authentic but unreadable in a still.
				return (math.Abs(a.Pos.X-foot.X) > r.Tile || a.Pos.Y > foot.Y+8 || a.Pos.Y < foot.Y-32) && math.Hypot(a.Pos.X-s.Player.X, a.Pos.Y-s.Player.Y) > r.Tile
			}
			for i, a := range frame.Actors[:frame.Count] {
				if !visible(a) {
					continue
				}
				for _, b := range frame.Actors[i+1 : frame.Count] {
					if !visible(b) {
						continue
					}
					gap := math.Hypot(a.Pos.X-b.Pos.X, a.Pos.Y-b.Pos.Y)
					if gap < 24 || gap > 100 {
						continue
					}
					score := math.Max(near(a), near(b)) + 0.25*(near(a)+near(b)) + math.Abs(gap-52)*0.2 + math.Abs(float64(m-720))*0.01
					if score < best {
						best, first, second, minute, tick = score, a, b, m, sub
					}
				}
			}
		}
	}
	if minute < 0 {
		return fmt.Errorf("no daylight sample with two clearly visible actual walkers near the fountain")
	}
	s.Minutes = base + minute
	g.frame = g.frame - g.frame%r.TownLifeTicksPerMinute + tick
	fmt.Printf("PASS: town-life-plaza %02d:%02d subtick=%d, player walked to %v fountain=%v two real walkers %s=(%.1f,%.1f), %s=(%.1f,%.1f)\n", minute/60, minute%60, tick, home, centre, first.ID, first.Pos.X, first.Pos.Y, second.ID, second.Pos.X, second.Pos.Y)
	return nil
}
