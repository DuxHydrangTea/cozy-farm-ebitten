package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) prepareTimedWorkshopQA(scene string) (bool, error) {
	switch scene {
	case "timed-workshop-idle", "timed-workshop-preview", "timed-workshop-running", "timed-workshop-ready", "timed-workshop-full", "timed-workshop-collected":
	default:
		return false, nil
	}
	s := g.s
	s.Stock[r.Mill] = 1
	i := -1
	for row := 53; row <= 76 && i < 0; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
			if s.Fits(o.Door().Center()) && s.Place(o, -1, false) == "" && s.Place(o, -1, true) == "" {
				i = s.Index(o.Foot)
				break
			}
		}
	}
	if i < 0 {
		return true, fmt.Errorf("timed workshop QA: no valid station")
	}
	s.Player = s.Objects[i].Door().Center()
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 10
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 10
	g.openFarmPanel(farmWorkshop, i)
	g.farmActivate(fTimedToggle)
	if scene == "timed-workshop-idle" {
		return true, nil
	}
	g.farmActivate(fWorkshopBatch + 1)
	g.farmActivate(fTimedStart)
	if g.farmPanel.timedStart == nil || s.BagQty(r.ProduceItem(r.CropPurpleBerry)) != 10 {
		return true, fmt.Errorf("timed workshop preview changed input")
	}
	if scene == "timed-workshop-preview" {
		return true, nil
	}
	g.farmActivate(fTimedStart)
	if len(s.ProcessingJobs(i)) != 1 || s.BagQty(r.ProduceItem(r.CropPurpleBerry)) != 0 {
		return true, fmt.Errorf("timed workshop start failed")
	}
	if scene == "timed-workshop-running" {
		return true, nil
	}
	s.Advance(300)
	if scene == "timed-workshop-ready" {
		return true, nil
	}
	if scene == "timed-workshop-full" {
		s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
		g.farmActivate(fTimedCollect)
		if len(s.ProcessingJobs(i)) != 1 || s.BagQty(r.BerryJamItem) != 0 {
			return true, fmt.Errorf("timed workshop lost goods in full bag")
		}
		return true, nil
	}
	g.farmActivate(fTimedCollect)
	g.farmActivate(fTimedCollect)
	if len(s.ProcessingJobs(i)) != 0 || s.BagQty(r.BerryJamItem) != 5 {
		return true, fmt.Errorf("timed workshop collect failed")
	}
	return true, nil
}
