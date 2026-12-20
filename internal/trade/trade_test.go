package trade

import (
	"cozyfarm.local/golang/internal/farm"
	"testing"
)

func at(counter int) farm.State {
	g := farm.New()
	g.Area = farm.Town
	p := [5]farm.Vec{{X: 420, Y: 335}, {X: 780, Y: 335}, {X: 1140, Y: 335}, {X: 570, Y: 735}, {X: 1010, Y: 735}}
	g.Player = p[counter]
	return g
}
func find(t *testing.T, g *farm.State, c int, key string, item int, batch bool) Offer {
	t.Helper()
	for _, o := range Rows(g, c, batch) {
		if o.Key == key && o.Item == item {
			return o
		}
	}
	t.Fatalf("missing %s %d", key, item)
	return Offer{}
}
func TestSeedClampSeasonAndAtomicBasket(t *testing.T) {
	g := at(Seeds)
	rows := Rows(&g, Seeds, true)
	if len(rows) != 9 || rows[0].Item != farm.WheatSeed || rows[0].Count != 4 || rows[0].Total != 20 {
		t.Fatal("budget clamp", rows)
	}
	r, ok := Apply(&g, rows[0])
	if !ok || r.DeltaCoins != -20 || g.Coins != 4 || g.Inv[farm.WheatSeed] != 10 {
		t.Fatal(r)
	}
	old := g
	if _, ok := Apply(&g, rows[0]); ok || old != g {
		t.Fatal("stale double buy")
	}
	seasonal := find(t, &g, Seeds, "buy-seed", farm.MelonSeed, false)
	if seasonal.Reason != "Out of season" {
		t.Fatal(seasonal)
	}
	if _, ok := Apply(&g, seasonal); ok || g != old {
		t.Fatal("season blocker")
	}
	g.Coins = 33
	basket := find(t, &g, Seeds, "seed-basket", farm.BerrySeed, true)
	if basket.Count != 5 || basket.Total != 33 {
		t.Fatal(basket)
	}
	if _, ok := Apply(&g, basket); !ok || g.Coins != 0 || g.Inv[farm.WheatSeed] != 13 || g.Inv[farm.BerrySeed] != 2 {
		t.Fatal("basket")
	}
	g.Coins = 33
	g.Inv[farm.BerrySeed] = 998
	old = g
	if _, ok := Apply(&g, find(t, &g, Seeds, "seed-basket", farm.BerrySeed, false)); ok || g != old {
		t.Fatal("partial bundle")
	}
}
func TestBarterDoesNotBorrowFromChestOrCrossTown(t *testing.T) {
	g := at(Seeds)
	g.Stash[farm.Wheat] = 99
	old := g
	if _, ok := Apply(&g, find(t, &g, Seeds, "seed-barter", farm.WheatSeed, false)); ok || g != old {
		t.Fatal("chest was counted")
	}
	g.Inv[farm.Wheat] = 2
	o := find(t, &g, Seeds, "seed-barter", farm.WheatSeed, true)
	g.Area = farm.Farm
	old = g
	if _, ok := Apply(&g, o); ok || g != old {
		t.Fatal("wrong area")
	}
	g.Area = farm.Town
	if _, ok := Apply(&g, o); !ok || g.Inv[farm.WheatSeed] != 7 || g.Inv[farm.Wheat] != 0 || g.Stash[farm.Wheat] != 99 {
		t.Fatal("barter")
	}
}
func TestMarketCapAndDayPriceStale(t *testing.T) {
	g := at(Market)
	g.Inv[farm.Berry] = 5
	g.Coins = CoinLimit - 45
	o := find(t, &g, Market, "sell", farm.Berry, true)
	if o.Count != 2 || o.Total != 44 || o.Unit != 22 {
		t.Fatal(o)
	}
	r, ok := Apply(&g, o)
	if !ok || r.DeltaCoins != 44 || g.Inv[farm.Berry] != 3 || g.Coins != CoinLimit-1 {
		t.Fatal(r)
	}
	o = find(t, &g, Market, "sell", farm.Berry, false)
	old := g
	if o.Reason != "Your coin pouch is full" {
		t.Fatal(o)
	}
	if _, ok := Apply(&g, o); ok || g != old {
		t.Fatal("pouch")
	}
	g.Coins = 0
	o = find(t, &g, Market, "sell", farm.Berry, false)
	g.Day++
	old = g
	if _, ok := Apply(&g, o); ok || g != old {
		t.Fatal("stale day")
	}
	o = find(t, &g, Market, "sell", farm.Berry, true)
	if o.Unit != 23 || o.Count != 3 {
		t.Fatal(o)
	}
}
