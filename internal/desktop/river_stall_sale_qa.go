package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

func qaOpenRiverStall(g *riverGame) error {
	s := g.s
	s.Advance(4 * 60)
	s.Acquire(r.Stall, false)
	if s.Stock[r.Stall] != 1 || s.Coins != 50 || s.Wood != 12 {
		return fmt.Errorf("river stall QA: purchase failed")
	}
	for row := 53; row <= 72; row++ {
		for col := 76; col <= 108; col++ {
			o := r.Object{Kind: r.Stall, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Add(1, 0).Center()) || s.Place(o, -1, false) != "" {
				continue
			}
			g.build, g.kind, g.aim = true, r.Stall, o.Foot
			g.construction(riverInput{use: true}, 0, 0)
			i := s.Index(o.Foot)
			if i < 0 || g.problem != "" {
				return fmt.Errorf("river stall QA: placement failed: %s", g.problem)
			}
			g.build = false
			if err := qaApproachRiverDoor(g, i); err != nil {
				return err
			}
			if !g.farmPanel.open || g.farmPanel.object != i || g.farmPanel.mode != farmShipping {
				return fmt.Errorf("river stall QA: E at stall did not open sales")
			}
			return nil
		}
	}
	return fmt.Errorf("river stall QA: no walkable place for a stall")
}
