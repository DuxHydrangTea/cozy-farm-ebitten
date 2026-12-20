package planner

import "cozyfarm.local/golang/internal/farm"

type Phase uint8

const (
	Empty Phase = iota
	Future
	Today
	Past
)

type Prep struct {
	Day                    int
	Plan                   Plan
	DonePlain, DoneAmended [CropCount]int
}

type PrepRow struct {
	Crop, Plots, Done, Left, Harvest, Bag, Fetch, Buy, BuyDay, Basket, Cost, Recovery int
	Status                                                                            Status
}

type PrepView struct {
	Phase                                                                                         Phase
	Day, Plots, Done, Invalid, Over, Unreachable, Recovery                                        int
	Blocked                                                                                       bool
	SeedFetch, BuyToday, BuyLater, TodayCost, LaterCost, Coins, TodayGap, BasketUnits, BasketCost int
	Fertilizer, FertBag, FertFetch, FertShort                                                     int
	Rows                                                                                          [CropCount]PrepRow
}

func (p Prep) Kept() bool { return playable(p.Day) }

func (p *Prep) Keep(s *farm.State, d Draft) bool {
	if p == nil || !valid(s) {
		return false
	}
	for c := 1; c < CropCount; c++ {
		if d.Plots[c] > 0 {
			*p = Prep{Day: d.Forecast(s).Day, Plan: d.Plan}
			return true
		}
	}
	return false
}

func (p Prep) MarkBounds(c int, amended bool) (done, total int) {
	if c < 1 || c >= CropCount {
		return
	}
	plots := min(MaxPlots, max(0, p.Plan.Plots[c]))
	fed := min(plots, max(0, p.Plan.Amended[c]))
	total = plots - fed
	done = p.DonePlain[c]
	if amended {
		total, done = fed, p.DoneAmended[c]
	}
	return min(total, max(0, done)), total
}

func (p *Prep) Mark(s *farm.State, c int, amended bool, delta int) bool {
	if p == nil || !valid(s) || !p.Kept() || p.Day != s.Day || c < 1 || c >= CropCount {
		return false
	}
	done, total := p.MarkBounds(c, amended)
	next := min(total, max(0, done+min(1, max(-1, delta))))
	if next == done {
		return false
	}
	if amended {
		p.DoneAmended[c] = next
	} else {
		p.DonePlain[c] = next
	}
	return true
}

func (p Prep) NewDraft(s *farm.State, d *Draft) bool {
	if d == nil || !valid(s) || !p.Kept() || s.Day <= p.Day {
		return false
	}
	next := Plan{Focus: p.Plan.Focus}
	if next.Focus < 1 || next.Focus >= CropCount {
		next.Focus = farm.CropWheat
	}
	any := false
	for c := 1; c < CropCount; c++ {
		next.Plots[c] = min(MaxPlots, max(0, p.Plan.Plots[c]))
		next.Amended[c] = min(next.Plots[c], max(0, p.Plan.Amended[c]))
		any = any || next.Plots[c] > 0
	}
	return any && d.Replace(next)
}

func (p Prep) View(s *farm.State) PrepView {
	if !valid(s) || !p.Kept() {
		return PrepView{}
	}
	v := PrepView{Phase: Today, Day: p.Day, Coins: s.Coins}
	if p.Day > s.Day {
		v.Phase = Future
	} else if p.Day < s.Day {
		v.Phase = Past
	}
	d := Draft{Plan: Plan{Focus: p.Plan.Focus}}
	for c := 1; c < CropCount; c++ {
		n := min(MaxPlots, max(0, p.Plan.Plots[c]))
		plain, _ := p.MarkBounds(c, false)
		fed, total := p.MarkBounds(c, true)
		v.Rows[c] = PrepRow{Crop: c, Plots: n, Done: plain + fed, Left: n - plain - fed}
		v.Plots += n
		v.Done += plain + fed
		d.Plots[c], d.Amended[c] = v.Rows[c].Left, total-fed
	}
	if v.Phase == Past {
		v.Blocked = true
		return v
	}
	sow := *s
	if v.Phase == Future {
		sow.Day, sow.Clock = p.Day, 0
	}
	actual := d.Forecast(&sow)
	v.Invalid, v.Over, v.Unreachable = actual.Invalid, actual.Over, max(0, actual.Legal-actual.Harvest)
	v.Blocked = v.Invalid > 0 || v.Over > 0 || v.Unreachable > 0
	v.Fertilizer, v.FertBag = actual.Fertilizer, max(0, s.Inv[farm.Fertilizer])
	gap := max(0, v.Fertilizer-v.FertBag)
	v.FertFetch = min(gap, max(0, s.Stash[farm.Fertilizer]))
	v.FertShort = gap - v.FertFetch
	for c := 1; c < CropCount; c++ {
		row := &v.Rows[c]
		if row.Left <= 0 {
			continue
		}
		planned := actual.Rows[c]
		row.Harvest, row.Bag, row.Status = planned.Harvest, planned.Bag, planned.Status
		if row.Status != PlantNow {
			continue
		}
		r := farm.Rule(c)
		row.Fetch = min(max(0, row.Harvest-row.Bag), max(0, s.Stash[r.Seed]))
		row.Buy = max(0, row.Harvest-row.Bag-row.Fetch)
		if c == farm.CropWheat && row.Buy > 0 && actual.RecoveryHint {
			row.Recovery, v.Recovery = 1, 1
			row.Buy--
		}
		v.SeedFetch += row.Fetch
		if row.Buy <= 0 {
			continue
		}
		row.BuyDay = plus(s.Day, seasonOffset(c, s.Day))
		if row.BuyDay < s.Day || row.BuyDay > p.Day {
			row.Buy, row.BuyDay = 0, 0
			continue
		}
		row.Cost = row.Buy * r.Price
		if row.BuyDay == s.Day {
			v.BuyToday += row.Buy
			v.TodayCost += row.Cost
		} else {
			v.BuyLater += row.Buy
			v.LaterCost += row.Cost
		}
	}
	v.TodayGap = max(0, v.TodayCost-s.Coins)
	if v.Blocked {
		return v
	}

	// The unreserved "could shop now" basket shares one simulated purse;
	// focus is considered first, then the canonical crop order. Neither
	// this preview nor the separate chest pickup checks out a basket.
	bag := s.Inv
	for c := 1; c < CropCount; c++ {
		bag[farm.Rule(c).Seed] += v.Rows[c].Fetch
	}
	coins := s.Coins
	basket := func(c int) {
		row := &v.Rows[c]
		if row.Buy <= 0 || row.BuyDay != s.Day || !farm.CanPlant(c, s.Day, s.Level) {
			return
		}
		r := farm.Rule(c)
		n := min(row.Buy, coins/r.Price, farm.InventoryLimit-bag[r.Seed])
		if n <= 0 {
			return
		}
		price := n * r.Price
		row.Basket = n
		coins -= price
		bag[r.Seed] += n
		v.BasketUnits += n
		v.BasketCost += price
	}
	if p.Plan.Focus >= 1 && p.Plan.Focus < CropCount {
		basket(p.Plan.Focus)
	}
	for c := 1; c < CropCount; c++ {
		if c != p.Plan.Focus {
			basket(c)
		}
	}
	return v
}
