package qa_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

// Walk each step through the actual Go collision code. Only the growth/night wait
// is accelerated. This is an input-independent simulation route, not a physical test.
func TestWalkMarketAndHome(t *testing.T) {
	g := farm.New()
	g.Slot = 1
	walk := func(label string, end farm.Vec) {
		t.Helper()
		for range 1800 {
			dx, dy := end.X-g.Player.X, end.Y-g.Player.Y
			if math.Hypot(dx, dy) < 5 {
				return
			}
			x, y := math.Copysign(1, dx), math.Copysign(1, dy)
			if math.Abs(dx) < 2 {
				x = 0
			}
			if math.Abs(dy) < 2 {
				y = 0
			}
			g.Move(x, y, 1./60, false, false)
			g.Step(1. / 60)
		}
		t.Fatalf("%s: could not walk to %v from last location %v", label, end, g.Player)
	}
	walk("north access", farm.Vec{X: 285, Y: 390})
	walk("north of row", farm.Vec{X: g.PlotPos(0).X, Y: 390})
	for i := range 6 {
		walk("sow", g.PlotPos(i))
		got := g.Target()
		if got.Kind != "plot" || got.Index != i {
			t.Fatalf("plot %d target %v", i, got)
		}
		g.Interact(false)
		if g.Plots[i].Crop != farm.CropWheat || g.Inv[farm.WheatSeed] != 5-i {
			t.Fatalf("sow %d", i)
		}
	}
	g.Step(86)
	for i := range 6 {
		walk("harvest", g.PlotPos(i))
		g.Interact(false)
		if g.Inv[farm.Wheat] != i+1 {
			t.Fatalf("harvest %d", i)
		}
	}
	walk("farm gate", farm.FarmGate)
	g.Interact(false)
	if g.Area != farm.Town {
		t.Fatal("did not enter Town")
	}
	stall := world.Stalls[trade.Market]
	walk("beside market", farm.Vec{X: stall.X - 70, Y: stall.Y + 34})
	walk("market", farm.Vec{X: stall.X, Y: stall.Y + 28})
	if got := g.Target(); got.Kind != "stall" || got.Index != trade.Market {
		t.Fatalf("market hit-test %v", got)
	}
	var offer trade.Offer
	for _, o := range trade.Rows(&g, trade.Market, true) {
		if o.Item == farm.Wheat {
			offer = o
			break
		}
	}
	before := g.Coins
	rec, ok := trade.Apply(&g, offer)
	if !ok || rec.Count != 5 || g.Inv[farm.Wheat] != 1 || g.Coins != before+5*farm.MarketQuote(farm.Wheat, g.Day) {
		t.Fatalf("market with %v -> %v, bag %d, coins %d", offer, rec, g.Inv[farm.Wheat], g.Coins)
	}
	walk("town gate", farm.TownGate)
	g.Interact(false)
	if g.Area != farm.Farm {
		t.Fatal("did not return to Farm")
	}
	walk("north of gate", farm.Vec{X: g.Player.X, Y: 390})
	walk("across north road", farm.Vec{X: 285, Y: 390})
	walk("home approach", farm.FarmStart)
	walk("bed", farm.BedPos)
	if got := g.Target(); got.Kind != "bed" {
		t.Fatalf("bed hit-test %v", got)
	}
	if g.Sleep() {
		t.Fatal("early sleep should refuse")
	}
	g.Step(farm.Dusk - g.Clock + 1)
	if !g.Sleep() || g.Day != 2 || g.Clock != 0 || g.Inv[farm.Wheat] != 1 {
		t.Fatalf("dawn result %d/%.2f/wheat %d", g.Day, g.Clock, g.Inv[farm.Wheat])
	}
}
