package river

import c "cozyfarm.local/golang/content/river"

// Yard residents are deterministic observations of the same clock as NPCs.
// Not simulated farm animals: this query neither allocates pen IDs nor writes
// to the farm, its save, collisions, counters, clock, food or stock.
type YardPose struct {
	Look         int
	WaterStatic  bool
	LandStatic   bool `json:"LandStatic,omitempty"`
	ID, Clip     string
	X, Y         float64 // native ground anchor, not sprite top-left
	Column       int
	Flip, Moving bool // horizontal mirror of this look's native art
}
type YardFrame struct {
	Poses [c.MaxYardAnimals]YardPose
	Count int
}

func (s *State) TownAnimals(sub int) YardFrame {
	return s.TownAnimalsAt(LegacyTownPoseTime(sub))
}
func (s *State) TownAnimalsRealtime(secondWithinMinute float64) YardFrame {
	return s.TownAnimalsAt(RealtimeTownPoseTime(secondWithinMinute))
}
func (s *State) TownAnimalsAt(clock TownPoseTime) YardFrame {
	var out YardFrame
	reg := c.Active()
	if !s.InTown() || s.TownVisit.Zone != reg.Town.ID || reg.TownAnimals == nil {
		return out
	}
	tick := clock.tick(townMinuteOfDay(s.Minutes))
	for i := range reg.TownAnimals.Animals {
		a := &reg.TownAnimals.Animals[i]
		l := &reg.TownAnimals.Looks[a.LookIndex()]
		p, ok := yardPoseAt(a, l, tick, clock.ticksPerMinute())
		if ok {
			out.Poses[out.Count] = p
			out.Count++
		}
	}
	return out
}
func yardPose(a *c.YardAnimal, l *c.YardLook, tick int) (YardPose, bool) {
	return yardPoseAt(a, l, tick, TownLifeTicksPerMinute)
}
func yardPoseAt(a *c.YardAnimal, l *c.YardLook, tick, perMinute int) (YardPose, bool) {
	if a.Mode == "water-static" {
		if a.Water == nil {
			return YardPose{}, false
		}
		return stationaryYardPoseAt(a, l, tick, perMinute, a.Water.Anchor, a.Water.Sequence, true)
	}
	if a.Mode == "land-static" {
		if a.Land == nil {
			return YardPose{}, false
		}
		return stationaryYardPoseAt(a, l, tick, perMinute, a.Land.Anchor, a.Land.Sequence, false)
	}
	open, close := a.Visibility()
	dawn, dusk := open*perMinute, close*perMinute
	home := a.Stops[0]
	p := YardPose{ID: a.ID, Look: a.LookIndex(), X: float64(home.Cell[1]*16 + 8), Y: float64(home.Cell[0]*16 + 8)}
	atClip := func(id string, t int) (YardPose, bool) {
		clip := l.Clips[id]
		p.Clip = id
		p.Column = (max(0, t) / clip.Ticks) % clip.Count
		return p, true
	}
	// A stop inherits the incoming leg, not the next target. Only choose an
	// authored front/back idle while upright; e.g. there is no north-facing
	// sleep for a sheep. A side-only curled-up pose retains its last side.
	hold := func(i int, id string, phase int, night bool) (YardPose, bool) {
		h := a.Stops[i]
		n := len(a.Stops)
		prev := a.Stops[(i+n-1)%n]
		dx, dy := h.Cell[1]-prev.Cell[1], h.Cell[0]-prev.Cell[0]
		if !night && dy != 0 {
			front := l.NorthIdle
			if dy > 0 {
				front = l.SouthIdle
			}
			if front != "" {
				p.Flip = false
				return atClip(front, phase)
			}
		}
		for step := 1; dx == 0 && step < n; step++ {
			last := a.Stops[(i+n-step)%n]
			earlier := a.Stops[(i+2*n-step-1)%n]
			dx = last.Cell[1] - earlier.Cell[1]
		}
		// Vertical-only legacy packs have no horizontal heading to mirror.
		p.Flip = dx != 0 && ((dx > 0) != (l.NativeSide == "east"))
		return atClip(id, phase)
	}
	if tick < dawn || tick >= dusk {
		if l.Night == "" {
			return p, false
		}
		return hold(0, l.Night, tick, true)
	}
	var total int
	for i, h := range a.Stops {
		next := a.Stops[(i+1)%len(a.Stops)]
		total += h.Hold + yardDistance(h, next)*a.Travel
	}
	start := dawn + a.Delay
	// Finish only whole laps: just before sunset the animal is physically back
	// at its home stop, with no despawn-teleport or route mutation at midnight.
	elapsed := tick - start
	if elapsed < 0 || elapsed >= (dusk-start)/total*total {
		return hold(0, home.Clip, tick, false)
	}
	phase := elapsed % total
	for i, h := range a.Stops {
		next := a.Stops[(i+1)%len(a.Stops)]
		p.X, p.Y = float64(h.Cell[1]*16+8), float64(h.Cell[0]*16+8)
		if phase <= h.Hold { // at departure tick zero the anchor has not moved yet
			return hold(i, h.Clip, phase, false)
		}
		phase -= h.Hold
		n := yardDistance(h, next) * a.Travel
		if phase < n {
			p.X += float64((next.Cell[1]-h.Cell[1])*16) * float64(phase) / float64(n)
			p.Y += float64((next.Cell[0]-h.Cell[0])*16) * float64(phase) / float64(n)
			dx := next.Cell[1] - h.Cell[1]
			p.Flip = dx != 0 && ((dx > 0) != (l.NativeSide == "east"))
			p.Moving = true
			clip := l.Stride
			if next.Cell[0] > h.Cell[0] {
				clip = l.South
			} else if next.Cell[0] < h.Cell[0] {
				clip = l.North
			}
			return atClip(clip, phase)
		}
		phase -= n
	}
	return p, false
}
func yardDistance(a, b c.YardStop) int {
	return max(a.Cell[1]-b.Cell[1], b.Cell[1]-a.Cell[1]) + max(a.Cell[0]-b.Cell[0], b.Cell[0]-a.Cell[0])
}
