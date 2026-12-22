package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) prepareRiverBuyPreview(placed bool) error {
	s := g.s
	target := r.At(55, 92)
	s.Player, g.dir = r.At(55, 91).Center(), r.At(0, 1)
	g.follow.reset(s.Player)
	s.Minutes, s.Phase, s.Remaining = 720, 0, 210
	g.build, g.kind = true, r.Fence
	g.inputHints.pad = true
	s.Stock[r.Fence] = 0
	before := s.Coins
	if err := g.stepRiver(riverInput{padDpad: riverPadRight, use: true, down: true}, 0, 0, false); err != nil {
		return err
	}
	if s.Coins != before-r.Catalog[r.Fence].Cost || s.Stock[r.Fence] != 1 || s.Index(target) >= 0 || g.preview.Foot != target || g.problem != "" {
		return fmt.Errorf("build fixture skipped explicit placement preview")
	}
	if placed {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			return err
		}
		if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
			return err
		}
		i := s.Index(target)
		if i < 0 || s.Objects[i].Kind != r.Fence || s.Stock[r.Fence] != 0 || s.Coins != before-r.Catalog[r.Fence].Cost {
			return fmt.Errorf("build fixture placement did not consume precisely one stock item")
		}
	}
	return nil
}
