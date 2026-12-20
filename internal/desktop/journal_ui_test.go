package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/journal"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func journalClick(g *Game, h1, h2 int) {
	a, b := g.journalRect(h1), g.journalRect(h2)
	_ = g.step(input{slot: -1, click: true, mouseHold: true, mx: a.x + 2, my: a.y + 2})
	_ = g.step(input{slot: -1, release: true, mx: b.x + 2, my: b.y + 2})
}
func TestJournalActualEntriesAndReadOnlyViews(t *testing.T) {
	g := &Game{state: farm.New(), w: 840, h: 600}
	if e := g.setupJournalSmoke(false); e != nil {
		t.Fatal(e)
	}
	if g.journal.book.Count() != 3 || g.journal.book.Summary(1).CoinOut != 5 || g.journal.book.Summary(2).Rests != 1 {
		t.Fatal("did not record actual Seed purchase and sleep")
	}
	before := g.state
	count := g.journal.book.Count()
	journalClick(g, journalSummary, journalBack)
	if g.journal.summary || g.menu != journalPanel {
		t.Fatal("cross-button release")
	}
	journalClick(g, journalSummary, journalSummary)
	if !g.journal.summary {
		t.Fatal("summary pointer")
	}
	_ = g.step(input{slot: -1, bagRight: true})
	if !g.journal.previous || g.state != before || g.journal.book.Count() != count {
		t.Fatal("read-only previous day")
	}
	_ = g.step(input{slot: -1, journalSummary: true})
	if g.journal.summary || g.journal.previous || g.menu != journalPanel {
		t.Fatal("return to journal")
	}
	_ = g.step(input{slot: -1, back: true})
	if g.menu != playing || g.state != before || g.journal.book.Count() != count {
		t.Fatal("journal changed simulated time or progress")
	}
}
func TestJournalRealAnimalArrivalAndRehomeWithoutNoopRows(t *testing.T) {
	g := &Game{state: farm.New(), w: 960, h: 600}
	g.state.Area = farm.Town
	g.state.Player = world.Stalls[trade.Livestock]
	g.state.Coins = 240
	_ = g.step(input{slot: -1, interact: true})
	if g.menu != merchant || g.market.counter != trade.Livestock {
		t.Fatal("could not open livestock broker")
	}
	o := trade.Rows(&g.state, trade.Livestock, false)[0]
	g.market.quote, g.market.painted = o, true
	_ = g.step(input{slot: -1, ok: true})
	_ = g.step(input{slot: -1, ok: true})
	if count := g.journal.book.Count(); count != 2 {
		t.Fatal("arrival/cost expected once", count)
	}
	_ = g.step(input{slot: -1, back: true})
	g.state.Area = farm.Farm
	g.state.Player = world.PenPos(farm.Chicken)
	_ = g.step(input{slot: -1, openCare: true})
	_ = g.step(input{slot: -1, openRehome: true})
	if g.menu != rehomePanel {
		t.Fatal("did not reach Rehome")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	if g.journal.book.Count() != 2 {
		t.Fatal("first preview wrongly logged")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	rosterEdge(g, input{slot: -1, ok: true})
	if s := g.journal.book.Summary(1); s.Events != 3 || s.Arrivals != 1 || s.Rehomes != 1 || s.CoinOut != 240 {
		t.Fatal(s)
	}
	f := g.journal.book.Visible(journal.FarmOnly, journal.EveryNeighbor)
	if len(f) != 1 || f[0].Kind != journal.Rehomed {
		t.Fatal(f)
	}
}
func TestJournalProfileAndPracticeSwapsDoNotReconstructHistory(t *testing.T) {
	g := &Game{state: farm.New(), w: 960, h: 600}
	g.journal.book.Add(journal.Event{Kind: journal.Item, Item: farm.Wheat, Delta: 2, Day: 1, Source: journal.Farm})
	prior := g.journal
	first := g.journalBefore()
	newState := farm.New()
	newState.Day = 2
	newState.Coins = 450
	newState.Inv[farm.Wheat] = 17
	g.replaceProgress(newState)
	g.journalAfter(first)
	if g.journal.book.Count() != 0 || g.journal.epoch == prior.epoch {
		t.Fatal("profile load logged or retained old events")
	}
	stamp := g.journalBefore()
	practice := g.journal.epoch
	g.replaceProgress(farm.New())
	g.journalRestore(prior)
	g.journalAfter(stamp)
	if g.journal.book.Count() != 1 || g.journal.epoch <= practice || g.journal.book.Summary(2).Events != 0 {
		t.Fatal("review reset leaked fixture inventory")
	}
}
func TestJournalCompactControlsAndDayOneYesterdayBlock(t *testing.T) {
	g := &Game{state: farm.New(), w: 840, h: 600}
	_ = g.step(input{slot: -1, openJournal: true})
	_ = g.step(input{slot: -1, journalSummary: true, bagRight: true})
	_ = g.step(input{slot: -1, bagRight: true})
	if !g.journal.summary || g.journal.previous {
		t.Fatal("Day1 has no yesterday")
	}
	for _, id := range []int{journalBack, journalSummary, journalNeighbors, journalToday, journalYesterday, journalFirst, journalLast} {
		r := g.journalRect(id)
		if r.x < 0 || r.y < 0 || r.x+r.w > 840 || r.y+r.h > 600 {
			t.Fatal(r)
		}
	}
}
