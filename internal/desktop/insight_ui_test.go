package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/outlook"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func insightGame(c int) *Game {
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Area = farm.Town
	g.state.Player = world.Stalls[c]
	g.state.Player.Y += 52
	g.state.Inv[farm.Berry] = 8
	g.openTown("stall", c)
	return g
}
func TestReadOnlyInsightUsesActualMerchantSelectionAndNoCrossConfirm(t *testing.T) {
	g := insightGame(trade.Market)
	before := g.state
	for idx, row := range trade.Rows(&g.state, trade.Market, false) {
		if row.Key == "sell" && row.Item == farm.Berry {
			g.market.row = idx
			g.market.quote = row
			g.market.painted = true
			break
		}
	}
	if !g.market.painted {
		t.Fatal("missing initial row")
	}
	_ = g.step(input{slot: -1, openInsight: true, ok: true})
	if g.menu != insightPanel || g.insight.item != farm.Berry || g.insight.mode != outlook.Whole || g.state != before {
		t.Fatal("selection/open sold or mutated")
	}
	_ = g.step(input{slot: -1, insightLot: true})
	if g.insight.mode != outlook.One {
		t.Fatal("lot")
	}
	_ = g.step(input{slot: -1, ok: true})
	_ = g.step(input{slot: -1, openInsight: true})
	if g.menu != merchant || g.state != before {
		t.Fatal("inspection sold")
	}
	g.state.Player = world.FountainPos
	g.insightOpen()
	if g.menu != merchant {
		t.Fatal("remote entrance")
	}
}
func TestReadOnlyLandClickDifferentTargetAndRefusePurchase(t *testing.T) {
	g := insightGame(trade.Land)
	g.state.Coins = 2000
	g.state.Inv[farm.Wheat], g.state.Inv[farm.Egg] = 8, 8
	s := g.state
	_ = g.step(input{slot: -1, openInsight: true})
	if g.insight.level != 1 || g.menu != insightPanel {
		t.Fatal("entry")
	}
	b := g.insightHit(14)
	g.step(input{slot: -1, click: true, mx: b.x + 7, my: b.y + 8})
	g.step(input{slot: -1, release: true, mx: b.x + 7, my: b.y + 8})
	if g.insight.level != 4 {
		t.Fatal("wrong future deed")
	}
	g.step(input{slot: -1, ok: true})
	g.step(input{slot: -1, back: true})
	if g.menu != merchant || g.state != s {
		t.Fatal("read-only deed bought/changed game")
	}
}
func TestInsightNativeFixtureCannotExecute(t *testing.T) {
	for _, n := range []string{"market-outlook", "land-plan"} {
		g := &Game{state: farm.New(), w: 960, h: 600}
		if e := g.setupInsightSmoke(n); e != nil || g.menu != insightPanel {
			t.Fatal(n, e)
		}
		s := g.state
		for _, i := range []input{{ok: true}, {interact: true}, {openInsight: true}} {
			i.slot = -1
			g.step(i)
		}
		if g.state != s {
			t.Fatal(n, "inspection mutated farm")
		}
	}
}
