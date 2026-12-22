package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) prepareRiverFodderWorkshop(scene string) error {
	s := g.s
	s.Coins = 0
	s.Advance(r.Day - 1)
	clear(s.Economy.Bag)
	if scene == "workshop-fodder-full" {
		s.Economy.Bag[r.RationItem] = r.StackLimit - 1
		crops := r.Crops()
		for i := 0; i < r.BagSlots-1; i++ {
			if i < len(crops) {
				s.Economy.Bag[r.ProduceItem(crops[i])] = r.StackLimit
			} else {
				s.Economy.Bag[r.SeedItem(crops[i%len(crops)])] = r.StackLimit
			}
		}
	}
	g.openFarmPanel(farmWorkshop, -1)
	b := farmActionBox(3)
	hit := g.farmHit(b.x+b.w/2, b.y+b.h/2)
	if scene == "workshop-fodder-full" {
		if hit != 0 || s.CutFodderStatus() != r.FodderNeedsBagRoom {
			return fmt.Errorf("river-debug: near-full bag accepted free fodder")
		}
		return nil
	}
	if hit != fAct+3 || s.CutFodderStatus() != r.FodderReady {
		return fmt.Errorf("river-debug: starter free cut is not actionable")
	}
	if scene == "workshop-fodder-ready" {
		return nil
	}
	g.farmActivate(hit)
	if s.CutFodderStatus() != r.FodderAlreadyCut || s.BagQty(r.RationItem) != 3 || s.Coins != 0 || s.NextDawnDay() != 1 ||
		g.farmHit(b.x+b.w/2, b.y+b.h/2) != 0 {
		return fmt.Errorf("river-debug: free +3 should be disabled until Day 2 06:00")
	}
	return nil
}
