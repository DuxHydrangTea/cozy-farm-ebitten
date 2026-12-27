package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) prepareRiverPenFeed(scene string) error {
	s := g.s
	s.Economy.Bag[r.RationItem] = 3
	coop, barn := -1, -1
	for i, o := range s.Objects {
		switch o.Kind {
		case r.Coop:
			coop = i
		case r.Barn:
			barn = i
		}
	}
	if coop < 0 || barn < 0 {
		return fmt.Errorf("river-debug: starter pens unavailable")
	}
	coins := s.Coins
	s.Player = s.Objects[coop].Door().Center()
	g.openFarmPanel(farmPen, coop)
	if p := s.PlanPenFeed(coop); p.ForDawn != 2 || p.ToMax != 3 || g.farmPanel.focus != fAct+3 {
		return fmt.Errorf("river-debug: safe coop refill must quote 2 of 3 rations: %+v", p)
	}
	if scene == "pen-feed-preview" {
		return nil
	}
	g.farmActivate(g.farmPanel.focus)
	if s.BagQty(r.RationItem) != 1 || s.Objects[coop].Feed != 2 {
		return fmt.Errorf("river-debug: safe coop refill reserved the cow's ration")
	}
	s.Player = s.Objects[barn].Door().Center()
	g.openFarmPanel(farmPen, barn)
	if g.farmPanel.focus != fAct+3 {
		return fmt.Errorf("river-debug: barn did not prefer closest required refill")
	}
	g.farmActivate(g.farmPanel.focus)
	if s.BagQty(r.RationItem) != 0 || s.Objects[barn].Feed != 1 {
		return fmt.Errorf("river-debug: cow did not receive last ration")
	}
	s.Advance(r.Day)
	s.Player = s.Objects[coop].Door().Center()
	g.openFarmPanel(farmPen, coop)
	g.farmActivate(fAct + 1)
	s.Player = s.Objects[barn].Door().Center()
	g.openFarmPanel(farmPen, barn)
	g.farmActivate(fAct + 1)
	if s.BagQty(r.EggItem) != 2 || s.BagQty(r.MilkItem) != 1 || s.Coins != coins || s.ShipmentValue() != 0 {
		return fmt.Errorf("river-debug: expected exactly 2 eggs and 1 milk in bag")
	}
	g.openFarmPanel(farmShipping, -1)
	g.farmPanel.message = "Chia cám cho hai chuồng: đã thu 2 trứng và 1 sữa lúc 06:00."
	return nil
}
