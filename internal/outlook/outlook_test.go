package outlook

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	"testing"
)

func TestMarketReadOnlySeasonWalletAndTerminal(t *testing.T) {
	g := farm.New()
	g.Day = 6
	g.Inv[farm.Berry] = 8
	g.Stash[farm.Berry] = 300
	g.Coins = trade.CoinLimit - 45
	s := g
	for mode, qty := range []int{8, 1, 5} {
		m := Market(&g, farm.Berry, mode)
		if m.Count != 7 || m.Bag != 8 || m.Quantity != qty || !m.Days[0].Peak || m.Days[2].Peak {
			t.Fatal(m)
		}
		wallet, best := 0, 0
		for j, z := range m.Days {
			u := farm.MarketQuote(farm.Berry, g.Day+j)
			if u != z.Unit || z.Fit != min(qty, 45/u) || z.Payout != z.Fit*u {
				t.Fatal(z)
			}
			if z.Unit > m.Days[best].Unit {
				best = j
			}
			if z.Payout > m.Days[wallet].Payout {
				wallet = j
			}
		}
		if m.Best != best || m.WalletBest != wallet {
			t.Fatal("tie not earliest")
		}
	}
	if g != s {
		t.Fatal("preview mutated farm")
	}
	g.Day = farm.LastDay
	g.Coins = trade.CoinLimit
	m := Market(&g, farm.Berry, Whole)
	if m.Count != 1 || m.Best != 0 || m.Days[0].Fit != 0 || m.Days[0].Day != farm.LastDay {
		t.Fatal(m)
	}
	for _, i := range []int{-1, farm.Hands, farm.WheatSeed, farm.NumItems} {
		if v := Market(&g, i, Whole); v.Count != 0 || v.Best != -1 {
			t.Fatal("unsupported item")
		}
	}
}
func TestLandDeedsRawStockAndWoolGoal(t *testing.T) {
	g := farm.New()
	a := g
	l := Land(&g, 4)
	if !l.Valid || l.Direct[farm.Bread] != 5 || l.Direct[farm.Cheese] != 5 || l.CoinCost != 1815 || l.WheatNow != 84 || l.WheatTarget != 73 || l.PlotsTarget != 36 || l.AnimalsTarget != 20 || g != a {
		t.Fatal(l)
	}
	g.Level = 3
	g.Inv[farm.Bread] = 1
	l = Land(&g, 4)
	if l.Raw[farm.Wheat] != 4 || l.Raw[farm.Egg] != 5 || l.Raw[farm.Milk] != 3 || l.Raw[farm.Wool] != 3 {
		t.Fatal(l.Raw)
	}
	g = farm.New()
	g.Inv[farm.Wheat], g.Stash[farm.Wheat] = 1, 2
	l = Land(&g, 1)
	if l.Needs[0].Chest != 2 || l.Needs[0].Seek != 1 {
		t.Fatal(l.Needs)
	}
	g.Level = 4
	g.Coins = trade.AnimalCost(farm.Bee) - 1
	if Land(&g, 4).Goal != "save-bee" {
		t.Fatal("overbudget")
	}
	g.Coins++
	if Land(&g, 4).Goal != "buy-bee" {
		t.Fatal("bee buy")
	}
	g.Animals[0] = farm.Animal{Kind: farm.Bee, Progress: .25}
	g.Inv[farm.Wheat] = 0
	if Land(&g, 4).Goal != "find-feed-bee" {
		t.Fatal("unpaid partial")
	}
	g.Inv[farm.Berry] = 1
	if Land(&g, 4).Goal != "feed-bee" {
		t.Fatal("hungry")
	}
	g.Animals[0].Feed = 2
	if Land(&g, 4).Goal != "wait-bee" {
		t.Fatal("busy")
	}
}
