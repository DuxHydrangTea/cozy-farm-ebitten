package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

// VisitorRoute follows a traversable lane between the house and the well.
// Rebuild only after a change to the layout, never in the drawing loop.
func (s *State) VisitorRoute() []Cell {
	start, end := s.Objects[0].Door(), s.Objects[2].Door()
	startAt, endAt := s.doorApproach(start), s.doorApproach(end)
	node := func(p Cell) world.Vec {
		if p == start {
			return startAt
		}
		if p == end {
			return endAt
		}
		return p.Center()
	}
	var prev [Size]int
	q := []Cell{end}
	prev[end.ID()] = end.ID() + 1
	for i := 0; i < len(q); i++ {
		p := q[i]
		if p == start {
			path := []Cell{start}
			for p != end {
				p = From(prev[p.ID()] - 1)
				path = append(path, p)
			}
			return path
		}
		for _, d := range []Cell{{1, 0}, {0, -1}, {0, 1}, {-1, 0}} {
			n := p.Add(d.Row, d.Col)
			if n.Valid() && prev[n.ID()] == 0 && s.routeEdge(node(p), node(n)) {
				prev[n.ID()] = p.ID() + 1
				q = append(q, n)
			}
		}
	}
	return []Cell{start}
}

// The visitor walks to the well during the day and stays closer to home in rain.
func (s *State) Visitor(route []Cell, frac float64) (world.Vec, string, bool) {
	hour := s.Hour() + frac/60
	t := max(0, min(1, (hour-6)/12))
	away := math.Pow(math.Sin(t*math.Pi*3), 2) * (1 - min(1, s.Clouds()/.75))
	node := func(i int) world.Vec {
		if i == 0 || i == len(route)-1 {
			return s.doorApproach(route[i])
		}
		return route[i].Center()
	}
	pos := away * float64(len(route)-1)
	i := min(int(pos), len(route)-1)
	if i == len(route)-1 || away == 0 {
		return node(i), "south", false
	}
	a, b := node(i), node(i+1)
	dir := b.Sub(a)
	if math.Sin(t*math.Pi*6) < 0 {
		dir = dir.Scale(-1)
	}
	face := "south"
	if dir.X < 0 {
		face = "west"
	} else if dir.X > 0 {
		face = "east"
	} else if dir.Y < 0 {
		face = "north"
	}
	return a.Add(b.Sub(a).Scale(pos - float64(i))), face, true
}
