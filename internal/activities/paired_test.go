package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
	"testing"
)

func readyPair() f.State {
	g := f.New()
	g.Level = 2
	g.Player = w.ProcessPos
	g.Inv[f.Egg] = 5
	g.Inv[f.Wheat] = 4
	g.Inv[f.Milk] = 3
	return g
}
func TestPairSharesInputsAndOnlyPublishesReviewedOnce(t *testing.T) {
	g := readyPair()
	q := PairedQuote(&g, 0, 1, 2, 3)
	if q.Status != PairReady || q.Needs[f.Egg] != 5 || q.Needs[f.Wheat] != 4 || q.Needs[f.Milk] != 3 || q.Produces[f.Bread] != 2 || q.Produces[f.Cheese] != 3 {
		t.Fatal(q)
	}
	var r PairReview
	old := g
	if r.Begin(&g, 0, 1, 2, 3) != PairReviewed || r.Begin(&g, 0, 3, 2, 1) != PairReviewed || r.Confirm(&g, 0, 1, 2, 3) != PairReviewed || old != g {
		t.Fatal("not a deliberate review")
	}
	r.Release()
	g.Inv[f.Wool] = 11
	g.Clock = 20
	if r.Confirm(&g, 0, 1, 2, 3) != PairDone || r.Confirm(&g, 0, 1, 2, 3) != PairNotChosen {
		t.Fatal("not exactly once")
	}
	if g.Inv[f.Egg] != 0 || g.Inv[f.Wheat] != 0 || g.Inv[f.Milk] != 0 || g.Inv[f.Bread] != 2 || g.Inv[f.Cheese] != 3 || g.Inv[f.Wool] != 11 || g.Stash != old.Stash || g.Coins != old.Coins || g.Clock != 20 {
		t.Fatal("non-atomic or collateral")
	}
}
func TestPairNoOpForEachBlockerAndStaleReview(t *testing.T) {
	g := readyPair()
	g.Inv[f.Egg] = 4
	g.Inv[f.Cheese] = 998
	q := PairedQuote(&g, 0, 1, 2, 3)
	if q.Status != PairShort || q.Shortages[f.Egg] != 1 || q.Overflow[f.Cheese] != 2 {
		t.Fatal(q)
	}
	g.Inv[f.Egg]++
	if PairedQuote(&g, 0, 1, 2, 3).Status != PairNoRoom {
		t.Fatal("overflow")
	}
	g = readyPair()
	for _, n := range []int{-1, 0, 6} {
		if PairedQuote(&g, 0, 1, n, 1).Status != PairInvalidCount {
			t.Fatal(n)
		}
	}
	if PairedQuote(&g, 0, 6, 1, 1).Status != PairNotChosen || PairedQuote(&g, 0, 0, 1, 1).Status != PairNotChosen || PairedQuote(&g, 0, 2, 1, 1).Status != PairLocked {
		t.Fatal("nonstandard, duplicate, or locked recipe")
	}
	g.Player.X += 85
	if PairedQuote(&g, 0, 1, 2, 3).Status != PairReady {
		t.Fatal("boundary")
	}
	g.Player.X += .001
	if PairedQuote(&g, 0, 1, 2, 3).Status != PairRemote {
		t.Fatal("remote")
	}
	for _, mut := range []func(*f.State){func(p *f.State) { p.Inv[f.Egg]++ }, func(p *f.State) { p.Inv[f.Bread]++ }, func(p *f.State) { p.Player.X++ }, func(p *f.State) { p.Day++ }, func(p *f.State) { p.Level++ }, func(p *f.State) { p.Area = f.Town }} {
		g = readyPair()
		var r PairReview
		r.Begin(&g, 0, 1, 2, 3)
		r.Release()
		mut(&g)
		before := g
		if r.Confirm(&g, 0, 1, 2, 3) != PairStale || g != before {
			t.Fatal("mutated stale terms")
		}
	}
	g = readyPair()
	var r PairReview
	r.Begin(&g, 0, 1, 2, 3)
	r.Release()
	if r.Confirm(&g, 0, 1, 1, 1) != PairStale {
		t.Fatal("quantity changed")
	}
	r.Begin(&g, 0, 1, 1, 1)
	r.Cancel()
	if r.Confirm(&g, 0, 1, 1, 1) != PairNotChosen {
		t.Fatal("cancel")
	}
}
