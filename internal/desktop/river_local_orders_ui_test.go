package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverOrderPanelRequiresConfirmationAndDoesNotTouchShipping(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	wheat := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[wheat] = 3
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("setup pending shipping")
	}
	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fTab+int(farmOrders))
	if g.farmPanel.mode != farmOrders || g.farmPanel.focus != fTab+int(farmOrders) || g.farmPanel.confirm {
		t.Fatal("open order fresh from ledger", g.farmPanel)
	}
	farmClick(t, g, fAct)
	if !g.farmPanel.confirm || s.BagQty(wheat) != 3 || s.Coins != 100 {
		t.Fatal("first click did not confirm without a sale")
	}
	g.farmPointer(165, 486, true, false)
	g.farmPointer(165, 486, false, true)
	if g.farmPanel.confirm {
		t.Fatal("clicking away kept delivery armed")
	}
	farmClick(t, g, fAct)
	farmClick(t, g, fAct)
	if s.Coins != 122 || s.BagQty(wheat) != 0 || s.ShipQty(r.EggItem) != 1 ||
		s.Economy.LatestReceipt != nil || s.LocalOrder().Available || g.guideCue().phase == guideDone {
		t.Fatal("local delivery changed shipping, tutorial or one-time reward")
	}
	g.farmActivate(fAct)
	if s.Coins != 122 || g.farmPanel.confirm {
		t.Fatal("same-day repeat advanced a second request")
	}
}

func TestRiverOrderTabVisibleInLedgerButNotPen(t *testing.T) {
	g := farmCheckGame()
	g.openFarmPanel(farmReceipt, -1)
	if got := g.nextFarmTab(); got != fTab+int(farmOrders) {
		t.Fatal("cannot reach order tab with Tab/Y", got)
	}
	for i, o := range g.s.Objects {
		if o.Kind == r.Coop {
			g.openFarmPanel(farmPen, i)
			break
		}
	}
	g.farmActivate(fTab + int(farmOrders))
	if g.farmPanel.mode != farmPen {
		t.Fatal("hidden order tab opened from pen context")
	}
	g.farmActivate(fTab + int(farmReceipt))
	if got := g.nextFarmTab(); got != fTab+int(farmShipping) {
		t.Fatal("pen tabs navigated to hidden order tab", got)
	}
}
