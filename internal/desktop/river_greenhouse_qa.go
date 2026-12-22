package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// Walk the real soil-tool, construction, and doorway routes. The fixture is
// disposable; shortened growth and player positioning aren't normal defaults.
func qaOpenRiverGreenhouse(g *riverGame) (int, error) {
	s := g.s
	s.Advance(4 * 60)
	s.DebugGrowth = 120
	q := r.At(59, 94)
	for _, t := range []r.Tool{r.Sow, r.Pour} {
		if err := qaTapRiverFarmTool(g, t, q); err != nil {
			return -1, err
		}
	}
	if err := qaGrow(s, q, 1); err != nil {
		return -1, err
	}
	if err := qaTapRiverFarmTool(g, r.Reap, q); err != nil {
		return -1, err
	}
	if s.BagQty(r.ProduceItem(r.CropWheat)) != 1 {
		return -1, fmt.Errorf("river greenhouse: fixture did not harvest one wheat")
	}
	s.Acquire(r.Glass, false)
	if s.Stock[r.Glass] != 1 || s.Coins != 20 {
		return -1, fmt.Errorf("river greenhouse: legal greenhouse purchase failed")
	}
	var spot r.Cell
	placed := false
	for row := 54; row <= 59 && !placed; row++ {
		for col := 77; col <= 87; col++ {
			o := r.Object{Kind: r.Glass, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Add(1, 0).Center()) || s.Place(o, -1, false) != "" {
				continue
			}
			spot, placed = o.Foot, true
			break
		}
	}
	if !placed {
		return -1, fmt.Errorf("river greenhouse: no defensible place beside the starter garden")
	}
	g.kind, g.aim, g.build = r.Glass, spot, true
	g.construction(riverInput{use: true}, 0, 0)
	i := s.Index(spot)
	if i < 0 || g.problem != "" {
		return -1, fmt.Errorf("river greenhouse: normal placement failed: %s", g.problem)
	}
	g.build = false
	wood := s.Wood
	if err := qaApproachRiverDoor(g, i); err != nil {
		return -1, err
	}
	if !g.farmPanel.open || !g.inGreenhouseSeedPanel() || g.farmPanel.object != i || s.Wood != wood || s.Objects[i].Work != 0 || s.Objects[i].Stored != 0 {
		return -1, fmt.Errorf("river greenhouse: intentional E did not open a read-only extractor")
	}
	return i, nil
}
