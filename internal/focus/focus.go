// Package focus implements the original reach-aware, session-only precision
// selector. Listing, cycling, and validating targets never change farm progress.
package focus

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"math"
)

const Limit = 48

type Entry struct {
	Target    farm.Target
	Point     world.Vec
	Distance2 float64
}
type List struct {
	Items [Limit]Entry
	Count int
}

func (l *List) add(player, point world.Vec, radius float64, kind string, index int, strict bool) {
	if radius <= 0 || l.Count >= len(l.Items) || kind == "" || kind == "none" {
		return
	}
	d := world.Dist2(player, point)
	if !(d >= 0 && d <= radius*radius) || (strict && d == radius*radius) {
		return
	}
	i := l.Count
	for i > 0 && l.Items[i-1].Distance2 > d {
		l.Items[i] = l.Items[i-1]
		i--
	}
	l.Items[i] = Entry{farm.Target{Kind: kind, Index: index}, point, d}
	l.Count++
}
func Candidates(g *farm.State) (l List) {
	if g == nil {
		return
	}
	at := g.Player
	add := func(p world.Vec, r float64, k string, i int) { l.add(at, p, r, k, i, false) }
	switch g.Area {
	case farm.Farm:
		add(world.GateFarm, 85, "gate", 0)
		add(world.BedPos, 75, "bed", 0)
		add(world.ProcessPos, 80, "processor", 0)
		// The current working Odin grid can target an unused cell id as well as an already bound slot.
		// Match field_near's deterministic (row,col) enumeration for equal distances.
		c, r := int(math.Floor(at.X/world.Tile)), int(math.Floor(at.Y/world.Tile))
		for y := r - 1; y <= r+1; y++ {
			for x := c - 1; x <= c+1; x++ {
				id := world.FieldTarget(x, y, &g.FieldCells, world.PlotCapacity(g.Level))
				if id >= 0 {
					add(g.PlotPos(id), world.PlotKeyReach, "plot", id)
				}
			}
		}
		for k := farm.Chicken; k <= farm.Bee; k++ {
			add(world.PenPos(k), 90, "pen", k)
		}
	case farm.Town:
		add(world.GateTown, 85, "gate", 0)
		for i, p := range world.Stalls {
			add(p, 87, "stall", i)
		}
		for i, p := range town.Positions(g.Day, g.Clock) {
			l.add(at, p, 76, "npc", i, true)
		}
		add(world.FestivalPos, 42, "festival", 0)
	}
	return
}

type Selector struct {
	Active      bool
	Area, Index int
	Last        farm.Target
}

func (s *Selector) Cancel() { *s = Selector{} }
func (s *Selector) Cycle(g *farm.State, delta int) bool {
	l := Candidates(g)
	if l.Count == 0 {
		s.Cancel()
		return false
	}
	if delta < 0 {
		delta = -1
	} else {
		delta = 1
	}
	i := 0
	if s.Active && s.Area == g.Area {
		i = max(0, min(l.Count-1, s.Index))
		for j, e := range l.Items[:l.Count] {
			if e.Target == s.Last {
				i = j
				break
			}
		}
		i = (i + delta + l.Count) % l.Count
	} else if delta < 0 {
		i = l.Count - 1
	}
	s.Active = true
	s.Area = g.Area
	s.Index = i
	s.Last = l.Items[i].Target
	return true
}
func (s Selector) Chosen(g *farm.State) (Entry, bool) {
	if !s.Active || g == nil || s.Area != g.Area {
		return Entry{}, false
	}
	l := Candidates(g)
	for _, v := range l.Items[:l.Count] {
		if v.Target == s.Last {
			return v, true
		}
	}
	return Entry{}, false
}

type Command uint8

const (
	Nothing Command = iota
	Previous
	Next
	Use
	Close
)

// Close wins. Opposing direction commands consume the frame; neither action
// nor accidental use is permitted alongside a navigation edge.
func Key(back, tab, reverse, previous, next, use bool) Command {
	if back {
		return Close
	}
	previous = previous || tab && reverse
	next = next || tab && !reverse
	if previous && next {
		return Nothing
	}
	if previous {
		return Previous
	}
	if next {
		return Next
	}
	if use {
		return Use
	}
	return Nothing
}
