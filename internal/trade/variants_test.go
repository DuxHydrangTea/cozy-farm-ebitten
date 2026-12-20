package trade

import (
	"testing"

	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/save"
	w "cozyfarm.local/golang/internal/world"
)

func findOption(rows []Offer, key string, item int) (r Offer) {
	for _, o := range rows {
		if o.Key == key && (item == 0 || o.Item == item) {
			return o
		}
	}
	return
}
func nearCounter(c int) f.State {
	g := f.New()
	g.Day = 2
	g.Area = f.Town
	g.Player = w.Stalls[c]
	return g
}
func TestR25MarketSurplusPreservesSharedReservesAndFilters(t *testing.T) {
	g := nearCounter(Market)
	g.Coins = 0
	g.Inv[f.Wheat] = 12
	g.Stash[f.Wheat] = 999
	g.Inv[f.Fertilizer] = 4
	split := MarketKeep(&g, f.Wheat)
	if split.Deed != 4 || split.Recipe != 2 || split.Starter != 1 || split.Courier != 3 || split.Spare != 2 {
		t.Fatal(split)
	}
	plain := findOption(Rows(&g, Market, true), "sell", f.Wheat)
	if plain.Count != 5 {
		t.Fatal(plain)
	}
	v := Variants{Filter: MarketHarvest, Surplus: true}
	exposed := v.Options(&g, Market, true)
	if len(exposed) != 1 || exposed[0].Count != 2 || exposed[0].Item != f.Wheat {
		t.Fatal(exposed)
	}
	before := g
	if _, ok := v.Apply(&g, plain); ok || before != g {
		t.Fatal("oversized stale row sold protected stock")
	}
	r, ok := v.Apply(&g, exposed[0])
	if !ok || r.Count != 2 || g.Inv[f.Wheat] != 10 || g.Stash != before.Stash || g.Coins != 24 {
		t.Fatal(r, g)
	}
	if q := findOption(v.Options(&g, Market, true), "sell", f.Wheat); q.Reason != "No unreserved stock" || q.Count != 1 {
		t.Fatal(q)
	}
	v.Filter = MarketPen
	if q := findOption(v.Options(&g, Market, false), "sell", f.Fertilizer); q.Count != 1 || q.Reason != "" || !v.Surplus {
		t.Fatal(q)
	}
	if findOption(v.Options(&g, Market, false), "sell", f.Wheat).Key != "" {
		t.Fatal("filter leak")
	}
	v.Filter = MarketHarvest
	g.OrderClaimDay = g.Day
	if MarketKeep(&g, f.Wheat).Spare != 3 {
		t.Fatal("claimed Courier still reserves stock")
	}
	g.Coins = CoinLimit - f.MarketQuote(f.Wheat, g.Day)
	if q := findOption(v.Options(&g, Market, true), "sell", f.Wheat); q.Count != 1 || q.Reason != "" {
		t.Fatal("pouch cap", q)
	}
}
func TestR25BuybackOnlyRealWholeMostRecentMarketLot(t *testing.T) {
	g := nearCounter(Market)
	g.Coins = 20
	g.Inv[f.Egg] = 5
	v := Variants{}
	if q := v.Buyback.Quote(&g); q.Item != 0 {
		t.Fatal(q)
	}
	before := g
	q := findOption(v.Options(&g, Market, true), "sell", f.Egg)
	r, ok := v.Apply(&g, q)
	if !ok || r.Count != 5 || r.DeltaCoins <= 0 {
		t.Fatal(r)
	}
	sold := g
	deal := v.Buyback.Quote(&g)
	if deal.Count != 5 || deal.Total != q.Total || deal.Unit != q.Unit {
		t.Fatal(deal)
	}
	if _, ok = v.Buyback.Press(&g, deal); ok || !v.Buyback.Armed() || g != sold {
		t.Fatal("first press must only review")
	}
	g.Inv[f.Egg] = 995
	full := g
	if r, ok = v.Buyback.Press(&g, v.Buyback.Quote(&g)); ok || r.Message != "Bag is full" || v.Buyback.Armed() || g != full {
		t.Fatal(r, g)
	}
	g = sold
	g.Coins = q.Total - 1
	poor := g
	if r, ok = v.Buyback.Press(&g, v.Buyback.Quote(&g)); ok || r.Message != "Not enough coins" || g != poor {
		t.Fatal(r, g)
	}
	g = sold
	v.Buyback.Press(&g, deal)
	if r, ok = v.Buyback.Press(&g, deal); !ok || r.Count != 5 || r.DeltaCoins != -q.Total || g != before {
		t.Fatal(r, g)
	}
	if _, ok = v.Buyback.Press(&g, deal); ok || g != before || v.Buyback.Quote(&g).Item != 0 {
		t.Fatal("old sale bought twice")
	}
	// A new sale replaces the lot; leaving/removing its witnessed date refuses it.
	g.Inv[f.Wheat] = 2
	o := findOption(v.Options(&g, Market, false), "sell", f.Wheat)
	if _, ok = v.Apply(&g, o); !ok {
		t.Fatal("second sale")
	}
	if v.Buyback.Quote(&g).Item != f.Wheat {
		t.Fatal("not latest lot")
	}
	v.Buyback.Press(&g, v.Buyback.Quote(&g))
	g.Day++
	hold := g
	if _, ok = v.Buyback.Press(&g, deal); ok || g != hold || v.Buyback.Quote(&g).Item != 0 {
		t.Fatal("late buyback")
	}
}
func TestR25CourierPaidDeedUsesWholeOverlappingMaterialsAndSaveClaim(t *testing.T) {
	g := nearCounter(Land)
	g.Player.Y += 62
	g.Coins = 144
	g.Inv[f.Wheat] = 6
	g.Inv[f.Egg] = 2
	g.Stash[f.Wheat] = 50
	q := CourierDeedQuote(&g)
	if q.Item != f.Wheat || q.OrderUnits != 3 || q.Needs[f.Wheat] != 7 || q.Needs[f.Egg] != 2 || q.Discount != 36 || q.Price != 144 || q.Reason != "Missing materials" {
		t.Fatal(q)
	}
	before := g
	if _, ok := CourierDeedApply(&g, q); ok || g != before {
		t.Fatal("partially charged")
	}
	g.Inv[f.Wheat] = 7
	g.Coins = 143
	q = CourierDeedQuote(&g)
	if q.Reason != "Not enough coins" {
		t.Fatal(q)
	}
	g.Coins = 144
	v := Variants{}
	rows := v.Options(&g, Land, false)
	normal := findOption(rows, "upgrade", 0)
	combined := findOption(rows, "courier-deed", f.Wheat)
	if normal.Key == "" || combined.Key == "" || normal.Reason != "Not enough coins" || combined.Reason != "" || combined.Total != 144 {
		t.Fatal(rows)
	}
	g.Inv[f.Egg]++
	before = g
	if _, ok := v.Apply(&g, combined); ok || g != before {
		t.Fatal("stale ingredients committed")
	}
	g.Inv[f.Egg]--
	if r, ok := v.Apply(&g, combined); !ok || r.DeltaCoins != -144 || g.Coins != 0 || g.Level != 1 || g.OrderClaimDay != g.Day || g.Inv[f.Wheat] != 0 || g.Inv[f.Egg] != 0 || g.Stash != before.Stash {
		t.Fatal(r, g)
	}
	if _, ok := v.Apply(&g, combined); ok {
		t.Fatal("second deed committed")
	}
	snapshot, e := save.FromFarm(g, nil)
	if e != nil {
		t.Fatal(e)
	}
	rebuilt, e := snapshot.Farm()
	if e != nil {
		t.Fatal(e)
	}
	rebuilt.Player = w.Stalls[Market]
	rebuilt.Inv[f.Wheat] = 8
	if orders.Quote(&rebuilt, false).Status != orders.Claimed || orders.Quote(&rebuilt, true).Status != orders.Claimed || orders.Deliver(&rebuilt, orders.Quote(&rebuilt, false)) {
		t.Fatal("daily claim not enforced after roundtrip")
	}
	ordinary := nearCounter(Land)
	ordinary.Inv[f.Wheat] = 4
	ordinary.Inv[f.Egg] = 2
	ordinary.Coins = 180
	if _, ok := v.Apply(&ordinary, findOption(v.Options(&ordinary, Land, false), "upgrade", 0)); !ok || ordinary.Level != 1 || ordinary.OrderClaimDay != 0 {
		t.Fatal("ordinary deed changed")
	}
}

func TestR25BuybackRestoresOnlyActualCapacityLimitedBatch(t *testing.T) {
	g := nearCounter(Market)
	g.Inv[f.Wheat] = 17
	unit := f.MarketQuote(f.Wheat, g.Day)
	g.Coins = CoinLimit - 2*unit
	v := Variants{}
	before := g
	o := findOption(v.Options(&g, Market, true), "sell", f.Wheat)
	if o.Count != 2 {
		t.Fatal(o)
	}
	receipt, ok := v.Apply(&g, o)
	if !ok || receipt.Count != 2 || g.Inv[f.Wheat] != 15 || g.Coins != CoinLimit {
		t.Fatal(receipt)
	}
	q := v.Buyback.Quote(&g)
	if q.Count != 2 || q.Total != 2*unit {
		t.Fatal(q)
	}
	v.Buyback.Press(&g, q)
	if r, ok := v.Buyback.Press(&g, q); !ok || r.Count != 2 || g != before {
		t.Fatal(r, g)
	}
}
