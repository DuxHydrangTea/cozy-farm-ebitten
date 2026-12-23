package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

// In-memory only. Traversal uses the production movement and camera; do not
// open a player profile or write a synthetic plot into a saved farm.
func (g *riverGame) prepareFootWalk(quiet bool) error {
	s := g.s
	var first r.Cell
	found := false
	for row := 40; row < 70 && !found; row++ {
		for col := 44; col < 88 && !found; col++ {
			q := r.At(row, col)
			ok := true
			grass := 0
			for i := -2; i < 17; i++ {
				p := q.Add(0, i)
				j := s.Index(p)
				_, field := s.Fields[p.ID()]
				if r.Land(p) != r.Grass || field || j >= 0 && !s.Objects[j].Kind.Natural() {
					ok = false
					break
				}
				if i >= 0 && i < 5 && int(r.Hash(p.ID()))%4 == 0 {
					grass++
				}
			}
			if ok && grass >= 2 {
				first = q
				found = true
			}
		}
	}
	if !found {
		return fmt.Errorf("brush QA: no open grass route")
	}
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		dr, dc := o.Foot.Row-first.Row, o.Foot.Col-first.Col
		if o.Kind.Natural() && dr >= -4 && dr <= 6 && dc >= -4 && dc <= 19 {
			s.Remove(i)
		}
	}
	for _, i := range []int{5, 6, 7} {
		s.Stock[r.Bloom]++
		if e := s.Place(r.Object{Kind: r.Bloom, Foot: first.Add(0, i)}, -1, true); e != "" {
			return fmt.Errorf("brush QA: flower: %s", e)
		}
	}
	for i := 8; i <= 13; i++ {
		gr := 1.
		if i < 10 {
			gr = .18
		}
		s.Fields[first.Add(0, i).ID()] = r.Plot{Moist: 80, Planted: true, Crop: r.CropWheat, Growth: gr}
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 600
	s.Player = first.Add(0, -1).Center()
	s.Player.Y += 4
	g.footBrush.quiet = quiet
	g.follow.reset(s.Player)
	g.dir = r.At(0, 1)
	g.aim = first
	return nil
}
func (g *riverGame) footWalkTick(i int) error {
	var in riverInput
	switch {
	case i >= 20 && i < 266:
		in.dx = .55
	case i >= 312 && i < 558:
		in.dx = -.55
	}
	g.footBrush.advance(g.s)
	g.advanceRiverInputFrame(&in)
	err := g.stepRiver(in, -1, -1, false)
	// Park the inspector off the field so a crop tooltip does not cover the feet in the documentary close-up.
	g.aim = r.At(-10, -10)
	g.inspectMouse = false
	return err
}
