package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverBuildMouseAcquireQA(fresh bool) error {
	s := g.s
	s.Player, g.dir = r.At(55, 91).Center(), r.At(0, 1)
	g.follow.reset(s.Player)
	s.Minutes, s.Phase, s.Remaining = 720, 0, 210
	g.build, g.kind = true, r.Fence
	s.Stock[r.Gate] = 0
	before := s.Coins
	click := func(in riverInput, press, down, release bool) error {
		const x, y = 210, 672
		g.routeMouse(&in, x, y, press, down, release)
		return g.stepRiver(in, x, y, false)
	}
	if err := click(riverInput{}, true, true, false); err != nil {
		return err
	}
	if err := click(riverInput{cycle: 1}, false, false, true); err != nil {
		return err
	}
	if g.kind != r.Gate || s.Coins != before || s.Stock[r.Gate] != 0 {
		return fmt.Errorf("river-debug: stale Fence mouse button did not cancel after catalog changed")
	}
	if fresh {
		if err := click(riverInput{}, true, true, false); err != nil {
			return err
		}
		if err := click(riverInput{}, false, false, true); err != nil {
			return err
		}
		if s.Coins != before-r.Catalog[r.Gate].Cost || s.Stock[r.Gate] != 1 {
			return fmt.Errorf("river-debug: deliberate second Gate mouse click did not buy exactly one")
		}
	}
	return nil
}
