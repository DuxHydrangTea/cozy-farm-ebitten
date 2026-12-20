package practice

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestR25PracticeFixturesUseRealInteractionTargets(t *testing.T) {
	s, ok := Fresh(Field)
	if !ok || s.Day != 1 || s.Clock != 0 || s.Level != 0 || s.SelectedItem() != farm.WheatSeed ||
		s.Inv[farm.WheatSeed] != FieldSeeds || s.Plots[RipePlot].Growth != .95 ||
		s.Target() != (farm.Target{Kind: "plot", Index: EmptyPlot}) {
		t.Fatalf("field source fixture was moved or changed: %+v", s)
	}
	if a, b := s.PlotPos(EmptyPlot), s.PlotPos(RipePlot); s.Player != (world.Vec{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}) {
		t.Fatal("current sparse-grid Academy uses exact midpoint")
	}
	if q := s.TargetAt(s.PlotPos(RipePlot), true); q != (farm.Target{Kind: "plot", Index: RipePlot}) {
		t.Fatalf("the ordinary pointer must find the adjacent crop: %+v", q)
	}
	m, _ := Fresh(Market)
	if q := town.KeyboardTarget(m.Player, m.Day, m.Clock); q.Kind != world.KindStall || q.Index != trade.Market ||
		m.Inv[farm.Wheat] != 6 || m.Inv[farm.WheatSeed] != 0 || m.Clock != 104 {
		t.Fatalf("market source fixture: %+v", q)
	}
	s, _ = Fresh(Rest)
	if s.Target().Kind != "bed" || s.Clock != 505 || s.Plots[EmptyPlot].Growth != 1 {
		t.Fatal("rest source fixture")
	}
	s, _ = Fresh(Care)
	if s.Target() != (farm.Target{Kind: "pen", Index: farm.Chicken}) || s.Clock != 210 || s.Inv[farm.Wheat] != 4 ||
		s.Animals[0].Progress != 1 || s.Animals[1].Kind != farm.Chicken {
		t.Fatal("care source fixture")
	}
	s, _ = Fresh(Neighbors)
	if q := town.KeyboardTarget(s.Player, s.Day, s.Clock); q.Kind != world.KindNPC || q.Index != town.Mira {
		t.Fatalf("neighbor fixture must start at actual Mira reach: %+v", q)
	}
	n := 0
	for _, board := range s.Quests {
		for _, q := range board {
			if !q.Valid(s.Day) {
				t.Fatal("invalid practice quest", q)
			}
			if q.Status == quests.Offered {
				n++
			}
		}
	}
	old := s.Quests
	s.Step(.01)
	if n != 1 || s.Quests != old || s.Inv[farm.Wheat] != 2 {
		t.Fatal("only one actual quest offer survives refresh")
	}
	if _, ok = Fresh(LessonCount); ok {
		t.Fatal("unrecognized lessons must not initialize a farm")
	}
}

func TestPracticeWheatUsesOrdinaryGrowthPlantAndHarvest(t *testing.T) {
	s, _ := Fresh(Field)
	original := s
	p := Progress{Lesson: Field}
	old := s
	s.FieldWork(EmptyPlot, s.SelectedItem(), false)
	p.Observe(old, s, Event{})
	if !p.Planted || p.Harvested || p.Done() || s.Inv[farm.WheatSeed] != FieldSeeds-1 {
		t.Fatal("ordinary planting must be the first verified transition")
	}
	old = s
	s.FieldWork(RipePlot, s.SelectedItem(), false)
	p.Observe(old, s, Event{})
	if p.Harvested || p.Done() || s.Inv[farm.Wheat] != 0 {
		t.Fatal("can't teach harvesting an unripe crop")
	}
	s.Step(5)
	old = s
	s.FieldWork(RipePlot, s.SelectedItem(), false)
	p.Observe(old, s, Event{})
	if !p.Done() || s.Inv[farm.Wheat] != 1 || s.Plots[RipePlot].Crop != farm.CropNone ||
		s.Plots[EmptyPlot].Crop != farm.CropWheat {
		t.Fatal("real harvest completes the lesson, not a preview")
	}
	restart, _ := Fresh(Field)
	if restart != original {
		t.Fatal("restarting is deterministic and does not keep lesson progress")
	}
}

