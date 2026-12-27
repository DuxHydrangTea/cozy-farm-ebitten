package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverHiveBuild struct {
	owner        *r.State
	moving       r.HiveView
	ticket       *r.HiveTicket
	request      r.HiveActionRequest
	frame        int
	quote        r.HiveQuote
	previewKey   hivePreviewKey
	previewValid bool
}
type hivePreviewKey struct {
	req                         r.HiveActionRequest
	minute, stock, count, coins int
	player                      world.Vec
}

func (g *riverGame) hiveBuildActive() bool {
	b := &g.hiveBuild
	return g.build && !g.forestryBuild.active && (g.kind == r.Hive || b.owner != nil)
}
func (g *riverGame) cancelHiveBuild() bool {
	b := &g.hiveBuild
	active := b.ticket != nil || b.moving.ID != 0 || b.owner != nil
	if b.ticket != nil {
		b.ticket.Cancel()
	}
	g.hiveBuild = riverHiveBuild{}
	if active {
		g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
		g.mouseWorld = false
		g.disarmRiverMouseAcquire()
	}
	return active
}
func (g *riverGame) settleHiveBuild(focused bool) {
	if !focused || g.s == nil || !g.hiveBuildActive() || g.s.InTown() || g.s.InInterior() || g.help || g.inv.open || g.mapOpen || g.cropPicker || g.cropReview != nil || g.farmPanel.open || g.siloPanel.open || g.warehousePanel.open || g.hivePanel.open || g.saveExit.open || g.hiveBuild.owner != nil && g.hiveBuild.owner != g.s {
		g.cancelHiveBuild()
	}
}
func (g *riverGame) hiveBuildQuote(req r.HiveActionRequest) {
	b := &g.hiveBuild
	b.previewValid = false
	if b.ticket != nil && b.request == req {
		if b.frame == g.frame {
			return
		}
		t := b.ticket
		b.ticket = nil
		out, err := g.s.CommitHiveAction(t)
		if err != nil {
			g.say("Giao dịch đã đổi · Xem lại xác nhận")
			return
		}
		b.moving = r.HiveView{}
		g.route = g.s.VisitorRoute()
		g.say(fmt.Sprintf("Đã thực hiện · Kho tổ ong: %d · Xu: %d", out.Quote.StockAfter, out.Quote.CoinsAfter))
		return
	}
	if b.ticket != nil {
		b.ticket.Cancel()
		b.ticket = nil
	}
	q, err := g.s.QuoteHiveAction(req)
	if err != nil {
		g.say(q.Reason)
		return
	}
	t, err := g.s.BeginHiveAction(req)
	if err != nil {
		g.say("Không thể xác nhận")
		return
	}
	b.ticket, b.request, b.frame = t, req, g.frame
	g.say(hiveQuoteCaption(t.Quote()) + " · Chưa thực hiện.")
}
func hiveQuoteCaption(q r.HiveQuote) string {
	switch q.Request.Action {
	case r.HiveBuy:
		return fmt.Sprintf("Mua 1 tổ ong · Xu %d > %d · Kho %d > %d", q.CoinsBefore, q.CoinsAfter, q.StockBefore, q.StockAfter)
	case r.HivePlace:
		return fmt.Sprintf("Đặt tổ ong · Kho %d > %d", q.StockBefore, q.StockAfter)
	case r.HiveMove:
		return fmt.Sprintf("Di dời tổ ong cấp %d · Giữ %d mật", q.Hive.Level, q.Hive.Honey)
	case r.HiveReturn:
		return fmt.Sprintf("Thu hồi tổ ong · Kho %d > %d · Không hoàn xu", q.StockBefore, q.StockAfter)
	case r.HiveCollect:
		return fmt.Sprintf("Thu mật · Tổ %d > %d · Túi %d > %d", q.HoneyBefore, q.HoneyAfter, q.BagBefore, q.BagAfter)
	case r.HiveUpgrade:
		return fmt.Sprintf("Cấp %d > %d · Xu %d > %d", q.LevelBefore, q.LevelAfter, q.CoinsBefore, q.CoinsAfter)
	}
	return ""
}
func (g *riverGame) hiveBuildPreview(req r.HiveActionRequest) r.HiveQuote {
	b := &g.hiveBuild
	key := hivePreviewKey{req, g.s.Minutes, g.s.HiveStock(), len(g.s.Objects), g.s.Coins, g.s.Player}
	if !b.previewValid || b.previewKey != key {
		b.quote, _ = g.s.QuoteHiveAction(req)
		b.previewKey, b.previewValid = key, true
	}
	return b.quote
}
func (g *riverGame) hiveConstruction(in riverInput) bool {
	if g.forestryBuild.active || g.moving >= 0 {
		return false
	}
	b := &g.hiveBuild
	view, hit := g.s.HiveViewAt(g.aim)
	if !g.hiveBuildActive() && !(hit && (in.move || in.remove)) {
		return false
	}
	g.kind = r.Hive
	b.owner = g.s
	if b.ticket != nil {
		target := b.request.ToCell
		if b.request.Action == r.HiveReturn {
			target = b.request.FromCell
		}
		if (b.request.Action != r.HiveBuy && target != g.aim && (g.pointer || in.use || in.remove || in.move)) || in.dx != 0 || in.dy != 0 || g.frame-b.frame > 300 {
			b.ticket.Cancel()
			b.ticket = nil
		}
	}
	switch {
	case in.buy:
		b.moving = r.HiveView{}
		g.hiveBuildQuote(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
	case in.craft:
		if b.ticket != nil {
			b.ticket.Cancel()
			b.ticket = nil
		}
		g.say("Tổ ong mua bằng xu · Không chế tạo")
	case in.move:
		if b.ticket != nil {
			b.ticket.Cancel()
			b.ticket = nil
		}
		if hit {
			b.moving = view
			g.say("Chọn vị trí mới · Xác nhận hai lần")
		} else {
			g.say("Chọn đúng tổ ong đã đặt")
		}
	case in.remove:
		b.moving = r.HiveView{}
		if hit {
			g.hiveBuildQuote(r.HiveActionRequest{Action: r.HiveReturn, HiveID: view.ID, FromCell: view.Cell})
		} else {
			if b.ticket != nil {
				b.ticket.Cancel()
				b.ticket = nil
			}
			g.say("Chọn tổ ong cấp 1, không có mật")
		}
	case in.use:
		req := r.HiveActionRequest{Action: r.HivePlace, ToCell: g.aim}
		if b.moving.ID != 0 {
			req.Action, req.HiveID, req.FromCell = r.HiveMove, b.moving.ID, b.moving.Cell
		}
		g.hiveBuildQuote(req)
	}
	req := r.HiveActionRequest{Action: r.HivePlace, ToCell: g.aim}
	if b.moving.ID != 0 {
		req.Action, req.HiveID, req.FromCell = r.HiveMove, b.moving.ID, b.moving.Cell
	}
	q := g.hiveBuildPreview(req)
	g.problem = q.Reason
	if q.Ready {
		g.problem = ""
	}
	g.preview = r.Object{Kind: r.Hive, Foot: g.aim}
	return true
}
func (g *riverGame) hiveDockText() string {
	if b := &g.hiveBuild; b.ticket != nil {
		return hiveQuoteCaption(b.ticket.Quote()) + " · Lặp lại thao tác để xác nhận"
	}
	if g.hiveBuild.moving.ID != 0 {
		return "Di dời · Chọn vị trí mới · Xác nhận hai lần"
	}
	if g.problem != "" {
		return g.problem
	}
	return "Đặt tổ ong · Xác nhận hai lần"
}
func hiveStockText(s *r.State, k r.Kind) string {
	if k == r.Hive {
		return fmt.Sprint(s.HiveStock())
	}
	return fmt.Sprint(s.Stock[k])
}

type riverHivePanel struct {
	open           bool
	owner          *r.State
	id             uint64
	cell           r.Cell
	player         world.Vec
	focus, pressed int
	ticket         *r.HiveTicket
	message        string
}

const (
	hiveClose = iota + 1
	hiveCollect
	hiveUpgrade
	hiveCancel
	hiveConfirm
)

func (g *riverGame) hiveAtDoor(v r.HiveView) bool {
	return g.s != nil && g.s.HiveAtDoor(v.ID)
}
func (g *riverGame) aimedHive() int {
	if g.s == nil || !g.aim.Valid() {
		return -1
	}
	if i := g.s.Index(g.aim); i >= 0 && g.s.Objects[i].Kind == r.Hive && g.s.Objects[i].Foot == g.aim {
		return i
	}
	if i := g.s.Index(g.aim.Add(-1, 0)); i >= 0 && g.s.Objects[i].Kind == r.Hive && g.s.Objects[i].Door() == g.aim {
		return i
	}
	return -1
}
func (g *riverGame) openHivePanel(i int) bool {
	if g.s == nil || i < 0 || i >= len(g.s.Objects) || g.s.Objects[i].Kind != r.Hive {
		return false
	}
	view, ok := g.s.HiveViewAt(g.s.Objects[i].Foot)
	if !ok || !g.hiveAtDoor(view) {
		return false
	}
	g.closeHivePanel()
	g.cancelHiveBuild()
	g.hivePanel = riverHivePanel{open: true, owner: g.s, id: view.ID, cell: view.Cell, player: g.s.Player, focus: hiveClose}
	g.velocity = world.Vec{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
	return true
}
func (g *riverGame) hivePanelView() (r.HiveView, bool) {
	p := &g.hivePanel
	if !p.open || g.s == nil || p.owner != g.s || p.player != g.s.Player {
		return r.HiveView{}, false
	}
	v, ok := g.s.HiveView(p.id)
	return v, ok && v.Cell == p.cell && g.hiveAtDoor(v)
}
func (g *riverGame) closeHivePanel() {
	g.interruptHivePanel()
	g.hivePanel = riverHivePanel{}
}
func (g *riverGame) interruptHivePanel() {
	p := &g.hivePanel
	if !p.open {
		return
	}
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
		p.message = "Đã hủy xác nhận"
	}
	p.pressed = 0
	p.focus = hiveClose
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
}
func (g *riverGame) hivePanelButtons(v r.HiveView) []farmButton {
	a := []farmButton{{hiveClose, box{978, 112, 92, 37}, "Đóng", true}}
	if g.hivePanel.ticket != nil {
		return append(a, farmButton{hiveCancel, box{700, 475, 170, 44}, "Hủy", true}, farmButton{hiveConfirm, box{882, 475, 174, 44}, "Xác nhận", true})
	}
	label := fmt.Sprintf("Nâng cấp · %d xu", g.s.CoinScale(r.HiveUpgradePrice(v.Level)))
	if v.Level >= 3 {
		label = "Đã tối đa"
	}
	return append(a, farmButton{hiveCollect, box{700, 280, 356, 48}, "Thu toàn bộ mật", v.Honey > 0}, farmButton{hiveUpgrade, box{700, 370, 356, 48}, label, v.Level < 3})
}
func (g *riverGame) activateHivePanel(id int) {
	p := &g.hivePanel
	v, ok := g.hivePanelView()
	if !ok {
		g.closeHivePanel()
		return
	}
	if id == hiveClose {
		g.closeHivePanel()
		return
	}
	enabled := false
	for _, b := range g.hivePanelButtons(v) {
		if b.id == id && b.enabled {
			enabled = true
		}
	}
	if !enabled {
		return
	}
	p.pressed = 0
	if p.ticket != nil {
		if id == hiveCancel {
			g.interruptHivePanel()
			return
		}
		if id != hiveConfirm {
			return
		}
		t := p.ticket
		p.ticket = nil
		result, err := g.s.CommitHiveAction(t)
		if err != nil {
			p.message = "Giao dịch đã đổi · Chưa thực hiện"
		} else {
			p.message = "Đã thực hiện · " + hiveQuoteCaption(result.Quote)
		}
		p.focus = hiveClose
		return
	}
	action := r.HiveCollect
	if id == hiveUpgrade {
		action = r.HiveUpgrade
	}
	req := r.HiveActionRequest{Action: action, HiveID: v.ID, FromCell: v.Cell}
	q, err := g.s.QuoteHiveAction(req)
	if err != nil {
		p.message = q.Reason
		return
	}
	p.ticket, err = g.s.BeginHiveAction(req)
	if err != nil {
		p.message = "Không thể xác nhận"
		return
	}
	p.focus = hiveCancel
	p.message = hiveQuoteCaption(q) + " · Chưa thực hiện"
}
func (g *riverGame) hivePanelHit(x, y int) int {
	v, ok := g.hivePanelView()
	if !ok {
		return 0
	}
	for _, b := range g.hivePanelButtons(v) {
		if b.enabled && b.b.contains(x, y) {
			return b.id
		}
	}
	return 0
}
func (g *riverGame) hivePanelNavigate(dx, dy int) {
	v, ok := g.hivePanelView()
	if !ok {
		return
	}
	p := &g.hivePanel
	p.pressed = 0
	buttons := g.hivePanelButtons(v)
	var a farmButton
	for _, b := range buttons {
		if b.id == p.focus && b.enabled {
			a = b
			break
		}
	}
	if a.id == 0 {
		p.focus = hiveClose
		return
	}
	best := math.Inf(1)
	id := p.focus
	for _, b := range buttons {
		if !b.enabled || b.id == a.id {
			continue
		}
		x, y := float64(b.b.x+b.b.w/2-a.b.x-a.b.w/2), float64(b.b.y+b.b.h/2-a.b.y-a.b.h/2)
		along := x*float64(dx) + y*float64(dy)
		if along <= 0 {
			continue
		}
		score := along + 3*math.Abs(x*float64(dy)-y*float64(dx))
		if score < best {
			best, id = score, b.id
		}
	}
	p.focus = id
}
func (g *riverGame) hivePanelPointer(x, y int, press, release bool) {
	p := &g.hivePanel
	hit := g.hivePanelHit(x, y)
	if press {
		p.pressed = hit
		return
	}
	if release {
		prev := p.pressed
		p.pressed = 0
		if prev != 0 && prev == hit {
			g.activateHivePanel(hit)
		}
	}
}
func (g *riverGame) updateHivePanel() {
	p := &g.hivePanel
	if _, ok := g.hivePanelView(); !ok {
		g.closeHivePanel()
		return
	}
	g.velocity = world.Vec{}
	if !e.IsFocused() {
		g.interruptHivePanel()
		return
	}
	tap := inpututil.IsKeyJustPressed
	for _, key := range []e.Key{e.Key1, e.Key2, e.Key3, e.Key4, e.Key5, e.Key6, e.Key7, e.Key8, e.KeyB, e.KeyI, e.KeyF1, e.KeyF2, e.KeyF4} {
		if tap(key) {
			g.closeHivePanel()
			return
		}
	}
	if tap(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.ticket != nil {
			g.activateHivePanel(hiveCancel)
		} else {
			g.closeHivePanel()
		}
		return
	}
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0},
		{e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if tap(d.k) || farmPadTap(d.b) {
			g.hivePanelNavigate(d.dx, d.dy)
			return
		}
	}
	if tap(e.KeyEnter) || tap(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.activateHivePanel(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.hivePanelPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}
func hiveLevelLegend(s *r.State, level int) string {
	return fmt.Sprintf("Cấp %d: %d ong / %d mật", level, r.HiveBees(level), s.HiveCapacity(level))
}

func (g *riverGame) drawHivePanel(dst *e.Image) {
	v, ok := g.hivePanelView()
	if !ok {
		return
	}
	p, u := &g.hivePanel, g.ui
	fill(dst, 0, 0, 1280, 720, rgb{23, 36, 32, 168})
	fill(dst, 180, 94, 920, 532, farmCream)
	border(dst, 180, 94, 920, 532, 3, farmLine)
	fill(dst, 180, 94, 920, 66, farmGreen)
	u.label(dst, 209, 105, "Tổ ong · Thu mật", 30, farmCream)
	fill(dst, 208, 185, 458, 350, invField)
	fill(dst, 680, 185, 398, 350, invLight)
	border(dst, 208, 185, 458, 350, 1, farmLine)
	border(dst, 680, 185, 398, 350, 1, farmLine)
	if im := g.art["hive"]; im != nil {
		var op e.DrawImageOptions
		op.Filter = e.FilterNearest
		op.GeoM.Scale(4, 4)
		op.GeoM.Translate(230, 208)
		dst.DrawImage(im, &op)
	}
	u.fitLabel(dst, 310, 205, 332, fmt.Sprintf("Cấp %d · %d ong", v.Level, v.Bees), 24, bark)
	g.farmIcon(dst, r.HoneyItem, 310, 246)
	u.fitLabel(dst, 355, 243, 287, fmt.Sprintf("Mật: %d/%d", v.Honey, v.Capacity), 22, bark)
	ratio := 0.0
	if v.Capacity > 0 {
		ratio = min(1, float64(v.Honey)/float64(v.Capacity))
	}
	fill(dst, 226, 293, 416, 16, farmLine)
	fill(dst, 226, 293, 416*ratio, 16, farmGreen)
	next := "Đã đầy mật · Thu mật để tiếp tục"
	if v.Honey < v.Capacity {
		remaining := max(0, v.NextReadyMinute-g.s.Minutes)
		next = fmt.Sprintf("Mẻ tiếp theo: ngày %d %02d:%02d · Còn %d phút", v.NextReadyMinute/r.Day+1, v.NextReadyMinute%r.Day/60, v.NextReadyMinute%60, remaining)
		if g.riverRealClockActive() {
			next = "Mẻ tiếp theo còn " + realtimeDuration(remaining) + " · giờ thực"
		}
	}
	u.fitLabel(dst, 226, 325, 416, next, 18, bark)
	cycle := r.Day
	if g.riverRealClockActive() {
		cycle = max(1, g.s.HiveCycleMinutes())
	}
	progress := 1 - float64(max(0, v.NextReadyMinute-g.s.Minutes))/float64(cycle)
	if v.Honey < v.Capacity {
		fill(dst, 226, 352, 416, 8, farmLine)
		fill(dst, 226, 352, 416*max(0, min(1, progress)), 8, maize)
	}
	u.fitLabel(dst, 226, 371, 416, fmt.Sprintf("Mật bán %d xu / lọ · Hải hoặc giỏ giao hàng", g.s.ItemPrice(r.HoneyItem)), 18, bark)
	u.fitLabel(dst, 226, 410, 416, hiveLevelLegend(g.s, 1), 18, farmMuted)
	u.fitLabel(dst, 226, 438, 416, hiveLevelLegend(g.s, 2), 18, farmMuted)
	u.fitLabel(dst, 226, 466, 416, hiveLevelLegend(g.s, 3), 18, farmMuted)
	u.label(dst, 700, 206, "Thu hoạch và nâng cấp", 22, bark)
	u.fitLabel(dst, 700, 240, 356, "Mỗi thao tác cần xác nhận.", 18, farmMuted)
	if p.ticket != nil {
		u.fitLabel(dst, 700, 432, 356, hiveQuoteCaption(p.ticket.Quote()), 16, bark)
	}
	mx, my := e.CursorPosition()
	for _, b := range g.hivePanelButtons(v) {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := farmCream, bark
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		if b.id == hiveConfirm && b.enabled {
			bg, fg = farmGreen, farmCream
		}
		if b.enabled && (p.focus == b.id || b.b.contains(mx, my)) {
			border(dst, x-2, y-2, w+4, h+4, 2, maize)
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		u.center(dst, x+w/2, y+9, b.label, 18, fg)
	}
	fill(dst, 208, 550, 870, 43, invGreen)
	msg := p.message
	if msg == "" {
		msg = "Chọn thao tác · Kiểm tra lượng mật và túi trước khi xác nhận."
	}
	u.fitLabel(dst, 221, 560, 844, msg, 18, white)
	u.fitLabel(dst, 211, 604, 865, "Mũi tên / D-pad: chọn · Enter / A: dùng · Esc / B: hủy hoặc đóng", 16, farmMuted)
}
