package desktop

import (
	"fmt"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestUnitCommerceUIQuotesAndPresets(t *testing.T) {
	g := farmCheckGame()
	id := r.MilkItem
	s := g.s
	s.Economy.Bag = map[r.FarmItem]int{id: 500}
	old := g.quoteShippingSend(id)
	if old.unit != id.Price() {
		t.Fatal(old)
	}
	s.Version = r.UnitEconomySaveVersion
	s.UnitEconomy = true
	s.Coins = 10000
	q := g.quoteShippingSend(id)
	if q.unit != s.ItemPrice(id) || q.unit == old.unit || q.max != 500 {
		t.Fatal(q)
	}
	buttons := shippingSendButtons(riverShippingSendReview{shown: q, quantity: 1})
	for _, b := range buttons {
		if b.id == sendFive && (b.label != "10" || !b.enabled) || b.id == sendTen && (b.label != "100" || !b.enabled) {
			t.Fatal(b)
		}
	}
	g.marketPanel = riverMarketPanel{mode: r.MarketStallMode, selected: id, qty: 1, percent: r.StallDefaultPercent}
	if got := g.marketQtyLimit(r.PlayerStall{}); got != s.StallSlotLimit(id) {
		t.Fatalf("max = %d, want %d", got, s.StallSlotLimit(id))
	}
	if g.marketLot() != 20 {
		t.Fatal(g.marketLot())
	}
	g.marketActivate(mkMax)
	if g.marketPanel.qty != s.StallSlotLimit(id) {
		t.Fatal(g.marketPanel.qty)
	}
	g.marketActivate(mkLot)
	if g.marketPanel.qty != 20 {
		t.Fatal(g.marketPanel.qty)
	}
	if got := marketSaleQuantity(r.StallSale{Quantity: 3, LegacyLot: true}); got != "×3 lô cũ" {
		t.Fatal(got)
	}
	if got := marketSaleQuantity(r.StallSale{Quantity: 20}); got != "×20" {
		t.Fatal(got)
	}
}

func TestUnitCommerceUIActualTownSellMax(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	id := r.ProduceItem(r.CropWheat)
	s.Economy.Bag = map[r.FarmItem]int{id: 1}
	commerceAtCounter(t, g, r.TownSell)
	if !g.townTradeChoose(id) {
		t.Fatal("item not selected")
	}
	s.UnitEconomy = true
	s.Version = r.UnitEconomySaveVersion
	s.Coins = 10000
	s.Economy.Bag[id] = 5000
	if n := g.townTradePreset(); n != 100 {
		t.Fatal(n)
	}
	want := s.QuoteTownTrade(r.TownSell, id, 1).Limit
	if want != 5000 {
		t.Fatalf("quote: %d", want)
	}
	b := townControlBox(ttMax)
	x, y := b.x+1, b.y+1
	g.townTradePointer(x, y, true, false)
	g.townTradePointer(x, y, false, true)
	if g.townTrade.quantity != want {
		t.Fatal(fmt.Sprint(g.townTrade.quantity))
	}
	if s.Economy.Bag[id] != 5000 || s.Coins != 10000 {
		t.Fatal("preview changed economy")
	}
}
