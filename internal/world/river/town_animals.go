package river

import c "cozyfarm.local/golang/content/river"

// Yard residents are deterministic observations of the same clock as NPCs.
// Not simulated farm animals: this query neither allocates pen IDs nor writes
// to the farm, its save, collisions, counters, clock, food or stock.
type YardPose struct {
	Look         int
	ID, Clip     string
	X, Y         float64 // native ground anchor, not sprite top-left
	Column       int
	Flip, Moving bool // shipped source art faces left
}
type YardFrame struct {
	Poses [c.MaxYardAnimals]YardPose
	Count int
}

func (s *State) TownAnimals(sub int) YardFrame {
	var out YardFrame
	reg := c.Active()
	if !s.InTown() || s.TownVisit.Zone != reg.Town.ID || reg.TownAnimals == nil {
		return out
	}
	minute := s.Minutes % Day
	tick := minute*TownLifeTicksPerMinute + min(max(sub, 0), TownLifeTicksPerMinute-1)
	for i := range reg.TownAnimals.Animals {
		a := &reg.TownAnimals.Animals[i]
		l := &reg.TownAnimals.Looks[a.LookIndex()]
		p, ok := yardPose(a, l, tick)
		if ok {
			out.Poses[out.Count] = p
			out.Count++
		}
	}
	return out
}
func yardPose(a *c.YardAnimal, l *c.YardLook, tick int) (YardPose, bool) {
	const dawn = 6 * 60 * TownLifeTicksPerMinute
	const dusk = 19 * 60 * TownLifeTicksPerMinute
	home := a.Stops[0]
	p := YardPose{ID: a.ID, Look: a.LookIndex(), X: float64(home.Cell[1]*16 + 8), Y: float64(home.Cell[0]*16 + 8), Flip: home.Cell[1] > a.Stops[len(a.Stops)-1].Cell[1]}
	atClip := func(id string, t int) (YardPose, bool) {
		clip := l.Clips[id]
		p.Clip = id
		p.Column = (max(0, t) / clip.Ticks) % clip.Count
		return p, true
	}
	if tick < dawn || tick >= dusk {
		if l.Night == "" {
			return p, false
		}
		return atClip(l.Night, tick)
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
		return atClip(home.Clip, tick)
	}
	phase := elapsed % total
	for i, h := range a.Stops {
		next := a.Stops[(i+1)%len(a.Stops)]
		prev := a.Stops[(i+len(a.Stops)-1)%len(a.Stops)]
		p.X, p.Y = float64(h.Cell[1]*16+8), float64(h.Cell[0]*16+8)
		p.Flip = h.Cell[1] > prev.Cell[1]
		if phase < h.Hold {
			return atClip(h.Clip, phase)
		}
		phase -= h.Hold
		n := yardDistance(h, next) * a.Travel
		if phase < n {
			p.X += float64((next.Cell[1]-h.Cell[1])*16) * float64(phase) / float64(n)
			p.Y += float64((next.Cell[0]-h.Cell[0])*16) * float64(phase) / float64(n)
			p.Flip = next.Cell[1] > h.Cell[1]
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
