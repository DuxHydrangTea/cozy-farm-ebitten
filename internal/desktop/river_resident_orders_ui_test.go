package desktop

import (
	"strings"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestResidentBoardFarmRouteAndTownGreeting(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	coins, minute := s.Coins, s.Minutes
	g.openFarmPanel(farmOrders, -1)
	g.farmActivate(fAct + 1)
	if !g.residentOrders.open || !g.farmPanel.open || s.Economy.ResidentOrders != nil || s.Coins != coins || s.Minutes != minute {
		t.Fatal("board opening changed game")
	}
	g.residentBoardActivate(roRoute)
	if g.residentOrders.open || g.farmPanel.open || !g.mapOpen || g.mapPin.pin != r.FarmTownGate() {
		t.Fatal("farm route missing")
	}
	g.mapOpen = false
	commerceAtCounter(t, g, r.TownBuy)
	if !s.ResidentMet("lien") {
		t.Fatal("actual shop input did not meet merchant")
	}
	g.townTradeBack()
	g.openResidentOrders()
	if len(s.ResidentOffers()) != 1 || g.residentOrders.selected == "" {
		t.Fatal("actual meeting did not enable offer")
	}
	if !g.townModalOpen() {
		t.Fatal("resident board does not pause town")
	}
	g.residentOrderBack()
	if g.residentOrders.open || s.Coins != coins {
		t.Fatal("close changed state")
	}
}
func TestResidentBoardReviewFocusPointerAndCommit(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	commerceAtCounter(t, g, r.TownBuy)
	g.townTradeBack()
	g.openResidentOrders()
	o := s.ResidentOffers()[0]
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity
	}
	coins, minute := s.Coins, s.Minutes
	g.residentBoardActivate(roDeliver)
	if g.residentOrders.review != nil || s.Coins != coins {
		t.Fatal("delivery allowed outside market")
	}
	g.residentOrderBack()
	for _, f := range rc.Active().Town.Fixtures {
		if f.Service == "produce_market" && f.Approach != nil {
			s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
			break
		}
	}
	g.openResidentOrders()
	g.residentBoardActivate(roPin)
	if !s.ResidentOffers()[0].Pinned || s.Coins != coins {
		t.Fatal("pin changed balances")
	}
	g.residentBoardActivate(roDeliver)
	if g.residentOrders.review == nil || g.residentOrders.focus != roCancel {
		t.Fatal("review should default focus cancel")
	}
	g.residentBoardActivate(g.residentOrders.focus)
	if g.residentOrders.review != nil || s.Coins != coins || s.Economy.TransactionSeq != 0 {
		t.Fatal("blind confirm did not cancel")
	}
	g.residentBoardActivate(roDeliver)
	var confirm farmButton
	for _, b := range g.residentBoardButtons() {
		if b.id == roConfirm {
			confirm = b
		}
	}
	x, y := confirm.b.x+3, confirm.b.y+3
	g.residentBoardPointer(x, y, false, true)
	if g.residentOrders.review == nil || s.Coins != coins {
		t.Fatal("stale release committed")
	}
	g.residentBoardPointer(x, y, true, false)
	g.residentBoardNavigate(1)
	g.residentBoardPointer(x, y, false, true)
	if g.residentOrders.review == nil || s.Coins != coins {
		t.Fatal("navigation failed to disarm pointer")
	}
	g.residentBoardPointer(x, y, true, false)
	g.residentBoardPointer(x, y, false, true)
	if g.residentOrders.review != nil || s.Coins != coins+o.RewardCoins || s.Minutes != minute || s.Economy.TransactionSeq != 1 || !s.ResidentOffers()[0].Fulfilled {
		t.Fatal("actual confirmation failed")
	}
	if !strings.Contains(g.residentOrders.message, "Đã giao") {
		t.Fatal("missing success feedback")
	}
	g.residentBoardActivate(roDeliver)
	if g.residentOrders.review != nil || s.Economy.TransactionSeq != 1 {
		t.Fatal("replayed complete order")
	}
}

func TestResidentBoardNativeScenePreparation(t *testing.T) {
	for _, scene := range []string{"resident-orders-missing", "resident-orders-ready", "resident-orders-pinned", "resident-orders-confirm", "resident-orders-delivered"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			matched, err := g.prepareResidentOrdersQA(scene)
			if !matched || err != nil || !g.residentOrders.open {
				t.Fatal("scene preparation", err)
			}
		})
	}
}
