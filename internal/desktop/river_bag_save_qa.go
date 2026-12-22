package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// Only the screenshot runner supplies a brand new disposable profile here.
func (g *riverGame) prepareRiverBagSaveQA(path string) error {
	_, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.path, g.saveRevision = path, rev
	g.inputHints.pad = true
	g.s.Advance(r.Day - 1)
	g.frame = 3599
	g.s.Economy.Bag[r.EggItem] = 1
	if !g.s.Ship(r.EggItem, 1) {
		return fmt.Errorf("debug Bag Save: could not stage pending egg")
	}
	g.openRiverBag()
	for _, d := range [][2]int{{0, -1}, {0, -1}, {1, 0}, {1, 0}} {
		g.invNavigate(d[0], d[1])
	}
	if g.inv.focus != invSave {
		return fmt.Errorf("debug Bag Save: directional focus could not reach Save: %d", g.inv.focus)
	}
	g.invAction(g.inv.focus)
	f, closing, err := g.beginRiverSaveFrame(false, false, g.writeRiverObserved)
	if err != nil || closing {
		return fmt.Errorf("debug Bag Save: setup %v", err)
	}
	if err := g.saveFromRiverBag(&f, g.writeRiverObserved); err != nil {
		return err
	}
	persisted, err := save.OpenRiver(path)
	if err != nil || persisted.Minutes != r.Day+359 || persisted.ShipQty(r.EggItem) != 1 ||
		persisted.Coins != g.s.Coins || g.frame != 3599 || !g.inv.open || g.inv.focus != invSave ||
		g.saveNotice.text != "Đã lưu nông trại" {
		return fmt.Errorf("debug Bag Save: expected pause and exact synthetic save: %v", err)
	}
	return nil
}
