//go:build !js

package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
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
		g.notice = ""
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
	return g.inputFocusBlocked || g.pending != nil || g.commands.retry != nil || g.commands.busy || g.cadencePending() || g.cadenceVisualActive() || !g.farmMovementReady()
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
		g.notice = "Chờ vị trí server và phiên nông trại."
		return
	}
	view, ok := g.plainFarmView()
	if !ok {
		g.notice = "Chờ server xác nhận đã dừng, rồi chọn lại số lượng."
		return
	}
	quote, ok := g.shipmentQuote(view)
	if !ok {
		g.notice = "Số lượng hoặc vật phẩm không hợp lệ."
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
		g.notice = "Tiến trình hoặc vị trí đã đổi. Chọn lại số lượng."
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
			g.notice = "Chờ server xác nhận đã dừng. Bấm xác nhận lại."
			return
		} else if view != prior.view {
			g.disarmMMOShipment()
			g.notice = "Tiến trình hoặc vị trí đã đổi. Chọn lại số lượng."
			return
		}
		if g.sendPlainFarmAction(prior.view, kind, protocol.ItemQuantityPayload{ItemID: int(prior.item), Quantity: prior.count}) {
			g.disarmMMOShipment()
		}
		return
	}
	q, err := client.NewShipmentCommand(g.loaded.Farm.Revision, kind, int(g.shipping.item), g.shipping.count)
	if err != nil {
		g.notice = "Số lượng hoặc vật phẩm không hợp lệ."
		return
	}
	g.sendFarmCommand(q)
	if g.pending != nil {
		g.disarmMMOShipment()
	}
}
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
	toggle := inpututil.IsKeyJustPressed(e.KeyF2)
	bagTap := inpututil.IsKeyJustPressed(e.KeyI) || click && mmoPersonalBagBox.contains(x, y)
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
	if (click && mmoShipWorkBox.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyTab)) && g.loaded.Farm.ModeCommandsBound {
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
		g.notice = "Tiến trình hoặc vị trí đã đổi. Chọn lại số lượng."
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
		g.notice = ""
		g.armMMOShipment()
	case mmoShipTake.contains(x, y):
		g.shipping.withdraw = true
		g.shipping.count = 1
		g.notice = ""
		g.armMMOShipment()
	case mmoShipConfirm.contains(x, y):
		g.confirmMMOShipment()
	default:
		for i := 0; i < mmoShipPageSize; i++ {
			at := g.shipping.page*mmoShipPageSize + i
			if at < len(items) && mmoShipRow(i).contains(x, y) {
				g.shipping.item = items[at]
				g.shipping.count = 1
				g.notice = ""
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
			g.notice = ""
			g.armMMOShipment()
			return true
		}
	}
	return true
}
func shipPresetEnabled(i, n, maxQty int) bool {
	switch i {
	case 0:
		return maxQty >= 1
	case 1:
		return maxQty >= 10
	case 2:
		return maxQty >= 100
	case 3:
		return n > 1 && maxQty > 0
	case 4:
		return n < maxQty
	case 5:
		return maxQty > 0
	}
	return false
}
func (g *mmoShell) drawShipButton(dst *e.Image, b box, label string, enabled, active bool) {
	x, y := e.CursorPosition()
	fg := mocLaButton(dst, b, active, enabled, false, b.contains(x, y))
	g.ui.center(dst, float64(b.x+b.w/2), mocLaLabelY(b, 18), label, 18, fg)
}
func (g *mmoShell) drawMMOShipping(dst *e.Image) {
	_, inventoryAPI := g.api.(client.CommandAPI)
	if !inventoryAPI || !g.commandAvailable() {
		return
	}
	g.drawShipButton(dst, mmoPersonalBagBox, "I · Túi", true, g.shipping.bag.open)
	g.drawShipButton(dst, mmoInventoryBox, "F2 · Giao", true, g.shipping.open && !g.shipping.bag.open)
	if g.shipping.bag.open {
		g.drawMMOPersonalBag(dst)
		return
	}
	if !g.shipping.open {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{10, 24, 18, 185})
	mocLaDraw(dst, "panel_paper", box{76, 92, 1160, 573})
	mocLaDraw(dst, "panel_forest", box{88, 104, 1136, 54})
	title := "Túi nông sản · Giao hàng"
	if g.shipping.work.open && g.commands.retry == nil {
		title = "Sổ nông vụ · Công việc"
	}
	g.ui.label(dst, 106, 111, title, 28, farmCream)
	g.drawShipButton(dst, mmoShipClose, "Đóng", true, false)
	if g.loaded.Farm.ModeCommandsBound {
		label := "Công việc"
		if g.shipping.work.open {
			label = "Túi & giao hàng"
		}
		g.drawShipButton(dst, mmoShipWorkBox, label, true, g.shipping.work.open)
	}
	if g.shipping.work.open && g.commands.retry == nil {
		g.drawMMOFarmWork(dst)
		return
	}
	items := g.shipItems()
	pages := max(1, (len(items)+mmoShipPageSize-1)/mmoShipPageSize)
	page := min(g.shipping.page, pages-1)
	s := g.preview.s
	for i := 0; i < mmoShipPageSize; i++ {
		b := mmoShipRow(i)
		at := page*mmoShipPageSize + i
		if at >= len(items) {
			mocLaDrawScale(dst, "slot_normal", b, 1)
			continue
		}
		id := items[at]
		sprite := "slot_normal"
		if id == g.shipping.item {
			sprite = "slot_selected"
		}
		mocLaDrawScale(dst, sprite, b, 1)
		g.preview.farmIcon(dst, id, float64(b.x+27), float64(b.y+30))
		g.ui.fitLabel(dst, float64(b.x+56), float64(b.y+5), 244, id.Name(), 19, bark)
		g.ui.fitLabel(dst, float64(b.x+56), float64(b.y+29), 244, fmt.Sprintf("Túi %d  ·  Giỏ %d", s.BagQty(id), s.ShipQty(id)), 16, invInk)
	}
	g.drawShipButton(dst, mmoShipPrevious, "Trang trước", page > 0, false)
	g.drawShipButton(dst, mmoShipNext, "Trang sau", page+1 < pages, false)
	g.ui.center(dst, 414, 611, fmt.Sprintf("%d / %d", page+1, pages), 20, bark)
	mocLaDraw(dst, "panel_tooltip", box{754, 178, 464, 462})
	id := g.shipping.item
	if id < 0 {
		g.ui.label(dst, 775, 205, "Chưa có nông sản", 23, bark)
		return
	}
	g.preview.farmIcon(dst, id, 800, 221)
	g.ui.fitLabel(dst, 830, 200, 366, id.Name(), 26, bark)
	g.ui.fitLabel(dst, 775, 245, 425, fmt.Sprintf("Trong túi: %d · Đã gửi: %d", s.BagQty(id), s.ShipQty(id)), 20, invInk)
	locked := g.shipLocked()
	n := g.shipping.count
	maxQty := g.shipMax()
	g.drawShipButton(dst, mmoShipSend, "Gửi hàng", !locked, !g.shipping.withdraw)
	g.drawShipButton(dst, mmoShipTake, "Lấy lại", !locked, g.shipping.withdraw)
	g.ui.fitLabel(dst, 775, 361, 425, fmt.Sprintf("Số lượng: %d / %d", n, maxQty), 23, bark)
	for i, b := range mmoShipPresets {
		labels := [6]string{"1", "10", "100", "−", "+", "Tất cả"}
		g.drawShipButton(dst, b, labels[i], !locked && shipPresetEnabled(i, n, maxQty), false)
	}
	quote := fmt.Sprintf("Đơn giá dự kiến: %d xu", s.ItemPrice(id))
	if !g.shipping.withdraw && n > 0 && n <= maxQty {
		quote = fmt.Sprintf("Dự kiến: %d × %d = %d xu", n, s.ItemPrice(id), int64(n)*int64(s.ItemPrice(id)))
	}
	if g.shipping.withdraw {
		quote = "Lấy lại vào túi, không nhận xu."
	}
	g.ui.fitLabel(dst, 775, 463, 425, quote, 18, invInk)
	g.ui.fitLabel(dst, 775, 490, 425, "Giao hàng thanh toán lúc bình minh server.", 17, invInk)
	label := "Xác nhận"
	armed := g.shipping.armed
	if g.shipmentBound() {
		armed = g.validMMOShipmentReview()
	}
	if !armed {
		label = "Chọn lại số lượng"
	}
	g.drawShipButton(dst, mmoShipConfirm, label, !locked && armed && n > 0 && n <= maxQty, true)
	msg := g.notice
	if g.commands.busy {
		msg = "Đang chờ server…"
	}
	if g.commands.retry != nil {
		g.ui.fitLabel(dst, 775, 599, 425, "Đang xác minh lệnh cũ…", 17, bark)
	} else {
		g.ui.fitLabel(dst, 775, 599, 425, msg, 17, bark)
	}
}
