package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func commerceAtCounter(t *testing.T, g *riverGame, m r.TownTradeMode) {
	t.Helper()
	s := g.s
	if !s.InTown() {
		s.Player = r.FarmTownGate().Center()
		if !g.travelTown() {
			t.Fatal("portal")
		}
	}
	for _, f := range rc.Active().Town.Fixtures {
		if f.Service == m.Service() && f.Approach != nil {
			s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
			g.townAct()
			if !g.townTrade.open || g.townTrade.mode != m {
				t.Fatal("actual venue did not open merchant")
			}
			return
		}
	}
	t.Fatal("missing native venue")
}
func TestTownMerchantCancelSafeFocusAndSeparateMouseRelease(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	before := s.Coins
	if g.openTownTrade(r.TownBuy) {
		t.Fatal("merchant opened from farm")
	}
	commerceAtCounter(t, g, r.TownBuy)
	item := r.SeedItem(r.CropWheat)
	stock := s.BagQty(item)
	if !g.townTradeChoose(item) || !g.townTradeQty(2) {
		t.Fatal("choose")
	}
	g.townTradeActivate()
	if !g.townTrade.reviewing || g.townTrade.confirmFocus || s.Coins != before {
		t.Fatal("no safe review")
	}
	g.townTradeActivate()
	if g.townTrade.reviewing || s.Coins != before || s.BagQty(item) != stock {
		t.Fatal("second blind A must cancel")
	}
	// A stale mouse press or release over the new page cannot submit a trade.
	g.townTradeActivate()
	box := townControlBox(ttConfirm)
	x, y := box.x+3, box.y+3
	g.townTradePointer(x, y, false, true)
	if !g.townTrade.reviewing || s.Coins != before {
		t.Fatal("release without own press changed funds")
	}
	g.townTradePointer(x, y, true, false)
	g.townTradeNav(-1, 0)
	g.townTradePointer(x, y, false, true)
	if !g.townTrade.reviewing || s.Coins != before {
		t.Fatal("stale pointer changed funds")
	}
	g.townTradeNav(1, 0)
	g.townTradeActivate()
	if g.townTrade.reviewing || !g.townTrade.open || s.Coins != before-2*r.SeedPrice(r.CropWheat) || s.BagQty(item) != stock+2 || g.townTradeConfirm() {
		t.Fatal("purchase not exactly once")
	}
	g.townTradeBack()
	if g.townTrade.open {
		t.Fatal("did not close")
	}
}
func TestTownMarketActualEntrySellLastStackAndIgnorePendingShipment(t *testing.T) {
	g := farmCheckGame()
	id := r.MilkItem
	g.s.Economy.Bag = map[r.FarmItem]int{id: 2, r.RationItem: 5, r.SeedItem(r.CropWheat): 4}
	g.s.Economy.Shipping = map[r.FarmItem]int{id: 3, r.EggItem: 1}
	before := g.s.Coins
	commerceAtCounter(t, g, r.TownSell)
	if len(g.townTrade.items) != 1 || g.townTradeChoose(r.RationItem) || g.townTradeChoose(r.EggItem) {
		t.Fatal("bad sell catalog")
	}
	g.townTradeQty(1000)
	if g.townTrade.quantity != 2 {
		t.Fatal("sell clamp")
	}
	// Click preview -> release cannot also accept the separate review.
	for _, id := range []int{ttReview, ttConfirm} {
		b := townControlBox(id)
		g.townTradePointer(b.x+3, b.y+3, true, false)
		g.townTradePointer(b.x+3, b.y+3, false, true)
	}
	if g.townTrade.reviewing || len(g.townTrade.items) != 0 || g.s.Coins != before+2*id.Price() || g.s.BagQty(id) != 0 || g.s.ShipQty(id) != 3 || g.townTradeReview() {
		t.Fatal("last-stack sale, empty panel, or queue corruption")
	}
}
