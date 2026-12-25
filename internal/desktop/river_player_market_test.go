package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"testing"
)

func marketQA(t *testing.T, scene string) *riverGame {
	t.Helper()
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene(scene); err != nil {
		t.Fatal(scene, err)
	}
	return g
}
func TestPlayerMarketSceneSelectors(t *testing.T) {
	for _, s := range []string{"market-stall-stock", "market-stall-preview", "market-stall-open", "market-stall-revenue", "market-stall-full", "market-fair-open", "market-fair-reward", "market-fair-full", "market-fair-claimed", "market-fair-calendar", "market-stall-world", "market-fair-world", "market-map"} {
		t.Run(s, func(t *testing.T) {
			g := marketQA(t, s)
			if !g.s.InTown() || g.s.ValidateEconomy() != nil {
				t.Fatal("invalid scene state")
			}
			b := g.marketButtons()
			for i, x := range b {
				if x.b.x < 116 || x.b.y < 72 || x.b.x+x.b.w > 1162 || x.b.y+x.b.h > 650 {
					t.Fatal("button outside panel", x)
				}
				for _, y := range b[i+1:] {
					if x.b.x < y.b.x+y.b.w && x.b.x+x.b.w > y.b.x && x.b.y < y.b.y+y.b.h && x.b.y+x.b.h > y.b.y {
						t.Fatal("button overlap", x, y)
					}
				}
			}
		})
	}
}
func marketButton(t *testing.T, g *riverGame, id int) (int, int) {
	t.Helper()
	for _, b := range g.marketButtons() {
		if b.id == id && b.enabled {
			return b.b.x + b.b.w/2, b.b.y + b.b.h/2
		}
	}
	t.Fatalf("missing enabled market button %d", id)
	return 0, 0
}
func marketClick(t *testing.T, g *riverGame, id int) {
	t.Helper()
	x, y := marketButton(t, g, id)
	g.marketPointer(x, y, true, false)
	g.marketPointer(x, y, false, true)
}
func TestPlayerMarketFreshConfirmAndSaveOverlay(t *testing.T) {
	g := marketQA(t, "market-fair-reward")
	s := g.s
	before, _ := json.Marshal(s)
	if g.marketPanel.focus != mkCancel {
		t.Fatal("unsafe preview focus")
	}
	// Repeated default action cancels rather than claiming.
	g.marketActivate(g.marketPanel.focus)
	after, _ := json.Marshal(s)
	if string(before) != string(after) {
		t.Fatal("default confirm mutated")
	}
	marketClick(t, g, mkClaim4)
	x, y := marketButton(t, g, mkConfirm)
	g.marketPointer(x, y, true, false)
	g.path = "only-test-synthetic"
	_, stop, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("test denied") })
	if err != nil || !stop || !g.saveExit.open {
		t.Fatal("failed-close fixture")
	}
	if e := g.Update(); e != nil {
		t.Fatal(e)
	}
	g.stepRiverSaveExit(riverSaveExitInput{cancel: true})
	g.marketPointer(x, y, false, true)
	after, _ = json.Marshal(s)
	if string(before) != string(after) || g.marketPanel.ticket != nil || s.Stock[r.Bench] != 0 {
		t.Fatal("stale release claimed")
	}
	marketClick(t, g, mkClaim4)
	marketClick(t, g, mkConfirm)
	if s.Stock[r.Bench] != 1 || !s.FairMarketView().Instance(7).Claimed4 || s.Economy.TransactionSeq != 4 {
		t.Fatal("fresh claim failed")
	}
	g.marketPointer(x, y, false, true)
	if s.Stock[r.Bench] != 1 || s.Economy.TransactionSeq != 4 {
		t.Fatal("stale double receipt")
	}
}
func TestPlayerMarketPointerAndClock(t *testing.T) {
	g := marketQA(t, "market-stall-preview")
	s := g.s
	minute, seq := s.Minutes, s.Economy.TransactionSeq
	if g.marketPanel.ticket == nil {
		t.Fatal("no preview")
	}
	x, y := marketButton(t, g, mkConfirm)
	g.marketPointer(x, y, true, false)
	g.marketNavigate(1) // disarms mouse
	g.marketPointer(x, y, false, true)
	if s.Economy.TransactionSeq != seq || s.Minutes != minute {
		t.Fatal("mixed input mutated")
	}
	marketClick(t, g, mkConfirm)
	if s.Economy.TransactionSeq != seq+1 || s.PlayerMarketView().Slots[0].Quantity != 10 {
		t.Fatal("deposit did not commit")
	}
	marketClick(t, g, mkHours)
	marketClick(t, g, mkToggle)
	marketClick(t, g, mkConfirm)
	if !s.PlayerMarketView().IsOpen {
		t.Fatal("open action")
	}
	g.closePlayerMarket()
	s.Advance(9 * 60)
	m := s.PlayerMarketView()
	if m.IsOpen || m.Slots[0].Quantity+m.Slots[0].Sold != 10 {
		t.Fatal("time settlement")
	}
	ev := s.DrainMarketClockEvents()
	if len(ev.Sales) != len(m.Sales) {
		t.Fatal("sales not emitted exactly once")
	}
	if again := s.DrainMarketClockEvents(); len(again.Sales) > 0 {
		t.Fatal("replayed sales")
	}
}

func TestPlayerMarketRoutesAtBusyHours(t *testing.T) {
	for _, minute := range []int{360, 540, 780, 1020} {
		g := farmCheckGame()
		g.s.Minutes = 6*r.Day + minute
		g.s.Player = r.FarmTownGate().Center()
		if !g.travelTown() {
			t.Fatal("gate")
		}
		for _, dest := range []struct {
			p    r.Cell
			mode r.MarketMode
		}{{r.At(31, 12), r.MarketStallMode}, {r.At(12, 13), r.MarketFairMode}} {
			if err := g.townQAWalk(dest.p); err != nil {
				t.Fatal(minute, err)
			}
			if g.s.NearbyMarket() != dest.mode || !g.s.Fits(g.s.Player) {
				t.Fatal("wrong venue", minute, dest)
			}
			g.stepTown(riverInput{act: true}, false)
			if g.marketPanel.mode != dest.mode {
				t.Fatal("interaction", minute, dest)
			}
			g.closePlayerMarket()
		}
	}
}
