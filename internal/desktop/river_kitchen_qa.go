package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"strings"
)

func (g *riverGame) prepareKitchenQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "kitchen-") {
		return false, nil
	}
	switch scene {
	case "kitchen-locked", "kitchen-book", "kitchen-preview", "kitchen-working", "kitchen-ready", "kitchen-full", "kitchen-collected", "kitchen-map", "kitchen-order", "kitchen-confirm-order":
	default:
		return true, fmt.Errorf("unknown kitchen scene %s", scene)
	}
	s := g.s
	s.Minutes = 360
	s.Economy.Bag[r.EggItem] = 30
	s.Economy.Bag[r.FlourItem] = 20
	s.Economy.Bag[r.CommonFishItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropCarrot)] = 30
	s.Economy.Bag[r.ProduceItem(r.CropTomato)] = 30
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 20
	s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		return true, fmt.Errorf("town entry")
	}
	if scene != "kitchen-locked" {
		var target r.Cell
		found := false
		life := s.TownLife(g.frame%r.TownLifeTicksPerMinute, false)
		for i := 0; i < life.Count; i++ {
			if life.Actors[i].ID == r.KitchenChef {
				target = r.Locate(life.Actors[i].Pos)
				found = true
				break
			}
		}
		if !found {
			return true, fmt.Errorf("Chef not visible")
		}
		// Actual walk beside Chị Hoa, then E invokes the public greeting action.
		for _, off := range [][2]int{{1, 0}, {0, 1}, {0, -1}, {-1, 0}, {0, 0}} {
			cell := target.Add(off[0], off[1])
			if err := g.townQAWalk(cell); err != nil {
				continue
			}
			if s.NearbyResidentGreeting(g.frame%r.TownLifeTicksPerMinute) == r.KitchenChef {
				g.stepTown(riverInput{act: true}, false)
				break
			}
		}
		if !s.ResidentMet(r.KitchenChef) {
			return true, fmt.Errorf("Chef meeting not recorded")
		}
	}
	if err := g.townQAWalk(r.At(13, 24)); err != nil {
		return true, err
	}
	if !s.AtKitchen() {
		return true, fmt.Errorf("kitchen approach %s", s.NearbyVenue())
	}
	g.stepTown(riverInput{act: true}, false)
	if g.kitchenPanel.owner != s {
		return true, fmt.Errorf("kitchen didn't open")
	}
	if scene == "kitchen-map" {
		g.closeKitchen()
		g.mapOpen = true
		return true, nil
	}
	if scene == "kitchen-locked" || scene == "kitchen-book" {
		return true, nil
	}
	g.kitchenActivate(kitchenBatch5)
	g.kitchenActivate(kitchenStart)
	if g.kitchenPanel.ticket == nil {
		return true, fmt.Errorf("kitchen quote: %s", g.kitchenPanel.message)
	}
	if scene == "kitchen-preview" {
		return true, nil
	}
	g.kitchenActivate(kitchenConfirm)
	jobs := s.KitchenJobs()
	if len(jobs) != 1 || s.BagQty(r.EggItem) != 20 {
		return true, fmt.Errorf("kitchen start failed")
	}
	if scene == "kitchen-working" {
		s.Advance(25)
		return true, nil
	}
	s.Advance(jobs[0].ReadyMinute - s.Minutes)
	if scene == "kitchen-ready" {
		return true, nil
	}
	if scene == "kitchen-full" {
		s.Economy.Bag = map[r.FarmItem]int{r.SeedItem(r.CropWheat): r.BagSlots * r.StackLimit}
		return true, nil
	}
	g.kitchenActivate(kitchenCollect)
	if g.kitchenPanel.ticket == nil {
		return true, fmt.Errorf("collect preview failed")
	}
	g.kitchenActivate(kitchenConfirm)
	if len(s.KitchenJobs()) != 0 || s.BagQty(r.OmeletteItem) != 5 || s.Economy.TransactionSeq != 2 {
		return true, fmt.Errorf("collect failed")
	}
	if scene == "kitchen-collected" {
		return true, nil
	}
	g.kitchenActivate(kitchenOrders)
	if !g.residentOrders.open {
		return true, fmt.Errorf("order board not open")
	}
	for _, o := range s.ResidentOffers() {
		if o.TemplateID == "hoa-omelette" {
			// The real board selects via stable sorted cards; order may share two slots.
			for i, v := range s.ResidentOffers() {
				if v.ID == o.ID {
					g.residentBoardActivate(roCard + i)
					break
				}
			}
			if scene == "kitchen-order" {
				return true, nil
			}
			g.residentBoardActivate(roDeliver)
			if g.residentOrders.review == nil {
				return true, fmt.Errorf("restaurant order quote failed")
			}
			return true, nil
		}
	}
	return true, fmt.Errorf("restaurant order missing")
}
