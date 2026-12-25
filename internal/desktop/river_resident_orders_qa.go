package desktop

import (
	"fmt"
	"reflect"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// Native captures use the actual renderer, counter approach, town movement
// and the same board/confirmation handlers in a fresh, unsaved QA farm.
// The goods supplied below are synthetic already-harvested inventory.
func (g *riverGame) prepareResidentOrdersQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "resident-orders-") {
		return false, nil
	}
	switch scene {
	case "resident-orders-missing", "resident-orders-ready", "resident-orders-pinned", "resident-orders-confirm", "resident-orders-delivered", "resident-orders-polish-press", "resident-orders-polish-early", "resident-orders-polish-mid", "resident-orders-polish-wallet":
	default:
		return true, fmt.Errorf("unknown resident orders scene %q", scene)
	}
	if err := g.prepareTownQA("town-seed-list"); err != nil {
		return true, err
	}
	s := g.s
	if !s.ResidentMet("lien") || !g.townTrade.open {
		return true, fmt.Errorf("QA: real shop meeting not recorded")
	}
	g.townTradeBack()
	_, market, err := townQACounter("produce_market")
	if err != nil {
		return true, err
	}
	if err = g.townQAWalk(market); err != nil {
		return true, err
	}
	if !s.AtResidentOrderBoard() {
		return true, fmt.Errorf("QA: market board not reachable")
	}
	g.openResidentOrders()
	// Preserve existing captures as settled frames; only explicit polish
	// scenes hold a particular transient update tick for visual QA.
	defer func() {
		if !strings.HasPrefix(scene, "resident-orders-polish-") {
			g.residentOrders.feel.settle()
		}
	}()
	o, ok := g.residentSelected()
	if !ok || o.ResidentID != "lien" {
		return true, fmt.Errorf("QA: missing resident's real offer")
	}
	before := s.Coins
	if scene == "resident-orders-missing" {
		q, _ := s.QuoteResidentDelivery(o.ID)
		if q.Ready {
			return true, fmt.Errorf("QA: missing items became available")
		}
		return true, nil
	}
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity
	}
	q, _ := s.QuoteResidentDelivery(o.ID)
	if !q.Ready {
		return true, fmt.Errorf("QA: staged delivery not ready")
	}
	if scene == "resident-orders-ready" {
		return true, nil
	}
	if scene == "resident-orders-pinned" {
		g.residentBoardActivate(roPin)
		pinned := s.ResidentOffers()[0]
		if !pinned.Pinned {
			return true, fmt.Errorf("QA: pin did not apply")
		}
		g.residentOrderBack()
		s.Advance(r.Day + 360 - s.Minutes%r.Day)
		g.openResidentOrders()
		if !reflect.DeepEqual(s.ResidentOffers()[0], pinned) {
			return true, fmt.Errorf("QA: pinned snapshot changed")
		}
		return true, nil
	}
	g.residentBoardActivate(roDeliver)
	if g.residentOrders.review == nil || g.residentOrders.focus != roCancel || s.Coins != before {
		return true, fmt.Errorf("QA: review changed wallet or lacked safe focus")
	}
	if scene == "resident-orders-confirm" {
		return true, nil
	}
	if scene == "resident-orders-polish-press" {
		g.residentOrders.feel.settle()
		for _, b := range g.residentBoardButtons() {
			if b.id == roConfirm {
				g.residentBoardPointer(b.b.x+b.b.w/2, b.b.y+b.b.h/2, true, false)
			}
		}
		if g.residentOrders.pressed != roConfirm || g.residentOrders.feel.pressedOffset(roConfirm, g.residentOrders.pressed, true) != 2 || g.residentOrders.review == nil || s.Coins != before || s.Economy.TransactionSeq != 0 {
			return true, fmt.Errorf("QA: pressed confirm must not commit")
		}
		return true, nil
	}
	g.residentBoardNavigate(1)
	g.residentBoardActivate(g.residentOrders.focus)
	if g.residentOrders.review != nil || !s.ResidentOffers()[0].Fulfilled || s.Coins != before+o.RewardCoins || s.Economy.TransactionSeq != 1 {
		return true, fmt.Errorf("QA: confirm did not commit exactly once")
	}
	if strings.HasPrefix(scene, "resident-orders-polish-") {
		if g.residentOrders.feel.lastSequence != s.Economy.TransactionSeq || g.residentOrders.feel.deliveryOffer != o.ID || g.residentOrders.feel.deliveryCoins != o.RewardCoins {
			return true, fmt.Errorf("QA: successful event did not start polish")
		}
		age := 8
		if scene == "resident-orders-polish-mid" {
			age = 25
		} else if scene == "resident-orders-polish-wallet" {
			age = 42
		}
		for range age {
			g.residentOrders.feel.advance()
		}
	}
	return true, nil
}
