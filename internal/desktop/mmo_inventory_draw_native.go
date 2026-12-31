//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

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
	x, y := g.controls.x, g.controls.y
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
