//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
)

// The panel's state is presentation only. Its inventory is always the
// latest verified server projection; offline Ship/WithdrawShip never run here.
type mmoShippingUI struct {
	open, withdraw, armed bool
	item                  r.FarmItem
	page, count           int
	work                  mmoFarmWorkUI
	bag                   mmoPersonalBagUI
	review                *mmoShipmentReview
}

var mmoInventoryBox = box{1128, 18, 132, 38}
var mmoPersonalBagBox = box{1038, 18, 82, 38}
var mmoShipClose = box{1085, 106, 118, 40}
var mmoShipPrevious = box{96, 603, 132, 42}
var mmoShipNext = box{599, 603, 132, 42}
var mmoShipSend = box{771, 300, 210, 43}
var mmoShipTake = box{990, 300, 210, 43}
var mmoShipConfirm = box{771, 536, 429, 48}
var mmoShipPresets = [6]box{{771, 412, 58, 42}, {837, 412, 58, 42}, {903, 412, 58, 42}, {969, 412, 58, 42}, {1035, 412, 58, 42}, {1101, 412, 99, 42}}

const mmoShipPageSize = 12

func mmoShipRow(n int) box { return box{96 + (n%2)*320, 178 + (n/2)*68, 310, 60} }

func (g *mmoShell) shipItems() []r.FarmItem {
	if g.preview == nil {
		return nil
	}
	return g.preview.farmPouch() // read-only list shared with F2 offline ledger
}
func (g *mmoShell) closeMMOShipping() {
	g.farmModalClosed(g.shipping.open)
	g.shipping = mmoShippingUI{}
}
func (g *mmoShell) openMMOShipping() {
	g.shipping = mmoShippingUI{open: true, item: -1, count: 1}
	if g.commands.retry == nil {
		g.notify(msgClear)
	}
	for i, id := range g.shipItems() {
		if g.shipping.item < 0 {
			g.shipping.item = id
		}
		if g.preview.s.MaxShip(id) > 0 || g.preview.s.MaxWithdrawShip(id) > 0 {
			g.shipping.item = id
			g.shipping.page = i / mmoShipPageSize
			break
		}
	}
}
func (g *mmoShell) shipMax() int {
	if g.preview == nil || g.shipping.item < 0 || g.preview.s.ItemPrice(g.shipping.item) <= 0 {
		return 0
	}
	if g.shipping.withdraw {
		return g.preview.s.MaxWithdrawShip(g.shipping.item)
	}
	return g.preview.s.MaxShip(g.shipping.item)
}
func (g *mmoShell) shipLocked() bool {
	return g.gameplayPolicy(actionShip) != inputAllowed || !g.farmMovementReady()
}

// Bound-mode shipment consent is scoped to the exact observed item/amount,
// quote values and live stopped farm view. Legacy M1 diagnostic input keeps
// the original armed-bit behavior; it has no movement lease.
type mmoShipmentReview struct {
	view                           mmoFarmActionView
	item                           r.FarmItem
	count, max, bag, queued, price int
	withdraw                       bool
}
