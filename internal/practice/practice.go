// Package practice supplies deterministic R25 Demo fixtures and observes
// real game actions. It has no storage, profile discovery, or state setters
// for a session passed to it.
package practice

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

type Lesson uint8

const (
	Field Lesson = iota
	Market
	Rest
	Care
	Neighbors
	LessonCount
)
const (
	EmptyPlot   = 0
	RipePlot    = 1
	FieldSeeds  = 3
	MarketWheat = 6
)

func (l Lesson) Valid() bool { return l < LessonCount }

// Fresh is the Go projection of practice_farm/town/rest/neighbors_setup
// and the Care fixture in practice_panel.odin, from the pinned Odin R25.
func Fresh(l Lesson) (farm.State, bool) {
	if !l.Valid() {
		return farm.State{}, false
	}
	s := farm.New()
	switch l {
	case Field:
		s.Slot = 1
		s.Inv[farm.WheatSeed] = FieldSeeds
		s.Plots[RipePlot] = farm.Plot{Crop: farm.CropWheat, Growth: .95}
		a, b := s.PlotPos(EmptyPlot), s.PlotPos(RipePlot)
		s.Player = world.Vec{X: (a.X + b.X) / 2, Y: (a.Y+b.Y)/2 + 12}
		// R25 considered fixed plot slots. The Go field also targets unused
		// cells in the next row; the old +12 cursor can select one of those
		// instead. The local sparse-grid Odin source starts this Demo at
		// the exact midpoint of the same two plots; follow it if necessary.
		if s.Target() != (farm.Target{Kind: "plot", Index: EmptyPlot}) {
			s.Player.Y = (a.Y + b.Y) / 2
		}
	case Market:
		s.Area, s.Clock = farm.Town, 104
		s.Player = world.Stalls[trade.Market].Add(world.Vec{Y: 52})
		s.Inv[farm.WheatSeed], s.Inv[farm.Wheat] = 0, MarketWheat
	case Rest:
		s.Player, s.Clock = world.BedPos, farm.Dusk+25
		s.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	case Care:
		s.Player, s.Clock = world.PenPos(farm.Chicken).Add(world.Vec{Y: 51}), 210
		s.Inv[farm.Wheat] = 4
		s.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
		s.Animals[1] = farm.Animal{Kind: farm.Chicken}
	case Neighbors:
		s.Area, s.Day = farm.Town, 3
		s.Player = town.Positions(s.Day, s.Clock)[town.Mira].Add(world.Vec{Y: 32})
		for j := range s.Quests {
			for k := range s.Quests[j] {
				q := quests.Offer(j, k, s.Day, s.Level)
				if j != town.Mira || k != 0 {
					q.Status, q.OfferDay, q.Deadline, q.ClosedDay = quests.Expired, 1, 2, s.Day
				}
				s.Quests[j][k] = q
			}
		}
		sample := s.Quests[town.Mira][0]
		s.Inv[sample.Item] = sample.Qty
	}
	return s, true
}

type Event struct {
	OpenedMarket, OpenedBed, OpenedMira, ClosedMira bool
}

type Progress struct {
	Lesson                             Lesson
	Planted, Harvested                 bool
	OpenedMarket, Sold                 bool
	OpenedBed, Slept                   bool
	Collected, Fed                     bool
	Met, Accepted, Returned, Delivered bool
}

func (p Progress) Done() bool {
	switch p.Lesson {
	case Field:
		return p.Planted && p.Harvested
	case Market:
		return p.Sold
	case Rest:
		return p.Slept
	case Care:
		return p.Collected && p.Fed
	case Neighbors:
		return p.Accepted && p.Returned
	}
	return false
}

// Observe accepts only evidence from ordinary Farm/market/quest operations.
// Selection, prompting, close or preview alone never fake an inventory gain
// or a hand-in; the desktop calls it only for the disposable current lesson.
func (p *Progress) Observe(before, after farm.State, event Event) {
	if p == nil {
		return
	}
	switch p.Lesson {
	case Field:
		p.Planted = p.Planted || before.Area == farm.Farm && after.Area == farm.Farm &&
			before.Plots[EmptyPlot].Crop == farm.CropNone && after.Plots[EmptyPlot].Crop == farm.CropWheat &&
			after.Inv[farm.WheatSeed] < before.Inv[farm.WheatSeed]
		p.Harvested = p.Harvested || before.Area == farm.Farm && after.Area == farm.Farm &&
			before.Plots[RipePlot].Crop == farm.CropWheat && after.Plots[RipePlot].Crop == farm.CropNone &&
			after.Inv[farm.Wheat] > before.Inv[farm.Wheat]
	case Market:
		p.OpenedMarket = p.OpenedMarket || event.OpenedMarket
		sold := before.Inv[farm.Wheat] - after.Inv[farm.Wheat]
		p.Sold = p.Sold || p.OpenedMarket && before.Area == farm.Town && after.Area == farm.Town &&
			sold > 0 && after.Coins-before.Coins == sold*farm.MarketQuote(farm.Wheat, before.Day)
	case Rest:
		p.OpenedBed = p.OpenedBed || event.OpenedBed
		p.Slept = p.Slept || p.OpenedBed && before.Area == farm.Farm && after.Area == farm.Farm &&
			after.Day == before.Day+1 && after.Clock == 0 && after.Inv == before.Inv
	case Care:
		if before.Area != farm.Farm || after.Area != farm.Farm {
			return
		}
		p.Collected = p.Collected || after.Inv[farm.Egg] > before.Inv[farm.Egg] &&
			before.Animals[0].Kind == farm.Chicken && before.Animals[0].Progress >= 1 && after.Animals[0].Progress == 0
		if before.Inv[farm.Wheat] > after.Inv[farm.Wheat] {
			for i, a := range after.Animals {
				if a.Kind == farm.Chicken && a.Feed > 0 && before.Animals[i].Kind == farm.Chicken && before.Animals[i].Feed <= 0 {
					p.Fed = true
					break
				}
			}
		}
	case Neighbors:
		p.Met = p.Met || event.OpenedMira
		q, r := before.Quests[town.Mira][0], after.Quests[town.Mira][0]
		p.Accepted = p.Accepted || p.Met && q.Status == quests.Offered && r.Status == quests.Active &&
			before.Inv == after.Inv && before.Coins == after.Coins
		p.Returned = p.Returned || p.Accepted && event.ClosedMira
		p.Delivered = p.Delivered || p.Accepted && q.Status == quests.Active && r.Status == quests.Complete &&
			q.Item > farm.Hands && q.Item < farm.NumItems && before.Inv[q.Item]-after.Inv[q.Item] == q.Qty &&
			after.Coins-before.Coins == q.Reward
	}
}
