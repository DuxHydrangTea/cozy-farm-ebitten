package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverReclaim(scene string) error {
	s := g.s
	var target, toward, position r.Cell
	if scene == "reclaim-decor" || scene == "reclaim-path" {
		target, toward, position = r.At(55, 92), r.At(0, 1), r.At(55, 91)
		s.Player = position.Center()
		if scene == "reclaim-path" {
			s.Stock[r.Path] = 17
			s.Objects = append(s.Objects, r.Object{Kind: r.Path, Foot: target})
			if err := s.Validate(); err != nil {
				return fmt.Errorf("reclaim path fixture: %w", err)
			}
		} else if reason := s.Place(r.Object{Kind: r.Fence, Foot: target}, -1, true); reason != "" {
			return fmt.Errorf("reclaim decor fixture: %s", reason)
		}
	} else {
		best := math.Inf(1)
		for _, o := range s.Objects {
			if o.Kind != r.Weed {
				continue
			}
			for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, 1), r.At(0, -1)} {
				p := o.Foot.Add(-d.Row, -d.Col)
				if q := world.Dist2(p.Center(), r.StarterPosition().Center()); s.Walkable(p) && q < best {
					target, toward, position, best = o.Foot, d, p, q
				}
			}
		}
		if math.IsInf(best, 1) {
			return fmt.Errorf("reclaim fixture has no reachable weed")
		}
	}
	s.Player, g.dir = position.Center(), toward
	g.moving, g.build, g.kind = -1, true, r.Fence
	g.inputHints.pad = true
	g.follow.reset(s.Player)
	wood, coins, stock, ration, n := s.Wood, s.Coins, s.Stock, s.BagQty(r.RationItem), len(s.Objects)
	// Simulate actual Build D-pad Down, including same-frame A.
	if err := g.stepRiver(riverInput{padDpad: riverPadDown, use: true}, 0, 0, false); err != nil {
		return err
	}
	if g.aim != target || s.Wood != wood || s.Coins != coins || s.BagQty(r.RationItem) != ration {
		return fmt.Errorf("reclaim changed natural yield or currency")
	}
	if scene == "reclaim-decor" {
		stock[r.Fence]++
		if s.Index(target) >= 0 || len(s.Objects) != n-1 || s.Stock != stock {
			return fmt.Errorf("reclaim did not return exactly one fence or placed while reclaiming")
		}
	} else if scene == "reclaim-path" {
		i := s.Index(target)
		if i < 0 || s.Objects[i].Kind != r.Path || g.pathReclaim.aim != target || s.Stock != stock || len(s.Objects) != n {
			return fmt.Errorf("retired path should still stand until explicitly confirmed again")
		}
	} else if idx := s.Index(target); idx < 0 || s.Objects[idx].Kind != r.Weed || len(s.Objects) != n || s.Stock != stock {
		return fmt.Errorf("builder improperly reclaimed a natural weed")
	}
	return nil
}
