package desktop

import (
	"fmt"
	"math/bits"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
)

const (
	railNorth uint8 = 1 << iota
	railEast
	railSouth
	railWest
)

// Fences.png is a 4×4 table of native 16×16 fence tiles. The one-arm
// entries are the same opening convention as River's existing east gate.
var riverRailTiles = [16]int{12, 8, 1, 13, 0, 4, 5, 9, 3, 15, 2, 14, 7, 11, 6, 10}

func riverRailMask(p r.Cell, connected func(r.Cell) bool) uint8 {
	var mask uint8
	dirs := [...]r.Cell{r.At(-1, 0), r.At(0, 1), r.At(1, 0), r.At(0, -1)}
	for i, d := range dirs {
		if connected(p.Add(d.Row, d.Col)) {
			mask |= 1 << i
		}
	}
	return mask
}

func riverGateTile(mask uint8) int {
	// The Big Gate atlases span three world cells even when open. Keep the
	// existing one-cell gap and use a matching small fence endpoint instead.
	if bits.OnesCount8(mask&(railNorth|railSouth)) > bits.OnesCount8(mask&(railEast|railWest)) {
		if mask&railNorth != 0 {
			return riverRailTiles[railNorth]
		}
		return riverRailTiles[railSouth]
	}
	if mask&railWest != 0 && mask&railEast == 0 {
		return riverRailTiles[railWest]
	}
	return riverRailTiles[railEast]
}

func gateDemoSpot(s *r.State, origin, along, cross r.Cell) (r.Cell, bool) {
	for radius := 0; radius <= 5; radius++ {
		for dr := -radius; dr <= radius; dr++ {
			for dc := -radius; dc <= radius; dc++ {
				if absRiver(dr)+absRiver(dc) != radius {
					continue
				}
				p := origin.Add(dr, dc)
				if !s.Fits(p.Add(cross.Row, cross.Col).Center()) || !s.Fits(p.Add(-cross.Row, -cross.Col).Center()) {
					continue
				}
				clear := true
				for i := -2; i <= 2; i++ {
					q := p.Add(i*along.Row, i*along.Col)
					_, plotted := s.Fields[q.ID()]
					if !q.Valid() || s.Index(q) >= 0 || r.Land(q) >= r.Water || plotted {
						clear = false
						break
					}
					for _, o := range s.Objects {
						if (o.Kind == r.Oak || o.Kind == r.Birch || o.Kind == r.Spruce || o.Kind.Interactive()) &&
							o.Foot.Row >= q.Row && o.Foot.Row <= q.Row+4 && absRiver(o.Foot.Col-q.Col) <= 2 {
							clear = false
							break
						}
					}
					if !clear {
						break
					}
				}
				if clear {
					return p, true
				}
			}
		}
	}
	return r.Cell{}, false
}
func (g *riverGame) prepareRiverGateArt() error {
	s := g.s
	left, right := r.At(70, 85), r.At(70, 101)
	oldRoute := s.VisitorRoute()
	for _, line := range []struct {
		center, along, cross r.Cell
	}{
		{left, r.At(0, 1), r.At(1, 0)},
		{right, r.At(1, 0), r.At(0, 1)},
	} {
		center, ok := gateDemoSpot(s, line.center, line.along, line.cross)
		if !ok {
			return fmt.Errorf("no nearby vacant lane for %v", line.center)
		}
		for i := -2; i <= 2; i++ {
			k := r.Fence
			if i == 0 {
				k = r.Gate
			}
			p := center.Add(i*line.along.Row, i*line.along.Col)
			s.Stock[k]++
			if why := s.Place(r.Object{Kind: k, Foot: p}, -1, true); why != "" {
				return fmt.Errorf("gate art fixture %v: %s", p, why)
			}
			if s.Fits(p.Center()) != (k == r.Gate) {
				return fmt.Errorf("gate art fixture changed fence/gate collision at %v", p)
			}
		}
		s.Player = center.Add(-line.cross.Row, -line.cross.Col).Center()
		for range 2 * r.Tile {
			s.Move(float64(line.cross.Col), float64(line.cross.Row))
		}
		if s.Player != center.Add(line.cross.Row, line.cross.Col).Center() {
			return fmt.Errorf("could not walk through gate at %v", line.center)
		}
	}
	s.Player = r.At(70, 93).Center()
	if !s.Fits(s.Player) {
		s.Player = r.StarterPosition().Center()
	}
	if reason := s.Routes(); reason != "" || !slices.Equal(s.VisitorRoute(), oldRoute) {
		return fmt.Errorf("gate art fixture changed access: %s", reason)
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	g.follow.reset(s.Player)
	g.say("Cổng ngang bên trái · Cổng dọc bên phải · Hai lối đều đi qua được")
	return nil
}
