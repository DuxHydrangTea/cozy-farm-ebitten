package errands

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"testing"
)

func TestCounterNoteMatchesOffersAndNeverApplies(t *testing.T) {
	g := farm.New()
	g.Stash[farm.Wheat] = 3
	before := g
	n := Counter(&g, Seeds)
	if n.Status != "ready" || n.Kind != "buy-seed" || n.Item != farm.WheatSeed || n.Price != farm.Rule(farm.CropWheat).Price || n.Balance != g.Coins-n.Price {
		t.Fatal(n)
	}
	n = Counter(&g, Animals)
	if n.Status != "coins" || n.CoinsGap != 240-g.Coins {
		t.Fatal(n)
	}
	n = Counter(&g, Tools)
	if n.Status != "coins and materials" || n.Kind != "deed material" || n.Missing != 4 || n.Chest != 3 || n.Item != farm.Wheat || g != before {
		t.Fatal(n)
	}
	g.Coins = 500
	g.Inv[farm.Wheat] = 4
	g.Inv[farm.Egg] = 2
	n = Counter(&g, Tools)
	if n.Kind != "deed ready" || n.Balance != 320 {
		t.Fatal(n)
	}
	g.Level = 4
	if Counter(&g, Tools).Status != "all deeds" {
		t.Fatal("maxed deed")
	}
	for i := range g.Animals {
		g.Animals[i] = farm.Animal{Kind: farm.Chicken}
	}
	if Counter(&g, Animals).Status != "herd full" {
		t.Fatal("farm cap ignored")
	}
}
func TestCounterPrepHonorsCourierChestAndPouch(t *testing.T) {
	g := farm.New()
	g.Day = 2
	q := orders.Quote(&g, false)
	g.Inv[q.Item] = q.Amount
	if n := Counter(&g, Market); n.Kind != "courier only" || n.Ready < 1 {
		t.Fatal(n)
	}
	g.Inv[q.Item]++
	if n := Counter(&g, Market); n.Kind != "sell" || n.Item != q.Item || n.Price != farm.MarketQuote(q.Item, g.Day) {
		t.Fatal(n)
	}
	g.Inv = [farm.NumItems]int{}
	g.Stash[farm.Bread] = 1
	n := Counter(&g, Recipes)
	if n.Kind != "special in chest" || n.Status != "in chest" || n.Item != farm.Bread {
		t.Fatal(n)
	}
	g.Inv[farm.Bread] = 1
	g.Coins = trade.CoinLimit
	n = Counter(&g, Recipes)
	if n.Kind != "special in bag" || n.Status != "pouch full" || n.CoinsGap != n.Price {
		t.Fatal(n)
	}
	g.Inv[farm.Bread] = 0
	g.Stash[farm.Bread] = 0
	g.Stash[farm.Wheat] = 7
	if n := Counter(&g, Recipes); n.Kind != "special material" || n.Item != farm.Wheat || n.Missing != 2 || n.Chest != 2 {
		t.Fatal(n)
	}
}
