package orders

import (
	"testing"

	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func TestCourierGuidanceMatchesTomorrowAcrossDates(t *testing.T) {
	g := f.New()
	for day := 1; day < 56; day++ {
		for level := 0; level <= 4; level++ {
			g.Day, g.Level = day, level
			before := g
			p := Guide(&g, Quote(&g, false))
			tomorrow := g
			tomorrow.Day, tomorrow.Level = day+1, 4
			next := Quote(&tomorrow, false)
			if p.NextItem != next.Item || p.NextAmount != next.Amount || p.NextLevel != next.RequiredLevel || g != before {
				t.Fatalf("day %d level %d wrong forecast %+v, next %+v", day, level, p, next)
			}
		}
	}
	for _, tt := range []struct{ day, item, amount, level int }{
		{1, f.Wheat, 3, 0}, {13, f.Sunflower, 2, 3}, {20, f.MoonPlum, 4, 4},
	} {
		g.Day, g.Level = tt.day, 0
		p := Guide(&g, Quote(&g, false))
		if p.NextItem != tt.item || p.NextAmount != tt.amount || p.NextLevel != tt.level {
			t.Fatalf("source day %d calendar got %+v", tt.day, p)
		}
	}
	g.Day = f.LastDay
	p := Guide(&g, Quote(&g, false))
	if p.NextItem != 0 || p.NextAmount != 0 || p.NextLevel != 0 {
		t.Fatal("terminal day invented tomorrow", p)
	}
	g.Day++
	if Guide(&g, Quote(&g, false)) != (Guidance{}) || Guide(nil, Offer{}) != (Guidance{}) {
		t.Fatal("invalid date/nil should have no advice")
	}
}

func TestCourierGuidanceReportsExactMarketChestAndPouch(t *testing.T) {
	g := f.New()
	g.Day, g.Area, g.Player = 2, f.Town, world.Stalls[3]
	g.Inv[f.Wheat], g.Stash[f.Wheat] = 1, 1
	q := Quote(&g, false)
	before := g
	p := Guide(&g, q)
	if q.Item != f.Wheat || q.Status != MissingStock || q.Amount != 3 || q.Coins != 42 || p.Missing != 2 || p.ChestTake != 1 || p.MarketValue != 36 ||
		p.Remaining != 0 || p.Balance != 66 || p.CoinSpace != 0 || g != before || Deliver(&g, q) || g != before {
		t.Fatal("market, chest, and readonly projections", q, p)
	}
	g.Stash[f.Wheat] = 10
	p = Guide(&g, Quote(&g, false))
	if p.ChestTake != 2 || p.Missing != 2 {
		t.Fatal("chest is advisory and capped to shortfall", p)
	}
	g.Inv[f.Wheat], g.Coins = 8, CoinMax-41
	q = Quote(&g, false)
	p = Guide(&g, q)
	if q.Status != PouchFull || p.Balance != CoinMax+1 || p.CoinSpace != 1 || p.Remaining != 5 {
		t.Fatal("one coin overflow", q, p)
	}
	g.Coins--
	q = Quote(&g, false)
	p = Guide(&g, q)
	if q.Status != Ready || p.Balance != CoinMax || p.CoinSpace != 0 || p.Remaining != 5 || !Deliver(&g, q) {
		t.Fatal("exact fit", q, p)
	}
	if g.Inv[f.Wheat] != p.Remaining || g.Coins != p.Balance || g.Stash[f.Wheat] != 10 || Quote(&g, false).Status != Claimed {
		t.Fatal("actual stock/purse don't match guidance")
	}
}

func TestCourierGuidanceMixedOverflowAndExactFit(t *testing.T) {
	g := f.New()
	g.Day, g.Area, g.Player = 2, f.Town, world.Stalls[3]
	g.Inv[f.Wheat], g.Inv[f.Fertilizer], g.Coins = 4, f.InventoryLimit-1, CoinMax-31
	q := Quote(&g, true)
	p := Guide(&g, q)
	before := g
	if q.Coins != 32 || q.Fertilizer != 2 || q.Status != PouchFull || !q.BagFull || p.CoinSpace != 1 || p.FertSpace != 1 ||
		p.MarketValue != 36 || Deliver(&g, q) || g != before {
		t.Fatal("mixed exact overflow (both caps)", q, p)
	}
	g.Coins--
	g.Inv[f.Fertilizer]--
	q = Quote(&g, true)
	p = Guide(&g, q)
	if q.Status != Ready || q.BagFull || p.FertSpace != 0 || p.CoinSpace != 0 || !Deliver(&g, q) {
		t.Fatal("mixed payout exact fit", q, p)
	}
	if g.Inv[f.Wheat] != 1 || g.Inv[f.Fertilizer] != f.InventoryLimit || g.Coins != CoinMax || g.OrderClaimDay != 2 {
		t.Fatal("exact accepted payout")
	}
}
