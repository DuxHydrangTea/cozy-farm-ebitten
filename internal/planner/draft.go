package planner

import "cozyfarm.local/golang/internal/farm"

type Plan struct {
	Tomorrow       bool
	Focus          int
	Plots, Amended [CropCount]int
}

type Draft struct {
	Plan
	undo    Plan
	canUndo bool
}

type DraftRow struct {
	Crop, Plots, Fertilized, Bag, Fetch, Missing, SeedCost, BuyLater, BagOver, Harvest int
	Status                                                                             Status
	Early, Late                                                                        Date
}

type DraftView struct {
	Valid, Tomorrow, RecoveryHint                       bool
	Day, Free, Requested, Legal, Invalid, Over, Harvest int
	Fertilizer, FertilizerRoom, FertilizerOver          int
	Cost, CanBuyNow, CoinGap, SeedDeferred, BagOver     int
	Rows                                                [CropCount]DraftRow
}

func (d *Draft) Starter(s *farm.State) {
	if d == nil || !valid(s) {
		return
	}
	*d = Draft{Plan: Plan{Focus: farm.CropWheat, Tomorrow: d.Tomorrow}}
	d.Plots[farm.CropWheat] = max(0, min(s.Inv[farm.WheatSeed], freePlots(s)))
}

func (d *Draft) Replace(p Plan) bool {
	if d == nil || d.Plan == p {
		return false
	}
	d.Plan, d.undo, d.canUndo = p, d.Plan, true
	return true
}

func (d *Draft) CanUndo() bool { return d != nil && d.canUndo }

func (d *Draft) Undo() bool {
	if !d.CanUndo() {
		return false
	}
	*d = Draft{Plan: d.undo}
	return true
}

func (d *Draft) Adjust(crop, delta int, fertilizer bool) bool {
	if d == nil || crop < 1 || crop >= CropCount {
		return false
	}
	before := d.Plan
	d.Focus = crop
	n := min(MaxPlots, max(0, d.Plots[crop]))
	delta = min(1, max(-1, delta))
	if fertilizer {
		d.Amended[crop] = min(n, max(0, min(n, max(0, d.Amended[crop]))+delta))
	} else {
		d.Plots[crop] = min(MaxPlots, max(0, n+delta))
		d.Amended[crop] = min(d.Plots[crop], max(0, d.Amended[crop]))
	}
	if before != d.Plan {
		d.undo, d.canUndo = Plan{}, false
		return true
	}
	return false
}

func (d Draft) Forecast(s *farm.State) DraftView {
	if !valid(s) {
		return DraftView{}
	}
	v := DraftView{Valid: true, Day: s.Day, Free: freePlots(s), FertilizerRoom: max(0, s.Inv[farm.Fertilizer])}
	start := float32(s.Clock)
	if d.Tomorrow && s.Day < farm.LastDay {
		v.Tomorrow, v.Day, start = true, s.Day+1, 0
	}
	hypothetical := *s
	hypothetical.Day = v.Day
	v.RecoveryHint = v.Free > 0 && hypothetical.EmergencySeed()
	for c := 1; c < CropCount; c++ {
		r := farm.Rule(c)
		row := DraftRow{Crop: c, Status: PlantNow, Plots: min(MaxPlots, max(0, d.Plots[c])), Bag: max(0, s.Inv[r.Seed]), Early: unavailable, Late: unavailable}
		row.Fertilized = min(row.Plots, max(0, d.Amended[c]))
		v.Requested += row.Plots
		switch {
		case s.Level < r.Level:
			row.Status = Locked
		case !farm.CanPlant(c, v.Day, s.Level):
			row.Status = OutOfSeason
		}
		if row.Status != PlantNow {
			v.Invalid += row.Plots
		} else {
			v.Legal += row.Plots
			v.Fertilizer += row.Fertilized
			if row.Plots > 0 {
				row.Fetch = min(max(0, row.Plots-row.Bag), max(0, s.Stash[r.Seed]))
				row.Missing = max(0, row.Plots-row.Bag-row.Fetch)
				row.SeedCost = row.Missing * r.Price
				if row.Missing > 0 && !farm.CanPlant(c, s.Day, s.Level) {
					row.BuyLater = row.Missing
				}
				v.Cost += row.SeedCost
				v.SeedDeferred += row.BuyLater
				if row.BuyLater == 0 {
					v.CanBuyNow += row.SeedCost
				}
				row.Early = Maturity(v.Day, start, work(c, s.Level, row.Fertilized > 0))
				row.Late = Maturity(v.Day, start, work(c, s.Level, row.Fertilized == row.Plots))
				if row.Early.Day > 0 {
					row.Harvest = row.Fertilized
					if row.Late.Day > 0 {
						row.Harvest = row.Plots
					}
				}
				v.Harvest += row.Harvest
				row.BagOver = max(0, row.Harvest-max(0, farm.InventoryLimit-s.Inv[r.Produce]))
				v.BagOver += row.BagOver
			}
		}
		v.Rows[c] = row
	}
	v.Over = max(0, v.Legal-v.Free)
	v.CoinGap = max(0, v.Cost-s.Coins)
	v.FertilizerOver = max(0, v.Fertilizer-v.FertilizerRoom)
	return v
}
