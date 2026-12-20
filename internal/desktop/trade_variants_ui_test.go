package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/journal"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func marketFixture(t *testing.T, scene string) *Game {
	t.Helper()
	g := &Game{state: farm.New(), w: 840, h: 600}
	if e := g.setupTradeVariantSmoke(scene); e != nil {
		t.Fatal(e)
	}
	return g
}
func variantStep(g *Game, i input) { g.offerPaint(g.counterRows()); g.variantPaint(); _ = g.step(i) }
func variantClick(g *Game, press, release int) {
	g.variantPaint()
	a, b := g.variantRect(press, g.shopRect()), g.variantRect(release, g.shopRect())
	_ = g.step(input{slot: -1, mx: a.x + 2, my: a.y + 2, click: true, mouseHold: true})
	_ = g.step(input{slot: -1, mx: b.x + 2, my: b.y + 2, release: true})
}
func TestCounterSurplusFiltersWrapAndStalePlainRowCannotSell(t *testing.T) {
	g := marketFixture(t, "market-spare")
	saved := g.state
	v := &g.market.variants
	if !v.model.Surplus {
		t.Fatal("surplus absent")
	}
	variantStep(g, input{slot: -1, marketFilter: true})
	if v.model.Filter != trade.MarketHarvest || !v.model.Surplus {
		t.Fatal("F changes only categories")
	}
	variantStep(g, input{slot: -1, batchEdge: true})
	if g.counterRows()[0].Count != 2 {
		t.Fatal("spare count differs")
	}
	variantStep(g, input{slot: -1, marketSpare: true, ok: true})
	if !v.model.Surplus || g.state != saved {
		t.Fatal("toggle and confirm shared frame")
	}
	variantStep(g, input{slot: -1, ok: true})
	if g.state.Inv[farm.Wheat] != 10 || g.state.Coins != saved.Coins+24 {
		t.Fatal("protected stock sold or wrong price")
	}
	variantStep(g, input{slot: -1, ok: true})
	if g.state.Inv[farm.Wheat] != 10 {
		t.Fatal("deed/Courier reserve sold")
	}
	expected := trade.MarketHarvest
	for i := 0; i < 4; i++ {
		variantClick(g, vaFilter, vaFilter)
		expected = (expected + 1) % 4
		if v.model.Filter != expected {
			t.Fatal("did not cycle label")
		}
	}
}
func TestCounterBuybackRealSaleFreshConfirmationAndPointerGuards(t *testing.T) {
	g := marketFixture(t, "market-buyback")
	v := &g.market.variants
	sold := g.state
	g.tradeVariantClear()
	variantClick(g, vaConfirm, vaConfirm)
	if v.model.Buyback.Armed() || g.state != sold {
		t.Fatal("first synthetic click selected old hidden confirmation or bought back")
	}
	// The hidden confirmation was not actionable until first actual review.
	variantClick(g, vaBuyback, vaBuyback)
	if !v.model.Buyback.Armed() || g.state != sold {
		t.Fatal("review changed wallet")
	}
	variantClick(g, vaBuyback, vaConfirm)
	if g.state != sold {
		t.Fatal("cross-target click bought back")
	}
	if v.model.Buyback.Armed() {
		t.Fatal("cross-target sold-row click should cancel the review")
	}
	variantClick(g, vaBuyback, vaBuyback)
	variantClick(g, vaConfirm, vaConfirm)
	if g.state.Inv[farm.Egg] != 5 || g.state.Coins != 24 || g.market.variants.model.Buyback.Quote(&g.state).Item != 0 {
		t.Fatal("did not buy back full lot")
	}
	before := g.state
	variantStep(g, input{slot: -1, marketBuyback: true})
	if g.state != before {
		t.Fatal("old commitment replay")
	}
}
func TestCounterCourierDeedAddsTypedCourierJournalWithoutOverlap(t *testing.T) {
	g := marketFixture(t, "courier-deed")
	if g.market.counter != trade.Land || g.counterRows()[g.market.row].Key != "courier-deed" {
		t.Fatal("missing selectable deed")
	}
	variantStep(g, input{slot: -1, ok: true})
	if g.state.Level != 1 || g.state.Coins != 0 || g.state.Inv[farm.Wheat] != 0 || g.state.OrderClaimDay != g.state.Day {
		t.Fatal("failed accepted combined deed")
	}
	events := g.journal.book.Visible(journal.QuestOnly, journal.EveryNeighbor)
	if len(events) != 1 || events[0].Kind != journal.Courier || events[0].Item != farm.Wheat || events[0].Delta != 3 {
		t.Fatal("journal must record 3 Courier, not 7 combined", events)
	}
	g.state.Player = world.Stalls[3]
	if orders.Quote(&g.state, false).Status != orders.Claimed {
		t.Fatal("market recognizes persisted claim")
	}
}
