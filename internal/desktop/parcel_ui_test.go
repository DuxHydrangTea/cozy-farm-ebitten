package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/journal"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func parcelStep(t *testing.T, g *Game, i input) {
	t.Helper()
	if e := g.step(i); e != nil {
		t.Fatal(e)
	}
}
func selectShop(t *testing.T, g *Game, key string, id int) {
	t.Helper()
	rows := g.counterRows()
	for j, o := range rows {
		if o.Key == key && o.Item == id && o.Reason == "" {
			g.market.row = j
			g.offerPaint(rows)
			return
		}
	}
	t.Fatalf("missing actionable %s %d: %v", key, id, rows)
}
func parcelEdge(t *testing.T, g *Game, i input) {
	t.Helper()
	parcelStep(t, g, input{slot: -1})
	g.commercePaint()
	parcelStep(t, g, i)
}
func parcelOpen(t *testing.T, g *Game, c int) {
	t.Helper()
	if c == trade.Workshop {
		g.state.Area = farm.Farm
		g.state.Player = world.ProcessPos
	} else {
		g.state.Area = farm.Town
		g.state.Player = world.Stalls[c]
	}
	parcelStep(t, g, input{slot: -1, interact: true})
	if g.menu != merchant || g.market.counter != c {
		t.Fatal("normal venue did not open", c, g.menu, g.market.counter)
	}
}
func TestCourierBreakfastActualLivestockWorkshopAndMarketPurchases(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Day = 3
	g.state.Level = 2
	g.state.Coins = 520
	g.state.Inv[farm.Wheat] = 2
	g.state.Inv[farm.Egg] = 1
	parcelOpen(t, g, trade.Livestock)
	selectShop(t, g, "buy-animal", farm.Cow)
	parcelStep(t, g, input{slot: -1, ok: true})
	parcelStep(t, g, input{slot: -1, back: true})
	if g.state.Coins != 55 || g.state.Animals[0].Kind != farm.Cow {
		t.Fatal("cow purchase", g.state.Coins)
	}
	parcelOpen(t, g, trade.Workshop)
	selectShop(t, g, "craft", farm.Bread)
	parcelStep(t, g, input{slot: -1, ok: true})
	parcelStep(t, g, input{slot: -1, back: true})
	if g.state.Inv[farm.Bread] != 1 || g.state.Inv[farm.Wheat] != 0 {
		t.Fatal("actual bread craft")
	}
	parcelOpen(t, g, trade.Market)
	selectShop(t, g, "supply", farm.Milk)
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state.Inv[farm.Milk] != 1 || g.state.Coins != 8 || g.state.MarketSupplyDay != 3 {
		t.Fatal("actual milk purchase")
	}
	parcelStep(t, g, input{slot: -1, commerceShortcut: true})
	parcelEdge(t, g, input{slot: -1, parcelMix: true})
	if !g.commerce.mixed {
		t.Fatal("standard crop supports mixed")
	}
	parcelEdge(t, g, input{slot: -1, bagRight: true})
	if g.commerce.parcelMode != orders.Breakfast || g.commerce.mixed {
		t.Fatal("order switch clears fertilizer")
	}
	before := g.state
	parcelEdge(t, g, input{slot: -1, ok: true})
	if !g.commerce.armed || g.state != before {
		t.Fatal("first confirmation does not give or claim")
	}
	parcelEdge(t, g, input{slot: -1, ok: true})
	if g.state.OrderClaimDay != 3 || g.state.Coins != 101 || g.state.Inv[farm.Bread] != 0 || g.state.Inv[farm.Milk] != 0 || g.state.Inv[farm.Fertilizer] != 0 {
		t.Fatal("exact cash-only Breakfast handoff", g.state.Coins)
	}
	x := g.journal.book.Visible(journal.QuestOnly, journal.EveryNeighbor)
	if len(x) != 4 || x[0].Kind != journal.Courier || x[0].Item != 0 || x[0].Neighbor != 0 || x[0].Delta != 2 || x[1].Kind != journal.Item || x[2].Kind != journal.Item || x[3].Kind != journal.Coins || x[3].Delta != 93 {
		t.Fatal("typed receipt", x)
	}
	if g.state.MarketSupplyDay != 3 || orders.Quote(&g.state, true).Status != orders.Claimed {
		t.Fatal("claim independent from supply")
	}
}
func TestCourierSpecialtyCycleStaleAndExactJournalReceipt(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	if e := g.setupParcelSmoke("courier-specialty"); e != nil {
		t.Fatal(e)
	}
	how := g.state
	parcelEdge(t, g, input{slot: -1, ok: true})
	if !g.commerce.armed || g.state != how {
		t.Fatal("specialty review changed state")
	}
	parcelEdge(t, g, input{slot: -1, bagRight: true, ok: true})
	if g.state != how || g.commerce.armed || g.commerce.parcelMode != orders.Specialty {
		t.Fatal("combined selection+accept shouldn't commit")
	}
	parcelEdge(t, g, input{slot: -1, ok: true})
	g.state.Inv[farm.Wool]++
	before := g.state
	parcelStep(t, g, input{slot: -1})
	g.commercePaint()
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state != before || g.commerce.armed {
		t.Fatal("changed stock retained old review")
	}
	parcelEdge(t, g, input{slot: -1, ok: true})
	parcelEdge(t, g, input{slot: -1, ok: true})
	if g.state.OrderClaimDay != 2 || g.state.Coins != before.Coins+208 || g.state.Inv[farm.Wool] != 1 || g.state.Inv[farm.MoonPreserve] != 0 {
		t.Fatal("specialty payment")
	}
	x := g.journal.book.Visible(journal.QuestOnly, journal.EveryNeighbor)
	if len(x) != 4 || x[0].Kind != journal.Courier || x[0].Neighbor != -1 || x[0].Delta != 2 {
		t.Fatal("wrong Specialty receipt", x)
	}
}
func TestCourierLockedBreakfastNoMixAndCrossButtonGuard(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Day = 2
	g.state.Level = 1
	g.state.Inv[farm.Bread] = 3
	g.state.Inv[farm.Milk] = 3
	parcelOpen(t, g, trade.Market)
	parcelStep(t, g, input{slot: -1, commerceShortcut: true})
	parcelEdge(t, g, input{slot: -1, bagLeft: true})
	if g.commerce.parcelMode != orders.Breakfast {
		t.Fatal("locked preview missing")
	}
	before := g.state
	parcelEdge(t, g, input{slot: -1, ok: true})
	parcelEdge(t, g, input{slot: -1, parcelMix: true})
	parcelEdge(t, g, input{slot: -1, ok: true})
	if g.state != before || g.commerce.armed || g.commerce.mixed {
		t.Fatal("locked or mixed leaked")
	}
	a, b := g.parcelRect(), g.commerceRect(g.commerceAction())
	parcelStep(t, g, input{slot: -1})
	g.commercePaint()
	parcelStep(t, g, input{slot: -1, click: true, mouseHold: true, mx: a.x + 2, my: a.y + 2})
	parcelStep(t, g, input{slot: -1, release: true, mx: b.x + 2, my: b.y + 2})
	if g.state != before || g.commerce.parcelMode != orders.Breakfast {
		t.Fatal("cross button changed offer or receipt")
	}
}
