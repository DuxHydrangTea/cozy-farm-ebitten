//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *mmoShell) updateMMOShipping(x, y int, click, esc bool) bool {
	if g.inputFocusBlocked {
		g.disarmMMOShipment()
		return g.shipping.open
	}
	_, inventoryAPI := g.api.(client.CommandAPI)
	if !inventoryAPI || !g.commandAvailable() {
		g.closeMMOShipping()
		return false
	}
	toggle := g.controls.tap(e.KeyF2)
	bagTap := g.controls.tap(e.KeyI) || click && mmoPersonalBagBox.contains(x, y)
	if g.shipping.bag.open {
		return g.updateMMOPersonalBag(x, y, click, esc, bagTap, toggle)
	}
	if bagTap && !toggle && g.commands.retry == nil {
		g.openMMOPersonalBag()
		return true
	}
	if !g.shipping.open {
		if toggle || click && mmoInventoryBox.contains(x, y) {
			g.openMMOShipping()
			return true
		}
		return false
	}
	if toggle || esc || click && mmoShipClose.contains(x, y) {
		g.closeMMOShipping()
		return true
	}
	if g.commands.retry != nil {
		g.disarmMMOShipment()
		g.shipping.work = mmoFarmWorkUI{}
		return true
	}
	if (click && mmoShipWorkBox.contains(x, y) || g.controls.tap(e.KeyTab)) && g.loaded.Farm.ModeCommandsBound {
		g.disarmMMOShipment()
		if g.shipping.work.open {
			g.shipping.work = mmoFarmWorkUI{}
		} else {
			g.shipping.work = mmoFarmWorkUI{open: true, batches: 1}
		}
		return true
	}
	if g.shipping.work.open {
		return g.updateMMOFarmWork(x, y, click)
	}
	if g.shipmentBound() && g.shipping.armed && !g.validMMOShipmentReview() {
		g.disarmMMOShipment()
		g.notify(msgQuantityChanged)
	}
	if g.shipLocked() || !click {
		return true
	}
	items := g.shipItems()
	pages := max(1, (len(items)+mmoShipPageSize-1)/mmoShipPageSize)
	g.shipping.page = min(g.shipping.page, pages-1)
	switch {
	case mmoShipPrevious.contains(x, y):
		g.shipping.page = max(0, g.shipping.page-1)
	case mmoShipNext.contains(x, y):
		g.shipping.page = min(pages-1, g.shipping.page+1)
	case mmoShipSend.contains(x, y):
		g.shipping.withdraw = false
		g.shipping.count = 1
		g.notify(msgClear)
		g.armMMOShipment()
	case mmoShipTake.contains(x, y):
		g.shipping.withdraw = true
		g.shipping.count = 1
		g.notify(msgClear)
		g.armMMOShipment()
	case mmoShipConfirm.contains(x, y):
		g.confirmMMOShipment()
	default:
		for i := 0; i < mmoShipPageSize; i++ {
			at := g.shipping.page*mmoShipPageSize + i
			if at < len(items) && mmoShipRow(i).contains(x, y) {
				g.shipping.item = items[at]
				g.shipping.count = 1
				g.notify(msgClear)
				g.armMMOShipment()
				return true
			}
		}
		for i, b := range mmoShipPresets {
			if !b.contains(x, y) || !shipPresetEnabled(i, g.shipping.count, g.shipMax()) {
				continue
			}
			n := g.shipping.count
			switch i {
			case 0:
				n = 1
			case 1:
				n = 10
			case 2:
				n = 100
			case 3:
				n = n - 1
			case 4:
				n = n + 1
			case 5:
				n = g.shipMax()
			}
			g.shipping.count = max(1, min(n, g.shipMax()))
			g.notify(msgClear)
			g.armMMOShipment()
			return true
		}
	}
	return true
}
