package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"reflect"
	"testing"
)

func TestTreeShopLiensSeparateStockAndSafeReview(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	if g.toggleTreeShop() {
		t.Fatal("opened outside Liên")
	}
	commerceAtCounter(t, g, r.TownBuy)
	wallet, version, bag, seq := s.Coins, s.Version, make(map[r.FarmItem]int), s.Economy.TransactionSeq
	for k, v := range s.Economy.Bag {
		bag[k] = v
	}
	if !g.toggleTreeShop() || !g.townTrade.trees {
		t.Fatal("tree tab")
	}
	p := &g.townTrade
	if !g.treeShopChoose(1) || !g.townTradeQty(3) {
		t.Fatal("birch x3")
	}
	for i := 0; i < 20; i++ {
		q, err := g.treeShopQuote(3)
		if err != nil || q.Total != 15 || q.StockBefore != 0 || q.StockAfter != 3 || q.CoinsAfter != wallet-15 {
			t.Fatalf("quote %+v %v", q, err)
		}
	}
	if p.treeTicket != nil || s.Forestry != nil || s.Version != version || s.Coins != wallet || !reflect.DeepEqual(bag, s.Economy.Bag) {
		t.Fatal("projection mutated")
	}
	g.townTradeActivate()
	if !p.reviewing || p.confirmFocus {
		t.Fatal("default cancel")
	}
	g.townTradeActivate()
	if p.reviewing || s.Coins != wallet || s.Forestry != nil {
		t.Fatal("unselected confirm charged")
	}
	g.townTradeActivate()
	b := townControlBox(ttConfirm)
	x, y := b.x+2, b.y+2
	g.townTradePointer(x, y, false, true)
	if !p.reviewing || s.Coins != wallet {
		t.Fatal("unarmed release")
	}
	g.townTradePointer(x, y, true, false)
	g.townTradeNav(-1, 0)
	g.townTradePointer(x, y, false, true)
	if !p.reviewing || s.Coins != wallet {
		t.Fatal("stale click")
	}
	g.townTradePointer(x, y, true, false)
	g.interruptTreeShopInput()
	g.townTradePointer(x, y, false, true)
	if p.reviewing || s.Coins != wallet || s.Forestry != nil {
		t.Fatal("interrupted click")
	}
	g.townTradeActivate()
	oldTicket := p.treeTicket
	g.townTradeNav(1, 0)
	g.townTradeActivate()
	if p.reviewing || !p.open || s.Coins != wallet-15 || s.Version != r.ForestrySaveVersion || s.TreeStock("tree.birch") != 3 || s.TreeStock("tree.oak") != 0 || s.Economy.TransactionSeq != seq+1 || !reflect.DeepEqual(bag, s.Economy.Bag) {
		t.Fatal("wrong wallet or stock")
	}
	if g.townTradeConfirm() {
		t.Fatal("repeat confirm")
	}
	if _, err := s.CommitTreeAction(oldTicket); err == nil {
		t.Fatal("ticket replay")
	}
	g.townTradeBack()
	if !p.open || p.trees || p.treeTicket != nil {
		t.Fatal("return to crop tab")
	}
	if !g.townTradeChoose(r.SeedItem(r.CropWheat)) {
		t.Fatal("existing crop goods lost")
	}
}
func TestTreeShopNoFundsAndStaleQuote(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	commerceAtCounter(t, g, r.TownBuy)
	if !g.toggleTreeShop() || !g.treeShopChoose(2) {
		t.Fatal("spruce")
	}
	p := &g.townTrade
	s.Coins = 6
	if g.treeShopLimit() != 0 || g.townTradeQty(r.MaxTreeStock) || g.townTradeReview() || p.treeTicket != nil || s.Forestry != nil {
		t.Fatal("insufficient funds")
	}
	s.Coins = 21
	if !g.townTradeQty(r.MaxTreeStock) || p.quantity != 3 || !g.townTradeReview() {
		t.Fatal("max quantity")
	}
	s.Coins--
	g.townTradeNav(1, 0)
	g.townTradeActivate()
	if p.reviewing || s.Coins != 20 || s.Forestry != nil || s.TreeStock("tree.spruce") != 0 {
		t.Fatal("stale wallet charged")
	}
	s.Coins = 21
	if !g.townTradeQty(1) || !g.townTradeReview() {
		t.Fatal("review")
	}
	ticket := p.treeTicket
	g.townTradeBack()
	if _, err := s.CommitTreeAction(ticket); err == nil || s.Forestry != nil {
		t.Fatal("cancel not sealed")
	}
}
func TestTreeShopNoTabAtProduceCounter(t *testing.T) {
	g := farmCheckGame()
	commerceAtCounter(t, g, r.TownSell)
	if g.toggleTreeShop() || g.townTrade.trees {
		t.Fatal("tree shop at produce counter")
	}
}

func TestTreeShopHandledSaveFrameCancelsReview(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	commerceAtCounter(t, g, r.TownBuy)
	if !g.toggleTreeShop() || !g.treeShopReview() {
		t.Fatal("review")
	}
	ticket := g.townTrade.treeTicket
	wallet, version := s.Coins, s.Version
	g.townTrade.confirmFocus = true
	b := townControlBox(ttConfirm)
	g.townTradePointer(b.x+2, b.y+2, true, false)
	if err := g.updateTown(&riverSaveFrame{handled: true}); err != nil {
		t.Fatal(err)
	}
	g.townTradePointer(b.x+2, b.y+2, false, true)
	if g.townTrade.reviewing || g.townTrade.treeTicket != nil || s.Coins != wallet || s.Version != version || s.Forestry != nil {
		t.Fatal("handled F5 frame charged purchase")
	}
	if _, err := s.CommitTreeAction(ticket); err == nil {
		t.Fatal("F5 did not retire reviewed ticket")
	}
}
