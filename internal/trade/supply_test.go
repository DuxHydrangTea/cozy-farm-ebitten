package trade

import (
	f "cozyfarm.local/golang/internal/farm"
	"testing"
)

func TestDailySupplyOnceAndOwnedProducerOnly(t *testing.T) {
	g := at(Market)
	g.Coins = 500
	g.Level = 4
	for _, r := range Rows(&g, Market, false) {
		if r.Key == "supply" {
			t.Fatal("no producer")
		}
	}
	g.Animals[0] = f.Animal{Kind: f.Chicken}
	r := find(t, &g, Market, "supply", f.Egg, true)
	if r.Count != 1 || r.Total != 27 {
		t.Fatal(r)
	}
	if _, ok := Apply(&g, r); !ok || g.Inv[f.Egg] != 1 || g.Coins != 473 || g.MarketSupplyDay != 1 {
		t.Fatal("supply purchase")
	}
	old := g
	r = find(t, &g, Market, "supply", f.Egg, true)
	if _, ok := Apply(&g, r); ok || g != old {
		t.Fatal("repeat supply")
	}
	g.Day = 2
	for _, r := range Rows(&g, Market, false) {
		if r.Key == "supply" {
			t.Fatal("duck is missing")
		}
	}
}
