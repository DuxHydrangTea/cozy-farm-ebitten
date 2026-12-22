package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverBagExitQA(path string) error {
	_, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.path, g.saveRevision = path, rev
	g.inputHints.pad = true
	g.s.Advance(r.Day - 1)
	g.frame = 3599
	g.openRiverBag()
	for _, d := range [][2]int{{1, 0}, {1, 0}, {0, 1}} {
		g.invNavigate(d[0], d[1])
	}
	if g.inv.focus != invExit {
		return fmt.Errorf("river-debug: controller cannot reach Quit from Bag (focus %d)", g.inv.focus)
	}
	g.invAction(g.inv.focus)
	if !g.saveExit.open || !g.saveExit.saveBeforeExit || g.saveExit.discard || !g.inv.open || g.frame != 3599 || g.s.Minutes != r.Day+359 {
		return fmt.Errorf("river-debug: Quit should open a safe-default confirmation before saving")
	}
	return nil
}