func TestPracticeRestCareAndMarketUseActualGameActions(t *testing.T) {
	{
		s, _ := Fresh(Rest)
		p := Progress{Lesson: Rest}
		p.Observe(s, s, Event{OpenedBed: true})
		if p.Done() || !p.OpenedBed {
			t.Fatal("opening/canceling bed prompt is not sleeping")
		}
		old := s
		if !s.Sleep() {
			t.Fatal("real rest rejected")
		}
		p.Observe(old, s, Event{})
		if !p.Done() || s.Day != 2 || s.Clock != 0 || s.Plots[0].Growth != 1 {
			t.Fatal("rest must use real day transition")
		}
	}
	{
		s, _ := Fresh(Care)
		p := Progress{Lesson: Care}
		old := s
		s.WorkPen(farm.Chicken, farm.Hands, false)
		p.Observe(old, s, Event{})
		if !p.Collected || p.Fed || p.Done() || s.Inv[farm.Egg] != 1 {
			t.Fatal("a real ready egg is collected first")
		}
		old = s
		s.WorkPen(farm.Chicken, farm.Hands, false)
		p.Observe(old, s, Event{})
		if !p.Done() || s.Inv[farm.Wheat] != 3 || s.Animals[0].Feed <= 0 && s.Animals[1].Feed <= 0 {
			t.Fatal("the actual hungry ration consumes one demo wheat")
		}
	}
	{
		s, _ := Fresh(Market)
		p := Progress{Lesson: Market}
		p.Observe(s, s, Event{OpenedMarket: true})
		if p.Done() {
			t.Fatal("quote browsing is not a sale")
		}
		for _, o := range trade.Rows(&s, trade.Market, true) {
			if o.Key != "sell" || o.Item != farm.Wheat {
				continue
			}
			old := s
			if _, ok := trade.Apply(&s, o); !ok {
				t.Fatal("ordinary Market sale failed")
			}
			p.Observe(old, s, Event{})
			if !p.Done() || s.Inv[farm.Wheat] != 1 || s.Coins-old.Coins != 5*farm.MarketQuote(farm.Wheat, s.Day) {
				t.Fatal("lesson must use real quoted payment")
			}
			return
		}
		t.Fatal("no real wheat sale offer")
	}
}

func TestPracticeR23ActualMiraAcceptCloseAndDeliver(t *testing.T) {
	s, _ := Fresh(Neighbors)
	p := Progress{Lesson: Neighbors}
	p.Observe(s, s, Event{OpenedMira: true})
	p.Observe(s, s, Event{ClosedMira: true})
	if p.Done() {
		t.Fatal("leaving before accepting cannot complete tutorial")
	}
	before := s
	if !s.Quests.Accept(town.Mira, 0, s.Day) {
		t.Fatal("ordinary quest accept failed")
	}
	p.Observe(before, s, Event{})
	if !p.Accepted || p.Done() || s.Inv != before.Inv || s.Coins != before.Coins {
		t.Fatal("accepting alone cannot finish or pay")
	}
	p.Observe(s, s, Event{ClosedMira: true})
	if !p.Done() || p.Delivered {
		t.Fatal("accept and return to Plaza is the required lesson; delivery is optional")
	}
	p.Observe(s, s, Event{OpenedMira: true})
	before = s
	if !s.Quests.Deliver(town.Mira, 0, s.Day, &s.Coins, &s.Inv) {
		t.Fatal("normal real hand-in failed")
	}
	p.Observe(before, s, Event{})
	if !p.Delivered || s.Coins-before.Coins != 30 || before.Inv[farm.Wheat]-s.Inv[farm.Wheat] != 2 ||
		s.Quests.Deliver(town.Mira, 0, s.Day, &s.Coins, &s.Inv) {
		t.Fatal("hand-in must exchange 2 wheat for 30 demo coins only once")
	}
}
