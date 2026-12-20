// Package planner ports the calendar and what-if field preparation from Odin.
// It performs no IO, holds no global UI state, and does not alter farm.State
// except when explicitly confirming a reviewed R22 chest withdrawal.
package planner

import (
	"math"

	"cozyfarm.local/golang/internal/farm"
)

const (
	CropCount = farm.CropMoonPlum + 1
	MaxPlots  = 36
)

type Status uint8

const (
	Locked Status = iota
	OutOfSeason
	NoSeed
	NoPlot
	RecoverySeed
	PlantNow
	NoFutureSeason
)

type Date struct{ Day, Second int }

var unavailable = Date{-1, -1}

type CalendarRow struct {
	Crop, Seed, BagSeeds, ChestSeeds, Plantable, Unlock, Season, DaysUntilSeason, LastSeasonDay int
	Status                                                                                      Status
	SowDay                                                                                      int
	Harvest, AmendedHarvest                                                                     Date
	FertilizerSaved                                                                             int
}

type CalendarView struct {
	Valid, RecoveryAvailable                       bool
	Day, Season, SeasonDay, DaysToNextSeason, Free int
	Rows                                           [CropCount]CalendarRow
}

func playable(day int) bool { return day >= 1 && day <= farm.LastDay }
func valid(s *farm.State) bool {
	return s != nil && playable(s.Day) && s.Level >= 0 && s.Level <= 4 &&
		s.Clock >= 0 && s.Clock <= farm.DayLength
}
func plus(day, offset int) int {
	if !playable(day) || offset < 0 || offset > farm.LastDay-day {
		return -1
	}
	return day + offset
}

func seasonOffset(crop, day int) int {
	r := farm.Rule(crop)
	if r.Seed == 0 || !playable(day) {
		return -1
	}
	if r.Season < 0 || farm.Season(day) == r.Season {
		return 0
	}
	return 7 - (day-1)%7 + 7*((r.Season-farm.Season(day)+3)%4)
}

func freePlots(s *farm.State) (n int) {
	for _, p := range s.Plots[:farm.PlotCapacity(s.Level)] {
		if p.Crop == farm.CropNone {
			n++
		}
	}
	return
}

func work(crop, level int, amend bool) float32 {
	rate := float32(1) + float32(.04)*float32(level)
	if amend {
		rate *= float32(1.45)
	}
	return float32(farm.Rule(crop).Seconds) / rate
}

// Maturity carries only unfinished daylight work into later mornings.
// Float32 arithmetic mirrors the original Odin simulator's forecast boundary.
func Maturity(day int, clock, required float32) Date {
	w := float64(required)
	if !playable(day) || !(clock >= 0 && clock <= farm.DayLength) || !(w >= 0 && w <= farm.Dusk*float64(farm.LastDay)) {
		return unavailable
	}
	light := max(0, farm.Dusk-clock)
	if light >= required {
		return Date{day, int(math.Ceil(float64(clock + required)))}
	}
	left := required - light
	mornings := max(1, int(math.Ceil(float64(left/farm.Dusk))))
	next := plus(day, mornings)
	if next < 0 {
		return unavailable
	}
	sec := min(farm.Dusk, max(0, left-float32(mornings-1)*farm.Dusk))
	return Date{next, int(math.Ceil(float64(sec)))}
}

func Calendar(s *farm.State) CalendarView {
	if !valid(s) {
		return CalendarView{}
	}
	v := CalendarView{Valid: true, Day: s.Day, Season: farm.Season(s.Day), SeasonDay: 1 + (s.Day-1)%7, Free: freePlots(s)}
	v.DaysToNextSeason = 8 - v.SeasonDay
	if plus(s.Day, v.DaysToNextSeason) < 0 {
		v.DaysToNextSeason = -1
	}
	v.RecoveryAvailable = v.Free > 0 && s.EmergencySeed()
	for c := 1; c < CropCount; c++ {
		r := farm.Rule(c)
		row := CalendarRow{Crop: c, Seed: r.Seed, BagSeeds: s.Inv[r.Seed], ChestSeeds: s.Stash[r.Seed],
			Unlock: r.Level, Season: r.Season, DaysUntilSeason: seasonOffset(c, s.Day), LastSeasonDay: -1, SowDay: -1,
			Harvest: unavailable, AmendedHarvest: unavailable}
		sow := plus(s.Day, row.DaysUntilSeason)
		if sow < 0 {
			row.DaysUntilSeason = -1
		} else if r.Season >= 0 {
			row.LastSeasonDay = min(farm.LastDay, sow+6-(sow-1)%7)
		}
		useRecovery := c == farm.CropWheat && v.RecoveryAvailable && row.BagSeeds <= 0
		switch {
		case s.Level < r.Level:
			row.Status = Locked
		case sow < 0:
			row.Status = NoFutureSeason
		case row.DaysUntilSeason > 0:
			row.Status = OutOfSeason
		case row.BagSeeds <= 0 && !useRecovery:
			row.Status = NoSeed
		case v.Free == 0:
			row.Status = NoPlot
		case useRecovery:
			row.Status, row.Plantable = RecoverySeed, 1
		default:
			row.Status, row.Plantable = PlantNow, min(row.BagSeeds, v.Free)
		}
		if row.Status != Locked && sow > 0 && v.Free > 0 && (row.BagSeeds > 0 || useRecovery) {
			start := float32(0)
			if sow == s.Day {
				start = float32(s.Clock)
			}
			row.SowDay = sow
			row.Harvest = Maturity(sow, start, work(c, s.Level, false))
			if s.Inv[farm.Fertilizer] > 0 {
				row.AmendedHarvest = Maturity(sow, start, work(c, s.Level, true))
				if row.Harvest.Day > 0 && row.AmendedHarvest.Day > 0 {
					row.FertilizerSaved = (row.Harvest.Day-row.AmendedHarvest.Day)*farm.Dusk + row.Harvest.Second - row.AmendedHarvest.Second
				}
			}
		}
		v.Rows[c] = row
	}
	return v
}
