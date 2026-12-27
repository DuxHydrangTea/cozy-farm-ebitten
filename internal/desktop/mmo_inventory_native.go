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
}

var mmoInventoryBox = box{1038, 18, 190, 38}
var mmoShipClose = box{1085, 106, 118, 40}
var mmoShipPrevious = box{96, 603, 132, 42}
var mmoShipNext = box{599, 603, 132, 42}
var mmoShipSend = box{771, 300, 210, 43}
var mmoShipTake = box{990, 300, 210, 43}
var mmoShipConfirm = box{771, 536, 429, 48}
var mmoShipRetry = box{771, 592, 429, 43}
var mmoShipPresets = [6]box{{771, 412, 58, 42}, {837, 412, 58, 42}, {903, 412, 58, 42}, {969, 412, 58, 42}, {1035, 412, 58, 42}, {1101, 412, 99, 42}}

const mmoShipPageSize = 12

func mmoShipRow(n int) box { return box{96 + (n%2)*320, 178 + (n/2)*68, 310, 60} }

func (g *mmoShell) shipItems() []r.FarmItem {
	if g.preview == nil {
		return nil
	}
	return g.preview.farmPouch() // read-only list shared with F2 offline ledger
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
func (g *mmoShell) confirmMMOShipment() {
	if !g.shipping.open || !g.shipping.armed || !g.commandAvailable() || g.shipLocked() || g.shipping.count <= 0 || g.shipping.count > g.shipMax() {
		return
	}
	kind := protocol.CommandShip
	if g.shipping.withdraw {
		kind = protocol.CommandWithdrawShip
	}
	q, err := client.NewShipmentCommand(g.loaded.Farm.Revision, kind, int(g.shipping.item), g.shipping.count)
	if err != nil {
		g.notice = "Số lượng hoặc vật phẩm không hợp lệ."
		return
	}
	g.sendFarmCommand(q)
	if g.pending != nil {
		// A second deliberate selection is required after each submitted
		// transfer; held/double clicks cannot mint a fresh UUID after ACK.
		g.shipping.armed = false
	}
}
func (g *mmoShell) updateMMOShipping(x, y int, click, esc bool) bool {
	if g.inputFocusBlocked {
		return g.shipping.open
	}
	_, inventoryAPI := g.api.(client.CommandAPI)
	if !inventoryAPI || !g.commandAvailable() {
		g.shipping = mmoShippingUI{}
		return false
	}
	toggle := inpututil.IsKeyJustPressed(e.KeyF2)
	if !g.shipping.open {
		if toggle || click && mmoInventoryBox.contains(x, y) {
			g.openMMOShipping()
			return true
		}
		return false
	}
	if toggle || esc || click && mmoShipClose.contains(x, y) {
		g.shipping.open = false
		g.shipping.work = mmoFarmWorkUI{}
		return true
	}
	if g.commands.retry != nil {
		g.shipping.work = mmoFarmWorkUI{}
		if click && mmoShipRetry.contains(x, y) {
			g.reconnect()
		}
		return true
	}
	if (click && mmoShipWorkBox.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyTab)) && g.loaded.Farm.ModeCommandsBound {
		g.shipping.armed = false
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
		g.shipping.armed = true
		g.notice = ""
	case mmoShipTake.contains(x, y):
		g.shipping.withdraw = true
		g.shipping.count = 1
		g.shipping.armed = true
		g.notice = ""
	case mmoShipConfirm.contains(x, y):
		g.confirmMMOShipment()
	default:
		for i := 0; i < mmoShipPageSize; i++ {
			at := g.shipping.page*mmoShipPageSize + i
			if at < len(items) && mmoShipRow(i).contains(x, y) {
				g.shipping.item = items[at]
				g.shipping.count = 1
				g.shipping.armed = true
				g.notice = ""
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
			g.shipping.armed = true
			g.notice = ""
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
	c := track
	if active {
		c = maize
	}
	if !enabled {
		c = rgb{138, 131, 111, 255}
	}
	mmoRect(dst, b, c)
	mmoBorder(dst, b, ink)
	g.ui.center(dst, float64(b.x+b.w/2), float64(b.y+10), label, 18, ink)
}
func (g *mmoShell) drawMMOShipping(dst *e.Image) {
	_, inventoryAPI := g.api.(client.CommandAPI)
	if !inventoryAPI || !g.commandAvailable() {
		return
	}
	g.drawShipButton(dst, mmoInventoryBox, "F2 · Túi", true, g.shipping.open)
	if !g.shipping.open {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{10, 24, 18, 185})
	bevel(dst, 76, 92, 1160, 573, paper)
	fill(dst, 88, 104, 1136, 54, farmGreen)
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
			mmoRect(dst, b, invField)
			continue
		}
		id := items[at]
		c := invField
		if id == g.shipping.item {
			c = farmAmber
		}
		mmoRect(dst, b, c)
		mmoBorder(dst, b, farmLine)
		g.preview.farmIcon(dst, id, float64(b.x+27), float64(b.y+30))
		g.ui.fitLabel(dst, float64(b.x+56), float64(b.y+5), 244, id.Name(), 19, bark)
		g.ui.fitLabel(dst, float64(b.x+56), float64(b.y+32), 244, fmt.Sprintf("Túi %d  ·  Giỏ %d", s.BagQty(id), s.ShipQty(id)), 16, invInk)
	}
	g.drawShipButton(dst, mmoShipPrevious, "Trang trước", page > 0, false)
	g.drawShipButton(dst, mmoShipNext, "Trang sau", page+1 < pages, false)
	g.ui.center(dst, 414, 611, fmt.Sprintf("%d / %d", page+1, pages), 20, bark)
	fill(dst, 754, 178, 464, 462, invField)
	border(dst, 754, 178, 464, 462, 1, farmLine)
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
	if !g.shipping.armed {
		label = "Chọn lại số lượng"
	}
	g.drawShipButton(dst, mmoShipConfirm, label, !locked && g.shipping.armed && n > 0 && n <= maxQty, true)
	msg := g.notice
	if g.commands.busy {
		msg = "Đang chờ server…"
	}
	if g.commands.retry != nil {
		g.drawShipButton(dst, mmoShipRetry, "Gửi lại đúng lệnh", true, true)
	} else {
		g.ui.fitLabel(dst, 775, 599, 425, msg, 17, bark)
	}
}
