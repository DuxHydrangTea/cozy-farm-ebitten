package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// The silo panel is deliberately independent of the farm, warehouse and pen
// panels. The integration owner routes open/input/draw/interrupt at the same
// priority as the other modal overlays. No transaction is created from Draw.
type riverSiloPanel struct {
	open           bool
	owner          *r.State
	index          int
	foot           r.Cell
	player         world.Vec // modal interaction locks the avatar at its opening position
	focus, pressed int
	ticket         *r.SiloTicket
	message        string
}

const (
	siloClose = iota + 1
	siloDeposit1
	siloDeposit5
	siloDepositMax
	siloWithdraw1
	siloWithdraw5
	siloWithdrawMax
	siloAuto
	siloCancel
	siloConfirm
)

func (p *riverSiloPanel) cancel() {
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
	}
	p.pressed = 0
}

func (g *riverGame) siloPanelValid() bool {
	p := &g.siloPanel
	return p.open && p.owner == g.s && g.s != nil && g.s.Player == p.player && p.index >= 0 && p.index < len(g.s.Objects) &&
		g.s.Objects[p.index].Kind == r.Silo && g.s.Objects[p.index].Foot == p.foot && g.s.SiloView(p.index).Near
}

func (g *riverGame) openSiloPanel(i int) bool {
	if g.s == nil || i < 0 || i >= len(g.s.Objects) || g.s.Objects[i].Kind != r.Silo || !g.s.SiloView(i).Near {
		return false
	}
	g.siloPanel.cancel()
	g.siloPanel = riverSiloPanel{open: true, owner: g.s, index: i, foot: g.s.Objects[i].Foot, player: g.s.Player, focus: siloClose}
	g.velocity = world.Vec{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
	return true
}

func (g *riverGame) closeSiloPanel() {
	g.siloPanel.cancel()
	g.siloPanel = riverSiloPanel{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
}

func (g *riverGame) interruptSiloInput() {
	p := &g.siloPanel
	if !p.open {
		return
	}
	if p.ticket != nil {
		p.message = "Đã hủy xác nhận. Hãy xem lại giao dịch."
	}
	p.cancel()
	p.focus = siloClose
}

func siloButtons(v r.SiloView, pending bool, realtime ...bool) []farmButton {
	a := []farmButton{{siloClose, box{978, 112, 92, 37}, "Đóng", true}}
	if pending {
		return append(a,
			farmButton{siloCancel, box{694, 490, 170, 44}, "Hủy", true},
			farmButton{siloConfirm, box{878, 490, 181, 44}, "Xác nhận", true})
	}
	labels := []string{"1", "5", "Tối đa"}
	for i, label := range labels {
		q := []int{1, 5, v.DepositMax}[i]
		a = append(a, farmButton{siloDeposit1 + i, box{694 + i*124, 241, 116, 43}, label, v.Near && q > 0 && q <= v.DepositMax})
	}
	for i, label := range labels {
		q := []int{1, 5, v.WithdrawMax}[i]
		a = append(a, farmButton{siloWithdraw1 + i, box{694 + i*124, 334, 116, 43}, label, v.Near && q > 0 && q <= v.WithdrawMax})
	}
	label := "Bật tự cấp lúc 06:00"
	if len(realtime) > 0 && realtime[0] {
		label = "Bật tự cấp trước mẻ chuồng"
	}
	if v.Auto {
		label = "Tắt tự cấp"
	}
	return append(a, farmButton{siloAuto, box{694, 426, 364, 43}, label, v.Near})
}

func (g *riverGame) siloActionFeedback(q r.SiloQuote) string {
	switch q.Reason {
	case r.SiloActionFar:
		return "Đến đúng điểm phục vụ của silo."
	case r.SiloActionCapacity:
		return "Silo không còn đủ sức chứa."
	case r.SiloActionBag:
		return "Túi thiếu cám hoặc không đủ chỗ."
	case r.SiloActionReserve:
		return "Silo thiếu số cám đã chọn."
	case r.SiloActionCounterLimit:
		return "Không thể ghi thêm giao dịch."
	default:
		return "Giao dịch không còn hợp lệ; xem lại dự trữ."
	}
}

func siloTicketCaption(q r.SiloQuote, realtime ...bool) string {
	switch q.Action {
	case r.SiloDeposit:
		return fmt.Sprintf("Gửi %d cám · Kho chung %d -> %d", q.Quantity, q.Reserve, q.Reserve+q.Quantity)
	case r.SiloWithdraw:
		return fmt.Sprintf("Rút %d cám · Kho chung %d -> %d", q.Quantity, q.Reserve, q.Reserve-q.Quantity)
	case r.SiloToggleAuto:
		if q.NewAuto {
			if len(realtime) > 0 && realtime[0] {
				return "Bật tự cấp cám trước mẻ chuồng"
			}
			return "Bật tự cấp cám từ silo vào 06:00"
		}
		return "Tắt tự cấp cám từ silo"
	}
	return ""
}

func (g *riverGame) activateSilo(id int) {
	p := &g.siloPanel
	if !g.siloPanelValid() {
		g.closeSiloPanel()
		return
	}
	if id == siloClose {
		g.closeSiloPanel()
		return
	}
	v := g.s.SiloView(p.index)
	enabled := false
	for _, b := range siloButtons(v, p.ticket != nil, g.riverRealClockActive()) {
		if b.id == id && b.enabled {
			enabled = true
			break
		}
	}
	if !enabled {
		return
	}
	p.pressed = 0
	p.focus = id
	p.message = ""
	if p.ticket != nil {
		if id == siloCancel {
			p.cancel()
			p.focus = siloClose
			p.message = "Đã hủy. Không chuyển cám."
			return
		}
		if id != siloConfirm {
			return
		}
		ticket := p.ticket
		p.ticket = nil
		q, err := g.s.CommitSiloAction(ticket)
		if err != nil {
			p.message = "Giao dịch đã hết hiệu lực; chưa chuyển cám."
		} else {
			p.message = "Đã xác nhận. " + siloTicketCaption(q)
		}
		p.focus = siloClose
		return
	}
	var action r.SiloAction
	var quantity int
	switch id {
	case siloDeposit1, siloDeposit5, siloDepositMax:
		action = r.SiloDeposit
		quantity = []int{1, 5, v.DepositMax}[id-siloDeposit1]
	case siloWithdraw1, siloWithdraw5, siloWithdrawMax:
		action = r.SiloWithdraw
		quantity = []int{1, 5, v.WithdrawMax}[id-siloWithdraw1]
	case siloAuto:
		action = r.SiloToggleAuto
	default:
		return
	}
	ticket, err := g.s.BeginSiloAction(p.index, action, quantity)
	if err != nil {
		p.message = g.siloActionFeedback(g.s.QuoteSiloAction(p.index, action, quantity))
		return
	}
	p.ticket = ticket
	p.focus = siloCancel // explicit safe default
	p.message = siloTicketCaption(ticket.Quote()) + " · Chưa thực hiện."
}

func (g *riverGame) siloHit(x, y int) int {
	if !g.siloPanelValid() {
		return 0
	}
	for _, b := range siloButtons(g.s.SiloView(g.siloPanel.index), g.siloPanel.ticket != nil, g.riverRealClockActive()) {
		if b.enabled && b.b.contains(x, y) {
			return b.id
		}
	}
	return 0
}

func (g *riverGame) siloNavigate(dx, dy int) {
	p := &g.siloPanel
	buttons := siloButtons(g.s.SiloView(p.index), p.ticket != nil, g.riverRealClockActive())
	p.pressed = 0
	var a farmButton
	for _, b := range buttons {
		if b.id == p.focus && b.enabled {
			a = b
			break
		}
	}
	if a.id == 0 {
		p.focus = siloClose
		return
	}
	best := math.Inf(1)
	id := p.focus
	for _, b := range buttons {
		if !b.enabled || b.id == a.id {
			continue
		}
		x := float64(b.b.x + b.b.w/2 - a.b.x - a.b.w/2)
		y := float64(b.b.y + b.b.h/2 - a.b.y - a.b.h/2)
		along := x*float64(dx) + y*float64(dy)
		if along <= 0 {
			continue
		}
		across := math.Abs(x*float64(dy) - y*float64(dx))
		score := along + across*3
		if score < best {
			best = score
			id = b.id
		}
	}
	p.focus = id
}

func (g *riverGame) updateSiloPanel() {
	p := &g.siloPanel
	if !g.siloPanelValid() {
		g.closeSiloPanel()
		return
	}
	g.velocity = world.Vec{}
	if !e.IsFocused() {
		g.interruptSiloInput()
		return
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.ticket != nil {
			g.activateSilo(siloCancel)
		} else {
			g.closeSiloPanel()
		}
		return
	}
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0},
		{e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0},
		{e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1},
		{e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if key(d.k) || farmPadTap(d.b) {
			g.siloNavigate(d.dx, d.dy)
			return
		}
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.activateSilo(p.focus)
		return
	}
	x, y := e.CursorPosition()
	hit := g.siloHit(x, y)
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		p.pressed = hit
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		prev := p.pressed
		p.pressed = 0
		if prev != 0 && prev == hit {
			g.activateSilo(hit)
		}
	}
}

