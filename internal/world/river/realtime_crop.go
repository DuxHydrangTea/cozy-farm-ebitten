package river

// realtimeCropDurations returns ideal wet minutes for the canopy and fruit
// portions of the existing .0..1 meter. Legacy canopy .8*base and fruit
// .2*base*2.5 make the weighted first-cycle ratio 8:5.
func (s *State) realtimeCropDurations(p Plot) (canopy, fruit float64) {
	total := float64(s.RealtimeRules.CropMinutes[p.Crop])
	if !p.Crop.Orchard() {
		return total, 0
	}
	fruit = total * 5. / 13.
	if p.OrchardPicked {
		fruit = float64(s.RealtimeRules.OrchardRegrowMinutes[p.Crop])
	}
	return total * 8. / 13., fruit
}

// GrowCropMinute spends one moisture-weighted logical minute; preserve exact
// legacy behavior when no new rules are present. Consume leftover effective
// time after crossing .8 instead of losing or duplicating fruit progress.
func (s *State) GrowCropMinute(p *Plot) {
	if s.RealtimeRules == nil {
		p.growMinute()
		return
	}
	if !p.Crop.Valid() || p.Growth >= 1 {
		return
	}
	canopy, fruit := s.realtimeCropDurations(*p)
	if canopy <= 0 || p.Crop.Orchard() && fruit <= 0 {
		return
	}
	budget := GrowthRate(p.Moist)
	if !p.Crop.Orchard() {
		p.Growth += budget / canopy
	} else {
		if p.Growth < orchardFruitingStart {
			needed := (orchardFruitingStart - p.Growth) / orchardFruitingStart * canopy
			if budget+1e-12 < needed {
				p.Growth += budget * orchardFruitingStart / canopy
				return
			}
			p.Growth = orchardFruitingStart
			budget = max(0, budget-needed)
		}
		p.Growth += budget * (1 - orchardFruitingStart) / fruit
	}
	if p.Growth >= 1-1e-12 {
		p.Growth = 1
	}
}

// CropTiming uses the same phase-local and ideal-moisture units as the old
// projection, but exposes the configured new duration via WetDaysLeft.
func (s *State) CropTiming(p Plot) CropTiming {
	out := p.Timing()
	if s.RealtimeRules == nil || !p.Crop.Valid() {
		return out
	}
	canopy, fruit := s.realtimeCropDurations(p)
	g := min(1., max(0., p.Growth))
	remaining := (1 - g) * canopy
	if p.Crop.Orchard() {
		remaining = max(0., orchardFruitingStart-g)/orchardFruitingStart*canopy +
			(1-max(g, orchardFruitingStart))/(1-orchardFruitingStart)*fruit
	}
	if p.FirstRealtimeGrowthMinute > s.Minutes+1 && p.Growth < 1 {
		remaining += float64(p.FirstRealtimeGrowthMinute - s.Minutes - 1)
	}
	out.WetDaysLeft = remaining / Day
	return out
}

// CropHarvestSchedule reports first and recurring ideal timings independently.
func (s *State) CropHarvestSchedule(c Crop) HarvestSchedule {
	if s.RealtimeRules == nil {
		return c.IdealHarvestSchedule()
	}
	if !c.Valid() {
		return HarvestSchedule{}
	}
	out := HarvestSchedule{FirstWetDays: float64(s.RealtimeRules.CropMinutes[c]) / Day}
	if c.Orchard() {
		out.RecurringWetDays = float64(s.RealtimeRules.OrchardRegrowMinutes[c]) / Day
	}
	return out
}
