package trade

import (
	f "cozyfarm.local/golang/internal/farm"
	"testing"
)

func TestLivestockAndDeedBoundaries(t *testing.T) {
	g := at(Livestock)
	g.Coins = 239
	o := find(t, &g, Livestock, "buy-animal", f.Chicken, false)
	before := g
	if o.Reason != "Not enough coins" {
		t.Fatal(o)
	}
	if _, ok := Apply(&g, o); ok || before != g {
		t.Fatal("unfunded animal")
	}
	g.Coins = 1000
	for i := 0; i < 2; i++ {
		o = find(t, &g, Livestock, "buy-animal", f.Chicken, true)
		r, ok := Apply(&g, o)
		if !ok || r.DeltaCoins != -240 || g.Animals[i].Kind != f.Chicken {
			t.Fatal(r)
		}
	}
	o = find(t, &g, Livestock, "buy-animal", f.Chicken, false)
	if o.Reason != "No room in the enclosure" {
		t.Fatal(o)
	}
	g = at(Land)
	g.Coins = 180
	g.Inv[f.Wheat] = 4
	g.Stash[f.Egg] = 2
	o = find(t, &g, Land, "upgrade", 0, false)
	before = g
	if _, ok := Apply(&g, o); ok || before != g {
		t.Fatal("deed spent chest eggs")
	}
	g.Inv[f.Egg] = 2
	o = find(t, &g, Land, "upgrade", 0, false)
	r, ok := Apply(&g, o)
	if !ok || r.DeltaCoins != -180 || g.Level != 1 || g.Inv[f.Egg] != 0 || g.Inv[f.Wheat] != 0 || g.Stash[f.Egg] != 2 || f.PlotCapacity(g.Level) != 12 {
		t.Fatal(r, g)
	}
}
func TestWorkshopAndCookbookSeparate(t *testing.T) {
	g := f.New()
	g.Player = f.ProcessorPos
	g.Inv[f.Wheat] = 7
	g.Inv[f.Egg] = 3
	o := find(t, &g, Workshop, "craft", f.Bread, true)
	if o.Count != 3 || o.Reason != "" {
		t.Fatal(o)
	}
	r, ok := Apply(&g, o)
	if !ok || r.DeltaCoins != 0 || g.Inv[f.Wheat] != 1 || g.Inv[f.Egg] != 0 || g.Inv[f.Bread] != 3 {
		t.Fatal(r)
	}
	g.Area = f.Town
	g.Player = at(Cookbook).Player
	o = find(t, &g, Cookbook, "craft", f.Bread, false)
	before := g
	if o.Reason != "Workshop only" {
		t.Fatal(o)
	}
	if _, ok := Apply(&g, o); ok || before != g {
		t.Fatal("cookbook should not craft")
	}
	o = find(t, &g, Cookbook, "faye-sale", f.Bread, true)
	r, ok = Apply(&g, o)
	if !ok || o.Unit != 53 || g.Inv[f.Bread] != 0 || r.DeltaCoins != 159 {
		t.Fatal(r)
	}
}
func TestWorkshopVariantsAndFullOutput(t *testing.T) {
	g := f.New()
	g.Player = f.ProcessorPos
	g.Level = 2
	g.Inv[f.Milk] = 2
	g.Inv[f.Cheese] = 999
	o := find(t, &g, Workshop, "egg-free", f.Cheese, true)
	before := g
	if o.Reason != "Bag is full" {
		t.Fatal(o)
	}
	if _, ok := Apply(&g, o); ok || before != g {
		t.Fatal("egg-free cheese overflow")
	}
	g.Inv[f.Cheese] = 998
	o = find(t, &g, Workshop, "egg-free", f.Cheese, true)
	if _, ok := Apply(&g, o); !ok || g.Inv[f.Cheese] != 999 || g.Inv[f.Milk] != 0 {
		t.Fatal("egg-free result")
	}
	g.Inv[f.Berry] = 4
	g.Stash[f.Berry] = 8
	o = find(t, &g, Workshop, "keep-seed", f.BerrySeed, true)
	if o.Count != 2 {
		t.Fatal(o)
	}
	if _, ok := Apply(&g, o); !ok || g.Inv[f.BerrySeed] != 2 || g.Inv[f.Berry] != 0 || g.Stash[f.Berry] != 8 {
		t.Fatal("seed recovery")
	}
}