func siloDaysLine(v r.SiloView) string {
	if v.CoveredHerd == 0 {
		return "Không có đàn trong tổng vùng phủ."
	}
	return fmt.Sprintf("Ước tính: %d ngày cho %d con", v.Reserve/v.CoveredHerd, v.CoveredHerd)
}

func (g *riverGame) drawSiloPanel(dst *e.Image) {
	p := &g.siloPanel
	if !p.open || !g.siloPanelValid() {
		return
	}
	v := g.s.SiloView(p.index)
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{23, 36, 32, 168})
	fill(dst, 180, 94, 920, 532, farmCream)
	border(dst, 180, 94, 920, 532, 3, farmLine)
	fill(dst, 180, 94, 920, 66, farmGreen)
	u.label(dst, 209, 105, "Silo · Dự trữ thức ăn", 30, farmCream)
	fill(dst, 208, 185, 458, 350, invField)
	fill(dst, 680, 185, 398, 350, invLight)
	border(dst, 208, 185, 458, 350, 1, farmLine)
	border(dst, 680, 185, 398, 350, 1, farmLine)
	g.farmIcon(dst, r.RationItem, 245, 223)
	u.fitLabel(dst, 265, 204, 376, fmt.Sprintf("Cám dự trữ chung: %d/%d", v.Reserve, v.Capacity), 24, bark)
	ratio := 0.0
	if v.Capacity > 0 {
		ratio = float64(v.Reserve) / float64(v.Capacity)
	}
	fill(dst, 226, 249, 416, 13, farmLine)
	fill(dst, 226, 249, 416*ratio, 13, farmGreen)
	u.fitLabel(dst, 226, 278, 420, fmt.Sprintf("Trong túi: %d cám · %d silo đã đặt", v.Bag, v.Placed), 20, bark)
	u.fitLabel(dst, 226, 312, 420, fmt.Sprintf("Tổng vùng phủ các silo: %d chuồng · %d con", v.CoveredPens, v.CoveredHerd), 20, bark)
	days := siloDaysLine(v)
	if g.riverRealClockActive() && v.CoveredHerd > 0 {
		days = fmt.Sprintf("Ước tính: %d lượt cho %d con", v.Reserve/v.CoveredHerd, v.CoveredHerd)
	}
	u.fitLabel(dst, 226, 344, 420, days, 18, farmMuted)
	u.fitLabel(dst, 226, 373, 420, "Kho chung; chưa tính cám trong máng.", 16, farmMuted)
	label := "Tự cấp chung: TẮT"
	if v.Auto {
		label = "Tự cấp chung: BẬT"
	}
	u.label(dst, 226, 409, label, 20, farmGreen)
	next := fmt.Sprintf("06:00 cần thêm %d · Silo cấp %d", v.CoveredNeed, v.NextDelivery)
	if g.riverRealClockActive() {
		next = "Chưa có mẻ trong vùng phủ"
		if v.Minute > 0 {
			next = fmt.Sprintf("Sau %s · cần %d · cấp %d", realtimeDuration(v.Minute-g.s.Minutes), v.CoveredNeed, v.NextDelivery)
		}
	}
	u.fitLabel(dst, 226, 439, 420, next, 19, bark)
	u.fitLabel(dst, 226, 466, 420, fmt.Sprintf("Còn thiếu %d khẩu phần", v.Unmet), 19, clay)
	u.fitLabel(dst, 226, 498, 420, "Mỗi silo phủ 24 ô từ cửa đến cửa chuồng.", 16, farmMuted)
	u.label(dst, 694, 202, "Gửi từ túi", 22, bark)
	u.label(dst, 694, 296, "Rút vào túi", 22, bark)
	u.fitLabel(dst, 694, 385, 364, fmt.Sprintf("Gửi được %d · Rút được %d", v.DepositMax, v.WithdrawMax), 18, farmMuted)
	if p.ticket != nil {
		u.fitLabel(dst, 694, 443, 364, siloTicketCaption(p.ticket.Quote(), g.riverRealClockActive()), 17, bark)
	}
	mx, my := e.CursorPosition()
	for _, b := range siloButtons(v, p.ticket != nil, g.riverRealClockActive()) {
		box := b.b
		x, y, w, h := float64(box.x), float64(box.y), float64(box.w), float64(box.h)
		bg, fg := farmCream, bark
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		if b.id == siloConfirm && b.enabled {
			bg, fg = farmGreen, farmCream
		}
		if b.enabled && (p.focus == b.id || box.contains(mx, my)) {
			border(dst, x-2, y-2, w+4, h+4, 2, maize)
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		u.center(dst, x+w/2, y+9, b.label, 18, fg)
	}
	fill(dst, 208, 550, 870, 43, invGreen)
	msg := p.message
	if msg == "" {
		msg = "Cám silo riêng · Không tự mua hoặc lấy cám từ túi/kho."
	}
	u.fitLabel(dst, 221, 560, 844, msg, 18, white)
	u.fitLabel(dst, 211, 604, 865, "Mũi tên / D-pad: chọn · Enter / A: dùng · Esc / B: hủy hoặc đóng", 16, farmMuted)
}
