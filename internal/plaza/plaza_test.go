package plaza

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestStrollOrderAndNewerPin(t *testing.T) {
	g := farm.New()
	old := nav.Pin{Place: nav.Field, Exact: farm.Target{Kind: "plot", Index: 4}}
	n := nav.Guidance{Pin: old}
	var s Stroll
	s.Toggle(&n)
	if p, _, ok := n.Pin.Target(&g); !ok || p != world.GateFarm || s.Tick(&g, &n, true) || s.Stop != Gate {
		t.Fatal("must enter town first")
	}
	g.Area = farm.Town
	g.Player = world.FestivalPos
	s.Tick(&g, &n, true)
	if s.Stop != Gate {
		t.Fatal("future stop advanced")
	}
	g.Player = world.TownStart
	s.Tick(&g, &n, true)
	if s.Stop != Fountain || n.Pin.Place != nav.Plaza {
		t.Fatal("town gate radius")
	}
	g.Player = world.FestivalPos
	s.Tick(&g, &n, false)
	if s.Stop != Fountain {
		t.Fatal("modal advanced tour")
	}
	s.Tick(&g, &n, true)
	g.Clock = 40
	g.Player = town.Positions(g.Day, g.Clock)[0].Add(world.Vec{X: 76})
	s.Tick(&g, &n, true)
	if s.Stop != Neighbor {
		t.Fatal("strict talk boundary")
	}
	g.Player = town.Positions(g.Day, g.Clock)[0]
	before := g
	if !s.Tick(&g, &n, true) || n.Pin != old || g != before {
		t.Fatal("completed tour fail restore/no mutate")
	}
	s.Toggle(&n)
	n.SetPin(nav.Pin{Place: nav.Seeds})
	s.Tick(&g, &n, true)
	if s.Stop != Off || n.Pin.Place != nav.Seeds {
		t.Fatal("newer pin overwritten")
	}
	s.Toggle(&n)
	s.Cancel(&n)
	if n.Pin.Place != nav.Seeds {
		t.Fatal("cancel should restore former pin")
	}
}
func TestCornersOnlyEnterAcrossRadius(t *testing.T) {
	for _, first := range []Corner{Nook, Flowers} {
		g := farm.New()
		g.Area = farm.Town
		var c Corners
		for _, k := range []Corner{first, 1 - first} {
			_, goal, _ := (nav.Pin{Place: k.Info().Place}).Landmark(&g)
			g.Player = goal
			from := goal.Add(world.Vec{Y: 35})
			before := g
			if _, ok := c.Arrive(&g, goal, farm.Town, true); ok {
				t.Fatal("stationary discovery")
			}
			if _, ok := c.Arrive(&g, from, farm.Town, false); ok {
				t.Fatal("modal discovery")
			}
			if _, ok := c.Arrive(&g, from, farm.Farm, true); ok {
				t.Fatal("teleport discovery")
			}
			if got, ok := c.Arrive(&g, from, farm.Town, true); !ok || got != k || g != before {
				t.Fatal(got, ok)
			}
			if _, ok := c.Arrive(&g, from, farm.Town, true); ok {
				t.Fatal("duplicate")
			}
		}
		if c.Count() != 2 || !c.CanPin(Nook) || !c.CanPin(Flowers) || c.CanPin(98) {
			t.Fatal(c)
		}
	}
}
func TestFairBoundariesTimingAndTerminal(t *testing.T) {
	g := farm.New()
	g.Day = 28
	g.Clock = 119.999
	if Phase(&g) != Before || Dates(&g) != ([4]int{28, 35, 42, 49}) || Countdown(&g) != 1 {
		t.Fatal()
	}
	g.Clock = 120
	if Phase(&g) != Open || Countdown(&g) != 525 || Minute(120) != 570 {
		t.Fatal()
	}
	g.Clock = 419.999
	if Phase(&g) != Open || Countdown(&g) != 1 {
		t.Fatal()
	}
	g.Clock = 420
	if Phase(&g) != Closed || Dates(&g) != ([4]int{35, 42, 49, 56}) || Minute(420) != 1095 {
		t.Fatal()
	}
	g.Day = farm.LastDay - 1
	if Phase(&g) != Closed || Dates(&g) != ([4]int{}) {
		t.Fatal("end schedule fabricated")
	}
	g.Clock = math.NaN()
	if Phase(&g) != Invalid || Dates(&g) != ([4]int{}) {
		t.Fatal("invalid clock")
	}
}
func TestReadOnlyMarketSeasonAndActualTravel(t *testing.T) {
	g := farm.New()
	g.Day = 28
	g.Clock = 420
	g.Stash[farm.SnowTurnip] = 1
	price := farm.MarketQuote(farm.SnowTurnip, g.Day)
	g.Coins = trade.CoinLimit - price + 1
	if r := Market(&g); r.Item != farm.SnowTurnip || r.Status != ChestStock || r.Gap != 1 || FairLore(Dates(&g)[0]).Title[0] != "Creekblossom Fair" {
		t.Fatal(r)
	}
	g.Inv[farm.SnowTurnip] = 1
	g.Coins--
	if Market(&g).Status != SellReady {
		t.Fatal("already-owned produce shouldn't depend on seed level")
	}
	g = farm.New()
	g.Day = 7
	g.Clock = 418
	g.Player = world.GateFarm
	g.Plots[0] = farm.Plot{Crop: farm.CropBerry, Growth: .3}
	g.Plots[35] = g.Plots[0]
	before := g
	var v Visit
	if !v.Pump(&g) || !v.Farm.Ready || v.Town.Ready || v.Estimate(&g).Ready {
		t.Fatal("at most one leg per update")
	}
	if !v.Pump(&g) || v.Estimate(&g).Walk.Phase != Closed || v.Estimate(&g).Run.Phase != Open || FieldCarry(&g) != 1 || g != before {
		t.Fatal(v.Estimate(&g), g)
	}
	g.Area = farm.Town
	g.Player = world.FestivalPos
	g.Clock = 120
	v.Pump(&g)
	if e := v.Estimate(&g); !e.Reachable || e.Walk.Clock != 120 || e.Walk.Phase != Open {
		t.Fatal(e)
	}
	g.Player = world.Vec{}
	if v.Estimate(&g).Ready {
		t.Fatal("stale travel reused")
	}
	v.Pump(&g)
	if e := v.Estimate(&g); !e.Ready || e.Reachable {
		t.Fatal(e)
	}
}
func TestBenchWaitExactAndNeverPastDusk(t *testing.T) {
	g := farm.New()
	g.Day = 7
	g.Area = farm.Town
	g.Player = Bench
	g.Clock = 103
	if !CanOpenBench(&g) || BenchWait(&g) != (Wait{Seconds: 15}) {
		t.Fatal("ordinary wait", BenchWait(&g))
	}
	g.Clock = 120 - 7.182449381
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: .1}
	g.Animals[0] = farm.Animal{Kind: farm.Chicken, Feed: 50}
	before := g
	shown := BenchWait(&g)
	if !shown.Opens || shown.Seconds >= 15 || Rest(&g, Wait{Seconds: 15}) || g != before {
		t.Fatal("stale or mismatched wait would act")
	}
	expected := g
	expected.Step(shown.Seconds)
	if !Rest(&g, shown) || g != expected || g.Clock != 120 || Phase(&g) != Open {
		t.Fatal("not ordinary world step at exact opening")
	}
	g.Clock = 479.999
	if w := BenchWait(&g); w.Opens || w.Seconds <= 0 || !Rest(&g, w) || g.Clock != 480 {
		t.Fatal("past dusk", g.Clock)
	}
	g.Day = farm.LastDay
	g.Clock = 119
	if BenchWait(&g).Seconds != 0 {
		t.Fatal("last day should block")
	}
	g.Day = 7
	g.Player = world.FestivalPos
	if CanOpenBench(&g) || BenchWait(&g).Seconds != 0 {
		t.Fatal("remote bench")
	}
}
