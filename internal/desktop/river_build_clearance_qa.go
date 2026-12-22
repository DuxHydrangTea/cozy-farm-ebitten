package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// Draw the normal build UI under the real preview, denied commit, and a
// separate legal placement on a fresh in-memory farm.
func (g *riverGame) prepareRiverBuildCultivation(place bool) error {
	s := g.s
	s.Advance(4 * 60)
	blocked, safe, plot, dir := r.At(57, 85), r.At(57, 90), r.At(58, 86), r.At(-1, 0)
	if s.Use(r.Hoe, plot, dir, 0) != 1 || s.Use(r.Pour, plot, dir, 0) != 1 || s.Use(r.Sow, plot, dir, 0) != 1 {
		return fmt.Errorf("river-debug: could not prepare a real wet field adjacent to the footprint")
	}
	f := s.Fields[plot.ID()]
	f.Growth = .42
	s.Fields[plot.ID()] = f
	g.build, g.kind = true, r.Stall
	coins, stock, objects := s.Coins, s.Stock[r.Stall], len(s.Objects)
	aim := func(target r.Cell) {
		s.Player, g.dir = target.Add(1, 0).Center(), dir
		g.follow.reset(s.Player)
	}
	aim(blocked)
	if err := g.stepRiver(riverInput{buy: true}, 0, 0, false); err != nil {
		return err
	}
	if !strings.Contains(g.problem, "Chặn luống đã cuốc") || g.preview.Foot != blocked ||
		s.Index(blocked) >= 0 || s.Coins != coins-r.Catalog[r.Stall].Cost || s.Stock[r.Stall] != stock+1 {
		return fmt.Errorf("river-debug: bought stall preview should keep stock and show blocked soil: %s", g.problem)
	}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		return err
	}
	if !strings.Contains(g.problem, "Chặn luống đã cuốc") || s.Index(blocked) >= 0 ||
		s.Fields[plot.ID()] != f || !s.CanCultivate(plot) || s.Stock[r.Stall] != stock+1 || len(s.Objects) != objects ||
		s.Coins != coins-r.Catalog[r.Stall].Cost {
		return fmt.Errorf("river-debug: denied building altered the wet crop, inventory, coins or objects")
	}
	if !place {
		var marked []r.Cell
		s.PreparedPlotsAtRisk(g.preview, func(p r.Cell) bool {
			marked = append(marked, p)
			return true
		})
		if len(marked) != 1 || marked[0] != plot {
			return fmt.Errorf("river-debug: expected only the protected planted cell, got %v", marked)
		}
		return nil
	}
	aim(safe)
	if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
		return err
	}
	if g.problem != "" || g.preview.Foot != safe || s.Index(safe) >= 0 {
		return fmt.Errorf("river-debug: a second separate site failed the legal preview: %s", g.problem)
	}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		return err
	}
	i := s.Index(safe)
	if g.problem != "" || i < 0 || s.Objects[i].Kind != r.Stall || s.Stock[r.Stall] != stock ||
		len(s.Objects) != objects+1 || s.Fields[plot.ID()] != f || !s.CanCultivate(plot) || s.Routes() != "" ||
		s.Coins != coins-r.Catalog[r.Stall].Cost {
		return fmt.Errorf("river-debug: explicit safe placement did not preserve the field, route and spending")
	}
	return nil
}
