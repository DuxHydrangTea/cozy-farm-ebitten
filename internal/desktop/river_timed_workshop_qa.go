package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) prepareTimedWorkshopQA(scene string) (bool, error) {
	switch scene {
	case "timed-workshop-idle", "timed-workshop-preview", "timed-workshop-running", "timed-workshop-ready", "timed-workshop-full", "timed-workshop-collected", "timed-workshop-juice-ready", "timed-workshop-queue-preview", "timed-workshop-queue-running", "timed-workshop-queue-second", "timed-workshop-polish-progress", "timed-workshop-polish-pulse", "timed-workshop-polish-flight", "timed-workshop-polish-rapid", "timed-workshop-polish-rapid-early", "timed-workshop-polish-rapid-late", "timed-workshop-polish-rapid-last":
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
	if scene == "timed-workshop-juice-ready" {
		g.farmActivate(fTimedRecipe + 1)
		g.farmActivate(fTimedStart)
		g.farmActivate(fTimedStart)
		s.Advance(45)
		jobs := s.ProcessingJobs(i)
		if len(jobs) != 1 || jobs[0].Phase(s.Minutes) != r.ProcessingReady || jobs[0].Outputs[0].Item != r.FruitJuiceItem || s.BagQty(r.ProduceItem(r.CropApple)) != 8 {
			return true, fmt.Errorf("juice QA failed")
		}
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
	if scene == "timed-workshop-queue-preview" || scene == "timed-workshop-queue-running" || scene == "timed-workshop-queue-second" || scene == "timed-workshop-polish-rapid" || scene == "timed-workshop-polish-rapid-early" || scene == "timed-workshop-polish-rapid-late" || scene == "timed-workshop-polish-rapid-last" {
		g.farmActivate(fTimedRecipe + 1)
		g.farmActivate(fWorkshopBatch)
		g.farmActivate(fTimedStart)
		t := g.farmPanel.timedStart
		if t == nil || t.Job().StartMinute != s.Minutes+300 || t.Job().ReadyMinute != s.Minutes+345 || s.BagQty(r.ProduceItem(r.CropApple)) != 10 {
			return true, fmt.Errorf("queued juice preview wrong")
		}
		if scene == "timed-workshop-queue-preview" {
			return true, nil
		}
		g.farmActivate(fTimedStart)
		jobs := s.ProcessingJobs(i)
		if len(jobs) != 2 || jobs[0].Phase(s.Minutes) != r.ProcessingWorking || jobs[1].Phase(s.Minutes) != r.ProcessingWaiting || jobs[1].Outputs[0].Item != r.FruitJuiceItem {
			return true, fmt.Errorf("queue running QA failed")
		}
		if scene == "timed-workshop-polish-rapid" || scene == "timed-workshop-polish-rapid-early" || scene == "timed-workshop-polish-rapid-late" || scene == "timed-workshop-polish-rapid-last" {
			s.Advance(345)
			for range timedLoadTicks {
				g.advanceTimedWorkshopFeel()
			}
			g.farmActivate(fTimedCollect)
			g.farmActivate(fTimedCollect)
			for range 4 {
				g.advanceTimedWorkshopFeel()
			}
			// Removing the first job shifts the second to the same row 0.
			g.farmActivate(fTimedCollect)
			g.farmActivate(fTimedCollect)
			extra := 0
			switch scene {
			case "timed-workshop-polish-rapid":
				extra = 12
			case "timed-workshop-polish-rapid-late":
				extra = 21
			case "timed-workshop-polish-rapid-last":
				extra = 25
			}
			if extra > 0 {
				for range extra {
					g.advanceTimedWorkshopFeel()
				}
			}
			chips, n := g.timedWorkshopFlightChips()
			if n != 2 || chips[0].fx.item != r.BerryJamItem || chips[0].fx.quantity != 5 || chips[1].fx.item != r.FruitJuiceItem || chips[1].fx.quantity != 1 || chips[0].x+timedFlightChipWidth+timedFlightChipGap > chips[1].x+.001 || s.BagQty(r.BerryJamItem) != 5 || s.BagQty(r.FruitJuiceItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
				return true, fmt.Errorf("rapid collection QA: receipts overlap or goods changed")
			}
			return true, nil
		}
		if scene == "timed-workshop-queue-second" {
			s.Advance(300)
			jobs = s.ProcessingJobs(i)
			if jobs[0].Phase(s.Minutes) != r.ProcessingReady || jobs[1].Phase(s.Minutes) != r.ProcessingWorking {
				return true, fmt.Errorf("second job did not start after first finished")
			}
		}
		return true, nil
	}
	if scene == "timed-workshop-polish-progress" {
		s.Advance(150)
		for range timedLoadTicks {
			g.advanceTimedWorkshopFeel()
		}
		return true, nil
	}
	if scene == "timed-workshop-running" {
		return true, nil
	}
	s.Advance(300)
	if scene == "timed-workshop-polish-pulse" {
		for range 18 {
			g.advanceTimedWorkshopFeel()
		}
		return true, nil
	}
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
	if scene == "timed-workshop-polish-flight" {
		for range 12 {
			g.advanceTimedWorkshopFeel()
		}
	}
	return true, nil
}
