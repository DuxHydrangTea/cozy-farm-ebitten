package desktop

import (
	"fmt"
	"slices"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Separate modal so legacy LocalOrder, shipping and station actions keep
// their own focus/quotes. All mutations run on input edges, not Draw.
type riverResidentOrdersUI struct {
	open                 bool
	selected             string
	focus, pressed, page int
	pressOffer           string
	pressReview          bool
	review               *r.ResidentOrderDelivery
	message              string
	feel                 residentOrderFeel
}

const (
	roClose   = 1
	roCard    = 10
	roPin     = 20
	roRoute   = 21
	roDeliver = 22
	roPrev    = 23
	roNext    = 24
	roCancel  = 30
	roConfirm = 31
)
const roLinesPerPage = 4

var residentTownButton = box{748, 24, 220, 49}

// Keep the ingredient rows, pagination and feedback in separate rails.
// The logical 1280x720 layout is scaled by the existing River viewport.
var (
	residentDetailsArea = box{547, 211, 560, 275}
	residentStatusArea  = box{547, 492, 560, 42}
	residentPagePrevBox = box{555, 461, 132, 24}
	residentPageNextBox = box{964, 461, 132, 24}
)

func residentOrderLineBox(row int) box { return box{558, 278 + row*46, 538, 41} }
func residentOrderLineStatus(fulfilled bool, have, need int) (string, rgb) {
	if fulfilled {
		return fmt.Sprintf("Đã giao %d/%d", need, need), farmGreen
	}
	ink := clay
	if have >= need {
		ink = farmGreen
	}
	return fmt.Sprintf("Túi %d / %d", have, need), ink
}

func (g *riverGame) openResidentOrders() {
	if g.s == nil || g.s.Economy == nil {
		return
	}
	g.residentOrders.review.Cancel()
	p := riverResidentOrdersUI{open: true, focus: roClose, feel: newResidentOrderFeel()}
	// Respect the existing UI preference when supplied by the host. No new
	// settings or save changes belong in this feature-specific polish branch.
	if g.ui != nil && g.ui.reduced {
		p.feel.reduced = true
		p.feel.settle()
	}
	if err := g.s.RefreshResidentOrders(); err != nil {
		p.message = "Bảng đơn chưa sẵn sàng; tiến độ không thay đổi."
	}
	if offers := g.s.ResidentOffers(); len(offers) > 0 {
		p.selected = offers[0].ID
		p.focus = roCard
	}
	g.residentOrders = p
	g.velocity = world.Vec{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.pointer, g.mouseWorld = false, false
	g.farmPanel.confirm = false
	g.farmPanel.disarmPointer()
	g.townUI.pressed = 0
}
func (p *riverResidentOrdersUI) disarm() { p.pressed, p.pressOffer, p.pressReview = 0, "", false }
func (g *riverGame) residentOrderBack() {
	p := &g.residentOrders
	p.disarm()
	if p.review != nil {
		p.review.Cancel()
		p.review = nil
		p.focus = roDeliver
		p.feel.focus(p.focus)
		p.message = "Đã hủy phiếu. Xu và túi giữ nguyên."
		return
	}
	*p = riverResidentOrdersUI{}
	g.held, g.armedHUD, g.pressedHUD = 0, 0, 0
	g.pointer, g.mouseWorld = false, false
	g.townUI.pressed = 0
}

// Preserve the selected/pinned order and board when focus or a higher
// priority modal takes input, but never preserve an armed delivery.
func (g *riverGame) interruptResidentOrderInput() {
	p := &g.residentOrders
	if !p.open {
		return
	}
	p.disarm()
	if p.review != nil {
		g.residentOrderBack()
	}
	// The overlay pauses board updates. End visible motion now rather
	// than letting an old reward pulse resume after Stay. Keep the
	// sequence watermark and actual completion/readout untouched.
	p.feel.settle()
}

func (g *riverGame) residentSelected() (r.ResidentOrderOffer, bool) {
	for _, o := range g.renderState().ResidentOffers() {
		if o.ID == g.residentOrders.selected {
			return o, true
		}
	}
	return r.ResidentOrderOffer{}, false
}
func (g *riverGame) residentSelectFirst() {
	p := &g.residentOrders
	p.page = 0
	if offers := g.s.ResidentOffers(); len(offers) > 0 {
		p.selected = offers[0].ID
		p.focus = roCard
	} else {
		p.selected = ""
		p.focus = roClose
	}
}
func (g *riverGame) residentBoardButtons() []farmButton {
	scene := g.renderState()
	p := &g.residentOrders
	if !p.open {
		return nil
	}
	if p.review != nil {
		a := []farmButton{{roCancel, box{714, 545, 168, 45}, "Hủy", true}, {roConfirm, box{899, 545, 197, 45}, "Xác nhận giao", true}}
		if n := len(p.review.Quote().Offer.Needs); n > roLinesPerPage {
			a = append(a, farmButton{roPrev, residentPagePrevBox, "‹ Trước", p.page > 0}, farmButton{roNext, residentPageNextBox, "Tiếp ›", (p.page+1)*roLinesPerPage < n})
		}
		return a
	}
	a := []farmButton{}
	for i, o := range scene.ResidentOffers() {
		label := r.ResidentOrderName(o.ResidentID)
		a = append(a, farmButton{roCard + i, box{161, 226 + 112*i, 365, 99}, label, true})
	}
	o, ok := g.residentSelected()
	if ok {
		pin := "Ghim đơn"
		if o.Pinned {
			pin = "Bỏ ghim"
		}
		a = append(a, farmButton{roPin, box{553, 545, 160, 45}, pin, !o.Fulfilled})
	}
	a = append(a, farmButton{roRoute, box{728, 545, 176, 45}, "Chỉ đường", true})
	if ok {
		q, _ := scene.QuoteResidentDelivery(o.ID)
		a = append(a, farmButton{roDeliver, box{919, 545, 177, 45}, "Xem phiếu giao", q.Ready})
		if len(o.Needs) > roLinesPerPage {
			a = append(a, farmButton{roPrev, residentPagePrevBox, "‹ Trước", p.page > 0},
				farmButton{roNext, residentPageNextBox, "Tiếp ›", (p.page+1)*roLinesPerPage < len(o.Needs)})
		}
	}
	a = append(a, farmButton{roClose, box{1019, 96, 93, 36}, "Đóng", true})
	return a
}
func (g *riverGame) residentBoardNavigate(delta int) {
	p := &g.residentOrders
	p.disarm()
	var enabled []int
	for _, b := range g.residentBoardButtons() {
		if b.enabled {
			enabled = append(enabled, b.id)
		}
	}
	if len(enabled) == 0 {
		return
	}
	i := slices.Index(enabled, p.focus)
	if i < 0 {
		i = 0
	} else {
		i = (i + delta + len(enabled)) % len(enabled)
	}
	p.focus = enabled[i]
	p.feel.focus(p.focus)
	if p.review == nil && p.focus >= roCard && p.focus < roCard+r.ResidentOrderSlots {
		i := p.focus - roCard
		if offers := g.s.ResidentOffers(); i < len(offers) {
			p.selected = offers[i].ID
			p.page = 0
			p.message = ""
		}
	}
}
func (g *riverGame) residentBoardRoute() {
	// The central market remains the real delivery point, even if an NPC
	// travels or retires. Existing map labels/approach identify that counter.
	g.residentOrders = riverResidentOrdersUI{}
	if g.s.InTown() {
		g.mapOpen = true
		g.townUI.pressed = 0
	} else {
		g.farmActivate(fClose)
		g.showRiverMap()
		gate := r.FarmTownGate()
		g.mapPin.pin, g.mapPin.cursor = gate, gate
		g.mapPin.hasPin, g.mapPin.cursorVisible = true, true
		g.mapPin.note = "Ra phố · bảng đơn tại Chợ Nông Sản."
	}
}
func (g *riverGame) residentBoardActivate(id int) {
	p := &g.residentOrders
	p.disarm()
	enabled := slices.ContainsFunc(g.residentBoardButtons(), func(b farmButton) bool { return b.id == id && b.enabled })
	if !enabled {
		return
	}
	p.feel.tap(id)
	if p.review != nil {
		if id == roPrev {
			p.page = max(0, p.page-1)
			return
		}
		if id == roNext {
			p.page++
			return
		}
		if id == roCancel {
			g.residentOrderBack()
			return
		}
		if id != roConfirm {
			return
		}
		d := p.review
		p.review = nil
		idBefore := d.Quote().Offer.ResidentID
		beforeScore := g.s.ResidentAffinityAt(idBefore, g.townPoseTime()).Score
		event, err := g.s.CommitResidentDelivery(d)
		if err != nil {
			p.message = "Phiếu đã thay đổi. Kiểm tra lại; không mất hàng hay xu."
			p.focus = roDeliver
			return
		}
		p.feel.deliver(p.selected, event)
		p.message = fmt.Sprintf("Đã giao đơn · +%d xu. Cư dân cảm ơn bạn!", event.Transaction.CoinDelta)
		afterScore := g.s.ResidentAffinityAt(idBefore, g.townPoseTime()).Score
		if afterScore > beforeScore {
			p.message += fmt.Sprintf(" +%d thiện cảm.", afterScore-beforeScore)
		}
		if afterScore/25 > beforeScore/25 {
			p.message += " Mẩu chuyện mới!"
		}
		g.say(p.message)
		for i, o := range g.s.ResidentOffers() {
			if o.ID == p.selected {
				p.focus = roCard + i
				p.feel.focus(p.focus)
				break
			}
		}
		return
	}
	p.focus = id
	p.feel.focus(p.focus)
	switch {
	case id >= roCard && id < roCard+r.ResidentOrderSlots:
		i := id - roCard
		if offers := g.s.ResidentOffers(); i < len(offers) {
			p.selected = offers[i].ID
			p.page = 0
			p.message = ""
		}
	case id == roClose:
		g.residentOrderBack()
	case id == roRoute:
		g.residentBoardRoute()
	case id == roPin:
		o, ok := g.residentSelected()
		if !ok || !g.s.PinResidentOffer(o.ID, !o.Pinned) {
			return
		}
		p.message = "Đã ghim · đơn giữ nguyên qua ngày mới."
		if o.Pinned {
			p.message = "Đã bỏ ghim."
			if _, ok := g.residentSelected(); !ok {
				g.residentSelectFirst()
			}
		}
	case id == roDeliver:
		d := g.s.BeginResidentDelivery(p.selected)
		if d == nil {
			p.message = "Hãy kiểm tra số lượng và vị trí giao."
			return
		}
		p.review = d
		p.focus = roCancel // repeated blind A/Enter cancels instead of pays
		p.feel.focus(p.focus)
		p.message = ""
	case id == roPrev:
		p.page = max(0, p.page-1)
	case id == roNext:
		p.page++
	}
}
func (g *riverGame) residentBoardPointer(x, y int, pressed, released bool) {
	p := &g.residentOrders
	hit := 0
	for _, b := range g.residentBoardButtons() {
		if b.enabled && b.b.contains(x, y) {
			hit = b.id
			break
		}
	}
	p.feel.hover = hit
	if pressed {
		p.disarm()
		p.pressed, p.pressOffer, p.pressReview = hit, p.selected, p.review != nil
	}
	if released {
		prev, offer, review := p.pressed, p.pressOffer, p.pressReview
		p.disarm()
		if prev != 0 && prev == hit && offer == p.selected && review == (p.review != nil) {
			g.residentBoardActivate(hit)
		}
	}
}
func (g *riverGame) residentOrderInput() {
	p := &g.residentOrders
	g.velocity = world.Vec{}
	if !e.IsFocused() {
		g.interruptResidentOrderInput()
		return
	}
	p.feel.advance() // UI tick only; the farm clock remains paused.
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmToggleTap() || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.residentOrderBack()
		return
	}
	if key(e.KeyArrowLeft) || key(e.KeyArrowUp) || farmPadTap(e.StandardGamepadButtonLeftLeft) || farmPadTap(e.StandardGamepadButtonLeftTop) {
		g.residentBoardNavigate(-1)
		return
	}
	if key(e.KeyArrowRight) || key(e.KeyArrowDown) || key(e.KeyTab) || farmPadTap(e.StandardGamepadButtonLeftRight) || farmPadTap(e.StandardGamepadButtonLeftBottom) {
		g.residentBoardNavigate(1)
		return
	}
	if key(e.KeyPageUp) {
		g.residentBoardActivate(roPrev)
		return
	}
	if key(e.KeyPageDown) {
		g.residentBoardActivate(roNext)
		return
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.residentBoardActivate(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.mouseX, g.mouseY = x, y
	g.residentBoardPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}

func (g *riverGame) drawResidentTownButton(dst *e.Image) {
	b := residentTownButton
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg := rgb{33, 52, 46, 244}
	if b.contains(g.mouseX, g.mouseY) {
		bg = rgb{58, 78, 62, 252}
	}
	fill(dst, x, y, w, h, bg)
	g.ui.fitLabel(dst, x+11, y+13, 42, g.riverHint("F2", "LS"), 17, townSeed)
	g.ui.fitLabel(dst, x+54, y+12, w-65, "Đơn cư dân", 18, cream)
}
func (g *riverGame) drawResidentOrders(dst *e.Image) {
	p := &g.residentOrders
	if !p.open {
		return
	}
	u, s := g.ui, g.renderState()
	fill(dst, 0, 0, 1280, 720, p.feel.scrim())
	bevel(dst, 137, 77, 1006, 560, farmCream)
	fill(dst, 148, 88, 984, 60, farmGreen)
	title := "Bảng đơn cư dân"
	if p.review != nil {
		title = "Phiếu giao cư dân"
	}
	titleX := 165.
	if g.drawOriginalUIIcon(dst, "resident_order", 165, 102, 2) {
		titleX += 42
	}
	u.fitLabel(dst, titleX, 99, 700-titleX, title, 30, farmCream)
	u.fitLabel(dst, 720, 110, 275, fmt.Sprintf("Ngày %d · %d xu", s.Minutes/r.Day+1, s.Coins), 19, farmCream)
	u.fitLabel(dst, 164, 164, 942, "Ghim giữ qua ngày · Giao ở Chợ (món của Hoa cũng tại bếp) · Hủy không mất đồ", 19, farmMuted)
	fill(dst, 156, 211, 378, 306, invField)
	border(dst, 156, 211, 378, 306, 1, farmLine)
	details := residentDetailsArea
	dx, dy, dw, dh := float64(details.x), float64(details.y), float64(details.w), float64(details.h)
	fill(dst, dx, dy, dw, dh, invLight)
	border(dst, dx, dy, dw, dh, 1, farmLine)
	offers := s.ResidentOffers()
	if len(offers) == 0 {
		u.fitLabel(dst, 170, 249, 348, "Chưa có đơn cư dân", 23, bark)
		u.fitLabel(dst, 170, 289, 348, "E / X gần cư dân để làm quen.", 18, farmMuted)
		u.fitLabel(dst, 170, 320, 348, "Đơn luân phiên sau mốc 06:00.", 18, farmMuted)
	}
	for i, o := range offers {
		b := box{161, 226 + 112*i, 365, 99}
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		cardBG := farmCream
		if p.review == nil && p.feel.hover == roCard+i {
			cardBG = residentMix(farmCream, mint, .28)
		}
		if p.review == nil && (p.feel.pressedOffset(roCard+i, p.pressed, true) > 0 || p.pressed == roCard+i && p.feel.hover == roCard+i) {
			cardBG = residentMix(cardBG, mint, .48)
		}
		fill(dst, x, y, w, h, cardBG)
		stroke := farmLine
		if p.selected == o.ID || p.focus == roCard+i {
			stroke = farmGreen
		}
		border(dst, x, y, w, h, 2, stroke)
		if p.selected == o.ID {
			fill(dst, x+3, y+4, 4, h-8, farmGreen)
			if p.feel.focusID == roCard+i && p.feel.focusLeft > 0 {
				fill(dst, x+3, y+4, 4, h-8, farmAmber)
			}
		}
		label := r.ResidentOrderName(o.ResidentID)
		nameWidth := w - 26
		if o.Fulfilled {
			nameWidth = w - 54
			g.drawResidentCheck(dst, x+w-20, y+20, o.ID)
		}
		u.fitLabel(dst, x+13, y+9, nameWidth, label, 22, bark)
		status := "Đang chờ"
		ink := farmMuted
		if o.Pinned {
			status = "Đã ghim · giữ qua ngày"
			ink = farmGreen
		}
		if o.Fulfilled {
			status = "Đã hoàn thành"
			ink = farmGreen
		}
		u.fitLabel(dst, x+13, y+39, w-128, status, 17, ink)
		u.fitLabel(dst, x+w-105, y+39, 92, fmt.Sprintf("+%d xu", o.RewardCoins), 18, farmGreen)
		if len(o.Needs) > 0 {
			u.fitLabel(dst, x+13, y+66, w-26, o.Needs[0].Item.Name()+fmt.Sprintf(" · %d món yêu cầu", len(o.Needs)), 16, farmMuted)
		}
	}
	legacy := s.LocalOrder()
	legacyStatus := "Đơn khách thường: "
	if legacy.Available {
		legacyStatus += fmt.Sprintf("%d xu · xem ở Nông vụ", legacy.Reward)
	} else {
		legacyStatus += "đã giao hôm nay"
	}
	u.fitLabel(dst, 170, 469, 350, legacyStatus, 16, farmMuted)
	u.fitLabel(dst, 170, 493, 350, "Đơn mới luân phiên lúc 06:00.", 15, farmMuted)
	o, ok := g.residentSelected()
	if ok {
		q, reason := s.QuoteResidentDelivery(o.ID)
		if p.review != nil {
			q = p.review.Quote()
			o = q.Offer
			reason = "Xem kỹ phiếu rồi xác nhận hoặc hủy."
		}
		u.fitLabel(dst, 565, 222, 530, r.ResidentOrderName(o.ResidentID)+" · "+fmt.Sprintf("Thưởng %d xu", o.RewardCoins), 22, bark)
		if o.RewardItem != nil {
			u.fitLabel(dst, 565, 251, 530, fmt.Sprintf("Thêm %d × %s", o.RewardItem.Quantity, o.RewardItem.Item.Name()), 17, farmGreen)
		}
		start := min(p.page*roLinesPerPage, max(0, len(o.Needs)-1))
		for i := start; i < min(start+roLinesPerPage, len(o.Needs)); i++ {
			n := o.Needs[i]
			line := residentOrderLineBox(i - start)
			x, y, w, h := float64(line.x), float64(line.y), float64(line.w), float64(line.h)
			have := s.BagQty(n.Item)
			if i < len(q.Have) {
				have = q.Have[i]
			}
			bg := farmCream
			fill(dst, x, y, w, h, bg)
			border(dst, x, y, w, h, 1, farmLine)
			g.farmIcon(dst, n.Item, 582, y+20)
			u.fitLabel(dst, 609, y+10, 274, n.Item.Name(), 18, bark)
			label, ink := residentOrderLineStatus(o.Fulfilled, have, n.Quantity)
			u.fitLabel(dst, 890, y+10, 192, label, 18, ink)
		}
		if len(o.Needs) > roLinesPerPage {
			u.center(dst, 825, 464, fmt.Sprintf("%d / %d", p.page+1, (len(o.Needs)+roLinesPerPage-1)/roLinesPerPage), 16, bark)
		}
		rail := residentStatusArea
		rx, ry, rw, rh := float64(rail.x), float64(rail.y), float64(rail.w), float64(rail.h)
		railBG := farmCream
		if o.Fulfilled && p.feel.deliveryOffer == o.ID && p.feel.deliveryAge < 18 {
			railBG = residentMix(farmCream, mint, .30*float64(18-p.feel.deliveryAge)/18)
		}
		fill(dst, rx, ry, rw, rh, railBG)
		border(dst, rx, ry, rw, rh, 1, farmLine)
		ink := farmMuted
		if o.Fulfilled {
			ink = farmGreen
			reason = "Đã hoàn thành · Không cần giao lại."
		}
		u.fitLabel(dst, rx+16, ry+9, rw-32, reason, 17, ink)
	} else {
		u.fitLabel(dst, 565, 249, 522, "Đơn ở phố sẽ mở khi bạn làm quen cư dân.", 22, bark)
		u.fitLabel(dst, 565, 288, 520, "Gặp cô Liên ở Nhà Hạt Giống hoặc cư dân đi dạo.", 17, farmMuted)
		u.fitLabel(dst, 565, 320, 520, "Có thể xem hoặc ghim đơn ở trại, giao tại chợ.", 17, farmMuted)
	}
	for _, b := range g.residentBoardButtons() {
		if b.id >= roCard && b.id < roCard+r.ResidentOrderSlots {
			continue
		}
		g.drawResidentBoardButton(dst, b)
	}
	notice := p.message
	if notice == "" {
		notice = g.riverHint(riverResidentConfirmHint, "D-pad chọn · A xác nhận · B quay lại")
	}
	u.fitLabel(dst, 164, 600, 940, notice, 17, bark)
	g.drawResidentDeliveryFeel(dst)
}
