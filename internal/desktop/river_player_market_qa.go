package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func (g *riverGame) preparePlayerMarketQA(scene string) (bool, error) {
	switch scene {
	case "market-stall-stock", "market-stall-preview", "market-stall-open", "market-stall-revenue", "market-stall-full", "market-fair-open", "market-fair-reward", "market-fair-full", "market-fair-claimed", "market-fair-calendar", "market-stall-world", "market-fair-world", "market-map":
	default:
		return false, nil
	}
	s := g.s
	s.Minutes = 6*r.Day + 540
	if scene == "market-fair-calendar" {
		s.Minutes = 5*r.Day + 540
	}
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 30
	s.Economy.Bag[r.EggItem] = 10
	s.Economy.Bag[r.FlourItem] = 10
	s.Economy.Bag[r.CommonFishItem] = 6
	s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		return true, fmt.Errorf("market QA town travel failed")
	}
	fair := scene == "market-fair-open" || scene == "market-fair-reward" || scene == "market-fair-claimed" || scene == "market-fair-full" || scene == "market-fair-calendar" || scene == "market-fair-world"
	target := r.At(31, 12)
	mode := r.MarketStallMode
	if fair {
		target = r.At(12, 13)
		mode = r.MarketFairMode
	}
	if err := g.townQAWalk(target); err != nil {
		return true, err
	}
	if s.NearbyMarket() != mode {
		return true, fmt.Errorf("market QA reach %v", s.NearbyVenue())
	}
	g.stepTown(riverInput{act: true}, false)
	if g.marketPanel.mode != mode {
		return true, fmt.Errorf("market interaction did not open")
	}
	p := &g.marketPanel
	selectItem := func(item r.FarmItem) error {
		for i, x := range g.marketItems() {
			if x == item {
				p.page = i / marketPageSize
				g.marketActivate(mkItem + i%marketPageSize)
				return nil
			}
		}
		return fmt.Errorf("no item in UI")
	}
	confirm := func(id int) error {
		g.marketActivate(id)
		if p.ticket == nil {
			return fmt.Errorf("preview %d failed: %s", id, p.message)
		}
		g.marketActivate(mkConfirm)
		return nil
	}
	if scene == "market-map" {
		g.closePlayerMarket()
		g.mapOpen = true
		return true, nil
	}
	if !fair {
		if err := selectItem(r.ProduceItem(r.CropWheat)); err != nil {
			return true, err
		}
		for range 9 {
			g.marketActivate(mkPlus)
		}
		if scene == "market-stall-preview" {
			g.marketActivate(mkDeposit)
			if p.ticket == nil {
				return true, fmt.Errorf("preview failed")
			}
			return true, nil
		}
		if err := confirm(mkDeposit); err != nil {
			return true, err
		}
		if scene == "market-stall-full" {
			g.marketActivate(mkSlot + 1)
			if err := selectItem(r.ProduceItem(r.CropWheat)); err != nil {
				return true, err
			}
			for range 9 {
				g.marketActivate(mkPlus)
			}
			if err := confirm(mkDeposit); err != nil {
				return true, err
			}
		}
		if scene == "market-stall-stock" {
			return true, nil
		}
		g.marketActivate(mkHours)
		if err := confirm(mkToggle); err != nil {
			return true, err
		}
		if scene == "market-stall-open" {
			return true, nil
		}
		g.closePlayerMarket()
		s.Advance(8 * 60)
		g.consumeMarketClock()
		if scene == "market-stall-world" {
			return true, nil
		}
		if !g.openPlayerMarket(mode) {
			return true, fmt.Errorf("reopen stall")
		}
		if scene == "market-stall-full" {
			s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
			m := s.PlayerMarketView()
			for i, x := range m.Slots {
				if x.Quantity > 0 {
					g.marketActivate(mkSlot + i)
					break
				}
			}
			g.marketActivate(mkWithdraw)
			if g.marketPanel.ticket != nil || g.marketPanel.message == "" {
				return true, fmt.Errorf("full bag preview accepted")
			}
			return true, nil
		}
		g.marketActivate(mkRevenue)
		return true, nil
	}
	if scene == "market-fair-calendar" {
		return true, nil
	}
	if scene == "market-fair-world" {
		g.closePlayerMarket()
		return true, nil
	}
	if scene == "market-fair-open" {
		return true, nil
	}
	for _, item := range []r.FarmItem{r.ProduceItem(r.CropWheat), r.EggItem} {
		if err := selectItem(item); err != nil {
			return true, err
		}
		if err := confirm(mkEntry); err != nil {
			return true, err
		}
	}
	if err := confirm(mkOrder); err != nil {
		return true, err
	}
	if s.FairMarketView().Instance(7).Score() != 4 {
		return true, fmt.Errorf("did not earn 4 points")
	}
	if scene == "market-fair-full" {
		g.closePlayerMarket()
		s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
		s.Advance(480)
		if !g.openPlayerMarket(mode) {
			return true, fmt.Errorf("fair reopen")
		}
		return true, nil
	}
	g.marketActivate(mkClaim4)
	if p.ticket == nil || p.ticket.Quote().Economy.Transaction.BuildStockGrant == nil {
		return true, fmt.Errorf("bench quote missing")
	}
	if scene == "market-fair-claimed" {
		g.marketActivate(mkConfirm)
		if s.Stock[r.Bench] != 1 {
			return true, fmt.Errorf("bench claim failed")
		}
	}
	return true, nil
}
