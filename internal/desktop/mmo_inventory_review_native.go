//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func (g *mmoShell) shipmentBound() bool {
	return g.movement.enabled || g.loaded.Farm.ModeCommandsBound || g.shipping.review != nil
}
func (g *mmoShell) disarmMMOShipment() {
	g.shipping.armed = false
	g.shipping.review = nil
}
func (g *mmoShell) shipmentContextOK() bool {
	return g.shipping.open && !g.shipping.bag.open && !g.shipping.work.open && g.farmMap.phase == "" && g.indoor.mode == "" && !g.townBlocksFarm() && !g.fishingLocked() && !g.farmNeutral && !g.inputFocusBlocked && !g.building.open && !g.productive.open && !g.journal.ui.open && g.journal.read == nil && !g.townShop.open && !g.townMarket.open && g.loaded.Farm.ModeCommandsBound
}
func (g *mmoShell) shipmentQuote(view mmoFarmActionView) (mmoShipmentReview, bool) {
	s := view.state
	p := g.shipping
	if s == nil || !p.item.Valid() || p.count <= 0 || s.ItemPrice(p.item) <= 0 {
		return mmoShipmentReview{}, false
	}
	n := s.MaxShip(p.item)
	if p.withdraw {
		n = s.MaxWithdrawShip(p.item)
	}
	if p.count > n {
		return mmoShipmentReview{}, false
	}
	return mmoShipmentReview{view: view, item: p.item, count: p.count, max: n, bag: s.BagQty(p.item), queued: s.ShipQty(p.item), price: s.ItemPrice(p.item), withdraw: p.withdraw}, true
}
func (g *mmoShell) armMMOShipment() {
	bound := g.shipmentBound()
	g.disarmMMOShipment()
	if !bound {
		g.shipping.armed = true
		return
	}
	if !g.shipmentContextOK() {
		g.notify(msgAwaitFarm)
		return
	}
	view, ok := g.plainFarmView()
	if !ok {
		g.notify(msgAwaitQuantity)
		return
	}
	quote, ok := g.shipmentQuote(view)
	if !ok {
		g.notify(msgInvalidQuantity)
		return
	}
	g.shipping.review = &quote
	g.shipping.armed = true
}
func (g *mmoShell) validMMOShipmentReview() bool {
	if !g.shipmentBound() {
		return g.shipping.armed
	}
	prior := g.shipping.review
	if !g.shipping.armed || prior == nil || !g.shipmentContextOK() || !g.sameFarmReviewContext(prior.view) {
		return false
	}
	now, ok := g.shipmentQuote(prior.view)
	return ok && now == *prior
}
func (g *mmoShell) confirmMMOShipment() {
	if !g.shipping.open || g.shipping.bag.open || !g.shipping.armed || !g.commandAvailable() {
		if g.shipmentBound() {
			g.disarmMMOShipment()
		}
		return
	}
	if g.shipmentBound() && !g.validMMOShipmentReview() {
		g.disarmMMOShipment()
		g.notify(msgQuantityChanged)
		return
	}
	if g.shipLocked() || g.shipping.count <= 0 || g.shipping.count > g.shipMax() {
		return
	}
	kind := protocol.CommandShip
	if g.shipping.withdraw {
		kind = protocol.CommandWithdrawShip
	}
	if g.shipmentBound() {
		prior := *g.shipping.review
		// During an ordinary Stop heartbeat there may be no complete atomic
		// witness yet. Do not lose already displayed consent, but never POST
		// until a fresh witness matches it exactly.
		if view, ok := g.plainFarmView(); !ok {
			g.notify(msgConfirmStop)
			return
		} else if view != prior.view {
			g.disarmMMOShipment()
			g.notify(msgQuantityChanged)
			return
		}
		if g.sendPlainFarmAction(prior.view, kind, protocol.ItemQuantityPayload{ItemID: int(prior.item), Quantity: prior.count}) {
			g.disarmMMOShipment()
		}
		return
	}
	q, err := client.NewShipmentCommand(g.loaded.Farm.Revision, kind, int(g.shipping.item), g.shipping.count)
	if err != nil {
		g.notify(msgInvalidQuantity)
		return
	}
	g.sendFarmCommand(q)
	if g.pending != nil {
		g.disarmMMOShipment()
	}
}
