package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
	"reflect"
	"testing"
)

func TestChestLists(t *testing.T) {
	g := f.New()
	g.Inv[f.Egg] = 1
	g.Stash[f.Egg] = 2
	g.Stash[f.Berry] = 3
	g.Stash[f.MoonPreserve] = 4
	for _, x := range []struct {
		filter          int
		source, deposit bool
		want            []int
	}{
		{All, false, false, []int{f.Berry, f.Egg, f.MoonPreserve, f.WheatSeed}},
		{All, true, false, []int{f.Berry, f.Egg, f.MoonPreserve}},
		{All, true, true, []int{f.Egg, f.WheatSeed}},
		{Supplies, false, false, []int{f.WheatSeed}}, {Crops, false, false, []int{f.Berry}}, {Livestock, false, false, []int{f.Egg}}, {Artisan, false, false, []int{f.MoonPreserve}},
	} {
		if got := ChestRows(&g, x.filter, x.source, x.deposit); !reflect.DeepEqual(got, x.want) {
			t.Fatalf("list %v: %v != %v", x, got, x.want)
		}
	}
	for i := 1; i < f.NumItems; i++ {
		if Category(i) == All {
			t.Fatalf("canonical item %d not selectable", i)
		}
	}
}
func TestChestConservesRejectsStaleAndBounds(t *testing.T) {
	g := f.New()
	g.Player = w.ChestPos.Add(w.Vec{X: 95})
	g.Inv[f.Wheat] = 8
	g.Stash[f.Wheat] = 997
	q := ChestQuote(&g, f.Wheat, 5, true)
	if q.Status != Ready || q.Amount != 2 || q.Limit != 2 || q.BagAfter != 6 || q.ChestAfter != 999 {
		t.Fatal(q)
	}
	before := g
	if !ChestApply(&g, q) || ChestApply(&g, q) || g.Inv[f.Wheat] != 6 || g.Stash[f.Wheat] != 999 || g.Day != before.Day || g.Clock != before.Clock {
		t.Fatal("repeat / conservation")
	}
	if q := ChestQuote(&g, f.Wheat, 1, true); q.Status != Full {
		t.Fatal(q)
	}
	q = ChestQuote(&g, f.Wheat, 5, false)
	g.Stash[f.Wheat]--
	if ChestApply(&g, q) {
		t.Fatal("stale stock")
	}
	g.Stash[f.Wheat]++
	g.Player.X += .01
	if ChestApply(&g, q) || ChestQuote(&g, f.Wheat, 5, false).Status != Remote {
		t.Fatal("remote")
	}
	g.Player = w.ChestPos
	g.Area = f.Town
	if ChestQuote(&g, f.Wheat, 1, true).Status != Remote {
		t.Fatal("wrong area")
	}
	g.Area = f.Farm
	q = ChestQuote(&g, f.Wheat, 999, false)
	if q.Amount != 993 || !ChestApply(&g, q) || g.Inv[f.Wheat] != 999 || g.Stash[f.Wheat] != 6 {
		t.Fatal("max", q)
	}
	if ChestQuote(&g, f.Egg, 1, false).Status != SourceEmpty || ChestApply(&g, ChestQuote(&g, f.Egg, 0, true)) || ChestQuote(&g, f.Hands, 1, true).Status != Unavailable {
		t.Fatal("empty, zero or invalid")
	}
	g.Stash[f.Bread] = -1
	if ChestQuote(&g, f.Bread, 1, true).Status != Unavailable {
		t.Fatal("corrupt bag")
	}
}
func penGame() f.State {
	g := f.New()
	g.Level = 2
	g.Player = w.PenPos(f.Chicken)
	for _, i := range []int{0, 3, 7, 9} {
		g.Animals[i] = f.Animal{Kind: f.Chicken, Feed: 1, Progress: 1}
	}
	g.Animals[1] = f.Animal{Kind: f.Duck, Feed: 1, Progress: 1}
	g.Stash[f.Egg] = 22
	g.Inv[f.Egg] = 996
	g.Inv[f.Fertilizer] = 997
	return g
}
func TestCollectWhatFitsOnlyFirstCanonicalReady(t *testing.T) {
	g := penGame()
	q := CollectQuote(&g, f.Chicken)
	if q.Status != Ready || q.Ready != 4 || q.Fit != 2 || q.Left != 2 || q.ProductRoom != 3 || q.FertilizerRoom != 2 {
		t.Fatal(q)
	}
	old := g
	if !CollectApply(&g, q) || CollectApply(&g, q) {
		t.Fatal("not applied exactly once")
	}
	if g.Inv[f.Egg] != 998 || g.Inv[f.Fertilizer] != 999 || g.Stash != old.Stash || g.Clock != old.Clock || g.Coins != old.Coins {
		t.Fatal("wrong reward or side effects")
	}
	for i, a := range g.Animals {
		if i == 0 || i == 3 {
			if a.Kind != f.Chicken || a.Progress != 0 || a.Feed != 0 {
				t.Fatal("wrong reset", i, a)
			}
		} else if a != old.Animals[i] {
			t.Fatal("unselected roster changed", i, a)
		}
	}
	if CollectQuote(&g, f.Chicken).Status != Full {
		t.Fatal("saturated fertilizer")
	}
}
func TestCollectionRequiresOriginalPartialAndReach(t *testing.T) {
	g := penGame()
	q := CollectQuote(&g, f.Chicken)
	for _, mutate := range []func(*f.State){func(p *f.State) { p.Animals[7].Feed = 0 }, func(p *f.State) { p.Animals[2] = p.Animals[7]; p.Animals[7] = f.Animal{} }, func(p *f.State) { p.Player.X++ }, func(p *f.State) { p.Clock++ }, func(p *f.State) { p.Day++ }, func(p *f.State) { p.Inv[f.Fertilizer]-- }, func(p *f.State) { p.Area = f.Town }} {
		p := g
		mutate(&p)
		before := p
		if CollectApply(&p, q) || p != before {
			t.Fatal("stale quote mutated")
		}
	}
	if CollectQuote(&g, f.Bee).Status != Locked || CollectQuote(&g, f.Duck).Status != Remote {
		t.Fatal("locked/remote")
	}
	g.Inv[f.Egg] = 0
	g.Inv[f.Fertilizer] = 0
	if a := CollectQuote(&g, f.Chicken); a.Status != AllFit || CollectApply(&g, a) {
		t.Fatal("partial on ordinary batch", a)
	}
	for i := range g.Animals {
		g.Animals[i] = f.Animal{}
	}
	if a := CollectQuote(&g, f.Chicken); a.Status != SourceEmpty || CollectApply(&g, a) {
		t.Fatal("empty", a)
	}
}
