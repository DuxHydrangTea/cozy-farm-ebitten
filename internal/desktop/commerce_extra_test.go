package desktop

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	w "cozyfarm.local/golang/internal/world"
	"testing"
)

func commerceFixture(pair bool) *Game {
	g := &Game{w: 960, h: 600, state: f.New()}
	g.state.Day = 2
	g.state.Level = 2
	g.enter(merchant)
	if pair {
		g.market.counter = trade.Workshop
		g.state.Player = w.ProcessPos
		g.state.Inv[f.Egg] = 5
		g.state.Inv[f.Milk] = 3
		g.state.Inv[f.Wheat] = 4
	} else {
		g.market.counter = trade.Market
		g.state.Area = f.Town
		g.state.Player = w.Stalls[3]
		g.state.Inv[f.Wheat] = 5
	}
	g.openCommerce(pair)
	return g
}
func commerceNeutral(g *Game)       { _ = g.commerceStep(input{slot: -1}); g.commercePaint() }
func commerceEdge(g *Game, i input) { commerceNeutral(g); _ = g.commerceStep(i) }
func commerceClick(g *Game, h int) {
	commerceNeutral(g)
	r := g.commerceRect(h)
	_ = g.commerceStep(input{slot: -1, mx: r.x + r.w/2, my: r.y + 2, click: true, mouseHold: true})
	_ = g.commerceStep(input{slot: -1, mx: r.x + r.w/2, my: r.y + 2, release: true})
}
func TestPairedCommercePanelRoute(t *testing.T) {
	g := commerceFixture(true)
	if g.menu != pairBench {
		t.Fatal("not open")
	}
	before := g.state
	// Pair defaults to two empty slots; select Bread x2 and Cheese x3 through actual UI rows.
	for _, row := range []int{0, 1, 2, 3, 3} {
		commerceClick(g, row)
	}
	if g.commerce.recipes != [2]int{0, 1} || g.commerce.counts != [2]int{2, 3} {
		t.Fatal(g.commerce)
	}
	commerceClick(g, 4)
	if !g.commerce.armed || g.state != before {
		t.Fatal("not reviewed")
	}
	// Held accept is not a fresh second action. Clicking another box on release cannot publish.
	g.commercePaint()
	_ = g.commerceStep(input{slot: -1, confirm: true})
	if g.state != before {
		t.Fatal("held published")
	}
	commerceNeutral(g)
	r := g.commerceRect(4)
	_ = g.commerceStep(input{slot: -1, mx: r.x + r.w/2, my: r.y + 2, click: true})
	_ = g.commerceStep(input{slot: -1, mx: r.x - 9, my: r.y - 2, release: true})
	if g.state != before {
		t.Fatal("cross target release")
	}
	commerceClick(g, 4)
	if g.state.Inv[f.Bread] != 2 || g.state.Inv[f.Cheese] != 3 || g.state.Inv[f.Egg] != 0 || g.state.Stash != before.Stash {
		t.Fatal("wrong pair")
	}
	commerceEdge(g, input{slot: -1, back: true})
	if g.menu != merchant || g.market.counter != trade.Workshop {
		t.Fatal("wrong parent")
	}
}
func TestCourierCommerceKeyboardStaleAndReturn(t *testing.T) {
	g := commerceFixture(false)
	if g.menu != courier {
		t.Fatal("not open")
	}
	before := g.state
	commerceEdge(g, input{slot: -1, ok: true})
	if !g.commerce.mixed {
		t.Fatal("payment not toggled")
	}
	commerceEdge(g, input{slot: -1, down: true})
	commerceEdge(g, input{slot: -1, ok: true})
	if !g.commerce.armed || g.state != before {
		t.Fatal("first accept changed state")
	}
	g.state.Coins++
	next := g.state
	commerceEdge(g, input{slot: -1, ok: true})
	if g.commerce.armed || g.state != next {
		t.Fatal("stale quote")
	}
	g.state.Coins--
	commerceEdge(g, input{slot: -1, ok: true})
	g.commerceClear()
	if g.commerce.armed {
		t.Fatal("focus guard")
	}
	commerceEdge(g, input{slot: -1, ok: true})
	commerceEdge(g, input{slot: -1, ok: true})
	if g.state.Inv[f.Wheat] != 2 || g.state.Coins != 56 || g.state.Inv[f.Fertilizer] != 2 || g.state.OrderClaimDay != 2 {
		t.Fatal("wrong courier", g.state.Inv, g.state.Coins)
	}
	committed := g.state
	commerceEdge(g, input{slot: -1, ok: true})
	if committed != g.state {
		t.Fatal("delivered twice")
	}
	commerceClick(g, -1)
	if g.menu != merchant || g.market.counter != trade.Market {
		t.Fatal("wrong parent")
	}
}
func TestCommerceReachAndBackGuard(t *testing.T) {
	g := &Game{w: 840, h: 600, state: f.New()}
	g.enter(merchant)
	g.market.counter = trade.Workshop
	g.openCommerce(true)
	if g.menu != merchant {
		t.Fatal("remote pair")
	}
	g.market.counter = trade.Market
	g.openCommerce(false)
	if g.menu != merchant {
		t.Fatal("remote courier")
	}
	g = commerceFixture(false)
	for i := 0; i < 3; i++ {
		commerceEdge(g, input{slot: -1, down: true, ok: true})
	}
	if g.commerce.armed || g.state.OrderClaimDay != 0 {
		t.Fatal("nav and confirm same frame")
	}
	commerceClick(g, -1)
	if g.menu != merchant {
		t.Fatal("cannot escape")
	}
}
func TestPairQuantityClampsAndMouseSideIsStable(t *testing.T) {
	g := commerceFixture(true)
	r := g.commerceRect(1)
	clickAt := func(a, b int) {
		commerceNeutral(g)
		_ = g.commerceStep(input{slot: -1, mx: a, my: r.y + 8, click: true})
		_ = g.commerceStep(input{slot: -1, mx: b, my: r.y + 8, release: true})
	}
	clickAt(r.x+4, r.x+r.w-4)
	if g.commerce.counts[0] != 1 {
		t.Fatal("press minus/release plus should not modify")
	}
	for i := 0; i < 8; i++ {
		clickAt(r.x+r.w-4, r.x+r.w-4)
	}
	if g.commerce.counts[0] != 5 {
		t.Fatal("batch upper bound")
	}
	for i := 0; i < 8; i++ {
		clickAt(r.x+4, r.x+4)
	}
	if g.commerce.counts[0] != 1 {
		t.Fatal("batch lower bound")
	}
}
