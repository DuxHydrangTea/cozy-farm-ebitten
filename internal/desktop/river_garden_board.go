package desktop

import (
	"fmt"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	gardenClose = 1 + iota
	gardenMinus
	gardenPlus
	gardenMax
	gardenPreview
	gardenClaim
	gardenCancel
	gardenConfirm
	gardenLine = 20
)

type riverGardenBoard struct {
	receiptMaterial               r.GardenMaterial
	receiptQty                    int
	owner                         *r.State
	selected, qty, focus, pressed int
	donate                        *r.GardenDonateTicket
	claim                         *r.GardenClaimTicket
	neutral, wasRunnable          bool
	viewport                      [2]int
	message                       string
	flash                         int
}

func (g *riverGame) gardenModal() bool { return g.gardenBoard.owner != nil }
func (g *riverGame) gardenOtherModal() bool {
	return g.s == nil || !g.s.InTown() || g.help || g.mapOpen || g.townUI.bag || g.townTrade.open || g.residentOrders.open || g.affinityModal() || g.collectionModal() || g.marketPanel.mode != 0 || g.kitchenPanel.owner != nil || g.forge.owner != nil || g.fishingModal() || g.saveExit.open
}
func (g *riverGame) openGardenBoard() bool {
	if g.gardenModal() || g.gardenOtherModal() || !g.s.CommunityGardenView().NearBoard {
		return false
	}
	prev := e.IsRunnableOnUnfocused()
	e.SetRunnableOnUnfocused(true)
	g.gardenBoard = riverGardenBoard{owner: g.s, qty: 1, focus: gardenClose, wasRunnable: prev}
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.velocity = world.Vec{}
	g.held = 0
	g.pointer = false
	g.mouseWorld = false
	g.townUI.pressed = 0
	v := g.s.CommunityGardenView()
	if v.Phase == r.GardenFunding {
		for i, l := range v.Lines {
			if l.Disabled == r.GardenOK {
				g.gardenBoard.selected = i
				g.gardenBoard.focus = gardenLine + i
				break
			}
		}
	} else if v.Phase == r.GardenCompleted && v.ClaimDisabled == r.GardenOK {
		g.gardenBoard.focus = gardenClaim
	}
	return true
}
func (g *riverGame) gardenPreviewing() bool {
	p := &g.gardenBoard
	return p.donate != nil || p.claim != nil
}
func (g *riverGame) interruptGardenInput() {
	p := &g.gardenBoard
	if p.owner == nil {
		return
	}
	p.donate.Cancel()
	p.claim.Cancel()
	if p.donate != nil || p.claim != nil {
		p.message = "Đã hủy xem trước. Túi và ví không đổi."
		p.focus = gardenClose
	}
	p.donate = nil
	p.claim = nil
	p.neutral = false
	p.pressed = 0
	p.flash = 0
}
func (g *riverGame) closeGardenBoard() {
	if !g.gardenModal() {
		return
	}
	prev := g.gardenBoard.wasRunnable
	g.interruptGardenInput()
	g.gardenBoard = riverGardenBoard{}
	e.SetRunnableOnUnfocused(prev)
}
func gardenMaterialLabel(k r.GardenMaterial) string {
	switch k {
	case r.GardenWood:
		return "Gỗ"
	case r.GardenStone:
		return "Đá"
	case r.GardenWheat:
		return "Lúa mì"
	case r.GardenCoins:
		return "Xu"
	}
	return "Vật liệu"
}
func gardenBlockLabel(reason r.GardenBlockReason) string {
	switch reason {
	case r.GardenUnavailable:
		return "Chưa mở bảng dự án."
	case r.GardenWrongLocation:
		return "Hãy đứng trước bảng dự án trong phố."
	case r.GardenWrongPhase:
		return "Giai đoạn này chưa thể đóng góp hoặc nhận."
	case r.GardenOverNeed:
		return "Đã đủ vật liệu này."
	case r.GardenInsufficient:
		return "Không đủ trong túi hoặc ví."
	case r.GardenBagFull:
		return "Túi đầy. Hạt vẫn chờ tại vườn."
	case r.GardenCooldown:
		return "Chưa tới ngày nhận tiếp."
	case r.GardenStale:
		return "Phiếu đã thay đổi. Hãy xem trước lại."
	case r.GardenInvalidQuantity:
		return "Chọn số lượng từ 1 đến tối đa."
	default:
		return "Chưa thể giao dịch. Kiểm tra lại."
	}
}
func gardenDayTime(minute int) string {
	return fmt.Sprintf("Ngày %d · %02d:%02d", r.FairCalendarDay(minute), minute%r.Day/60, minute%60)
}
func (g *riverGame) gardenNormalize(v r.GardenView) {
	p := &g.gardenBoard
	p.selected = max(0, min(len(v.Lines)-1, p.selected))
	p.qty = max(1, min(max(1, v.Lines[p.selected].Max), p.qty))
}
func (g *riverGame) gardenButtons() []farmButton {
	scene := g.renderState()
	p := &g.gardenBoard
	if p.owner == nil || p.owner != scene {
		return nil
	}
	add := func(id, x, y, w, h int, label string, on bool) farmButton {
		return farmButton{id, box{x, y, w, h}, label, on}
	}
	if g.gardenPreviewing() {
		return []farmButton{add(gardenCancel, 350, 515, 260, 48, "Hủy xem trước", true), add(gardenConfirm, 670, 515, 260, 48, "Xác nhận", true)}
	}
	v := scene.CommunityGardenView()
	out := []farmButton{add(gardenClose, 1026, 88, 110, 42, "Đóng", true)}
	if v.Phase == r.GardenFunding {
		for i, l := range v.Lines {
			out = append(out, add(gardenLine+i, 144, 180+i*75, 430, 63, fmt.Sprintf("%s · %d/%d", gardenMaterialLabel(l.Kind), l.Donated, l.Required), true))
		}
		l := v.Lines[max(0, min(len(v.Lines)-1, p.selected))]
		q := max(1, min(max(1, l.Max), p.qty))
		out = append(out, add(gardenMinus, 640, 324, 75, 45, "-", l.Disabled == r.GardenOK && q > 1), add(gardenPlus, 810, 324, 75, 45, "+", l.Disabled == r.GardenOK && q < l.Max), add(gardenMax, 900, 324, 224, 45, "Tối đa", l.Disabled == r.GardenOK && q < l.Max), add(gardenPreview, 640, 407, 484, 49, "Xem trước đóng góp", l.Disabled == r.GardenOK && q >= 1 && q <= l.Max))
	}
	if v.Phase == r.GardenCompleted {
		out = append(out, add(gardenClaim, 390, 410, 500, 54, fmt.Sprintf("Xem trước nhận %d %s", v.SeedReward.Quantity, v.SeedReward.Item.Name()), v.ClaimDisabled == r.GardenOK))
	}
	return out
}
func (g *riverGame) gardenSetFocus(id int) {
	p := &g.gardenBoard
	p.focus = id
	if id >= gardenLine && id < gardenLine+4 {
		i := id - gardenLine
		if p.selected != i {
			p.selected = i
			p.qty = 1
			p.message = ""
			p.flash = 0
		}
		g.gardenNormalize(g.s.CommunityGardenView())
	}
}
func (g *riverGame) gardenBack() {
	if g.gardenPreviewing() {
		g.interruptGardenInput()
		return
	}
	g.closeGardenBoard()
}
func (g *riverGame) gardenActivate(id int) {
	p := &g.gardenBoard
	if p.owner != g.s || g.gardenOtherModal() || !g.s.CommunityGardenView().NearBoard {
		g.closeGardenBoard()
		return
	}
	if id == gardenClose || id == gardenCancel {
		g.gardenBack()
		return
	}
	var active bool
	for _, b := range g.gardenButtons() {
		if b.id == id && b.enabled {
			active = true
			break
		}
	}
	if !active {
		return
	}
	if id == gardenConfirm {
		var receipt r.GardenReceipt
		var err error
		d, c := p.donate, p.claim
		p.donate = nil
		p.claim = nil
		p.pressed = 0
		p.neutral = false
		p.focus = gardenClose
		if d != nil {
			receipt, err = g.s.CommitGardenDonate(d)
		} else if c != nil {
			receipt, err = g.s.CommitGardenClaim(c)
		} else {
			return
		}
		if err != nil {
			p.message = gardenBlockLabel(r.GardenReason(err))
			return
		}
		if receipt.Material != "" {
			p.message = fmt.Sprintf("Đã đóng góp %d %s.", receipt.Quantity, gardenMaterialLabel(receipt.Material))
			if receipt.PhaseAfter == r.GardenConstruction {
				p.message += " Đủ vật liệu, xây xong vào 06:00 kế tiếp!"
			}
		} else {
			p.message = fmt.Sprintf("Đã nhận %d %s vào túi.", receipt.Reward.Quantity, receipt.Reward.Item.Name())
		}
		p.flash = 40
		p.receiptMaterial, p.receiptQty = receipt.Material, receipt.Quantity
		g.gardenNormalize(g.s.CommunityGardenView())
		return
	}
	g.gardenSetFocus(id)
	v := g.s.CommunityGardenView()
	g.gardenNormalize(v)
	l := v.Lines[p.selected]
	switch id {
	case gardenMinus:
		p.qty = max(1, p.qty-1)
	case gardenPlus:
		p.qty = min(l.Max, p.qty+1)
	case gardenMax:
		p.qty = max(1, l.Max)
	case gardenPreview:
		t, err := g.s.PreviewGardenDonate(l.Kind, p.qty)
		if err != nil {
			p.message = gardenBlockLabel(r.GardenReason(err))
			return
		}
		p.donate = t
		p.focus = gardenCancel
		p.neutral = false
		p.pressed = 0
		p.message = ""
	case gardenClaim:
		t, err := g.s.PreviewGardenClaim()
		if err != nil {
			p.message = gardenBlockLabel(r.GardenReason(err))
			return
		}
		p.claim = t
		p.focus = gardenCancel
		p.neutral = false
		p.pressed = 0
		p.message = ""
	}
}
func (g *riverGame) gardenNeighbour(bs []farmButton, id, dx, dy int) int {
	p := &g.gardenBoard
	if !g.gardenPreviewing() && g.s.CommunityGardenView().Phase == r.GardenFunding {
		if dx > 0 && id >= gardenLine && id < gardenLine+4 {
			for _, target := range []int{gardenPlus, gardenMax, gardenPreview, gardenClose} {
				for _, b := range bs {
					if b.id == target && b.enabled {
						return target
					}
				}
			}
		}
		if dx < 0 && (id == gardenMinus || id == gardenPlus || id == gardenMax || id == gardenPreview) {
			return gardenLine + p.selected
		}
	}
	var x, y int
	found := false
	for _, b := range bs {
		if b.enabled && b.id == id {
			x, y = b.b.x+b.b.w/2, b.b.y+b.b.h/2
			found = true
			break
		}
	}
	if !found {
		for _, b := range bs {
			if b.enabled {
				return b.id
			}
		}
		return 0
	}
	best, score := id, 1<<30
	for _, b := range bs {
		if !b.enabled || b.id == id {
			continue
		}
		ax, ay := b.b.x+b.b.w/2-x, b.b.y+b.b.h/2-y
		forward, cross := ax*dx+ay*dy, ax*dy-ay*dx
		if forward <= 0 {
			continue
		}
		if cross < 0 {
			cross = -cross
		}
		if n := 32*forward + 70*cross; n < score {
			best, score = b.id, n
		}
	}
	return best
}
func (g *riverGame) stepGardenInput(in riverCollectionInput) {
	p := &g.gardenBoard
	if p.owner == nil {
		return
	}
	if p.owner != g.s || g.gardenOtherModal() || !g.s.CommunityGardenView().NearBoard {
		g.closeGardenBoard()
		return
	}
	g.velocity = world.Vec{}
	g.gardenNormalize(g.s.CommunityGardenView())
	if in.viewport != ([2]int{}) {
		old := p.viewport
		p.viewport = in.viewport
		if old != ([2]int{}) && old != in.viewport {
			g.interruptGardenInput()
			return
		}
	}
	if !in.focused {
		g.interruptGardenInput()
		return
	}
	if p.flash > 0 {
		p.flash--
	}
	if in.back {
		g.gardenBack()
		return
	}
	if !p.neutral {
		if !in.confirmDown && !in.down && !in.press && !in.release && !in.confirmTap {
			p.neutral = true
		}
		return
	}
	bs := g.gardenButtons()
	hit, focus, first := 0, 0, 0
	for _, b := range bs {
		if b.enabled {
			if first == 0 {
				first = b.id
			}
			if b.id == p.focus {
				focus = b.id
			}
			if b.b.contains(in.x, in.y) {
				hit = b.id
			}
		}
	}
	if focus == 0 {
		focus = first
		p.focus = first
	}
	if in.dx != 0 || in.dy != 0 {
		g.gardenSetFocus(g.gardenNeighbour(bs, focus, in.dx, in.dy))
		p.pressed = 0
		return
	}
	if in.confirmTap {
		if in.press || in.down || in.release || p.pressed != 0 {
			p.pressed = 0
			p.neutral = false
			return
		}
		g.gardenActivate(focus)
		return
	}
	if in.confirmDown {
		p.pressed = 0
		return
	}
	if in.press {
		p.pressed = hit
		if hit != 0 {
			g.gardenSetFocus(hit)
		}
	}
	if (in.down || in.release) && p.pressed != hit {
		p.pressed = 0
	}
	if in.release {
		old := p.pressed
		p.pressed = 0
		if old != 0 && old == hit {
			g.gardenActivate(hit)
		}
	} else if !in.press && !in.down {
		p.pressed = 0
	}
}
func (g *riverGame) gardenInput() {
	tap := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	left := e.MouseButtonLeft
	in := riverCollectionInput{focused: e.IsFocused(), back: tap(e.KeyEscape) || tap(e.KeyI) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), confirmTap: tap(e.KeyEnter) || tap(e.KeySpace), confirmDown: e.IsKeyPressed(e.KeyEnter) || e.IsKeyPressed(e.KeySpace), press: inpututil.IsMouseButtonJustPressed(left), down: e.IsMouseButtonPressed(left), release: inpututil.IsMouseButtonJustReleased(left), x: x, y: y}
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if tap(d.k) || townPadTap(d.b) {
			in.dx, in.dy = d.dx, d.dy
			break
		}
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) {
			in.confirmDown = in.confirmDown || e.IsStandardGamepadButtonPressed(id, e.StandardGamepadButtonRightBottom)
			in.confirmTap = in.confirmTap || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightBottom)
			in.back = in.back || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightRight) || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonCenterRight)
			break
		}
	}
	w, h := e.WindowSize()
	in.viewport = [2]int{w, h}
	g.stepGardenInput(in)
}
func (g *riverGame) gardenMaterialIcon(dst *e.Image, k r.GardenMaterial, x, y float64) {
	switch k {
	case r.GardenStone:
		g.farmIcon(dst, r.StoneItem, x, y)
	case r.GardenWheat:
		g.farmIcon(dst, r.ProduceItem(r.CropWheat), x, y)
	default: // Clear textual labels for canonical wood/wallet; no fabricated frame.
	}
}

// Preview copy is generated only from detached quote values. It describes
// the projected result, never a completed transaction or receipt.
type gardenPreviewCopy struct {
	heading, action, result, completion, warning, guidance string
}

func gardenDonatePreviewCopy(q r.GardenDonateQuote) gardenPreviewCopy {
	p := gardenPreviewCopy{
		heading:  "Xem trước góp vật liệu · chưa trừ đồ",
		action:   fmt.Sprintf("Góp %d %s", q.Quantity, gardenMaterialLabel(q.Material)),
		warning:  "Đóng góp đã xác nhận không hoàn lại.",
		guidance: "Xác nhận mới trừ vật liệu; hủy không mất gì.",
	}
	for _, line := range q.After.Lines {
		if line.Kind == q.Material {
			p.result = fmt.Sprintf("Sau xác nhận: góp %d/%d · còn %d", line.Donated, line.Required, line.Owned)
			break
		}
	}
	if q.After.Phase == r.GardenConstruction {
		p.completion = "Nếu xác nhận: đủ vật liệu · hoàn thành vào " + gardenDayTime(q.After.ReadyMinute)
	}
	return p
}
func gardenClaimPreviewCopy(q r.GardenClaimQuote) gardenPreviewCopy {
	return gardenPreviewCopy{
		heading:  "Xem trước nhận hạt · chưa thay đổi túi",
		action:   fmt.Sprintf("Sau xác nhận: nhận %d %s", q.Before.SeedReward.Quantity, q.Before.SeedReward.Item.Name()),
		result:   fmt.Sprintf("Lần kế tiếp sau khi nhận: ngày %d · 06:00", q.After.NextClaimDawnDay+1),
		guidance: "Xác nhận mới nhận hạt; hủy vẫn giữ phần hạt ở vườn.",
	}
}

func (g *riverGame) drawGardenBoard(dst *e.Image) {
	scene := g.renderState()
	p := &g.gardenBoard
	if p.owner == nil || p.owner != scene {
		return
	}
	u := g.ui
	v := scene.CommunityGardenView()
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 116, 72, 1046, marketPanelBottom-72, farmCream)
	fill(dst, 126, 82, 1026, 61, farmGreen)
	u.center(dst, 640, 96, "Vườn cộng đồng", 28, farmCream)
	var preview gardenPreviewCopy
	if p.donate != nil {
		q := p.donate.Quote()
		preview = gardenDonatePreviewCopy(q)
		u.center(dst, 640, 166, preview.heading, 27, bark)
		g.gardenMaterialIcon(dst, q.Material, 355, 236)
		u.label(dst, 388, 221, preview.action, 24, bark)
		u.label(dst, 388, 260, preview.result, 21, bark)
		if preview.completion != "" {
			u.center(dst, 640, 348, preview.completion, 22, bark)
		}
		u.center(dst, 640, 392, preview.warning, 20, bark)
	} else if p.claim != nil {
		q := p.claim.Quote()
		preview = gardenClaimPreviewCopy(q)
		u.center(dst, 640, 166, preview.heading, 26, bark)
		g.farmIcon(dst, q.Before.SeedReward.Item, 342, 250)
		u.label(dst, 380, 239, preview.action, 24, bark)
		u.label(dst, 380, 284, preview.result, 21, bark)
	} else {
		switch v.Phase {
		case r.GardenFunding:
			u.label(dst, 144, 151, "VẬT LIỆU ĐÃ GÓP", 18, farmMuted)
			done, ratio := gardenOverallProgress(v)
			u.label(dst, 144, 485, fmt.Sprintf("%d/4 loại đủ · %d%% dự án", done, int(ratio*100+.5)), 20, bark)
			fill(dst, 144, 519, 430, 17, invField)
			fill(dst, 144, 519, 430*ratio, 17, farmGreen)
			u.label(dst, 640, 151, "ĐÓNG GÓP", 18, farmMuted)
			l := v.Lines[max(0, min(len(v.Lines)-1, p.selected))]
			u.label(dst, 640, 193, gardenMaterialLabel(l.Kind), 29, bark)
			u.label(dst, 640, 238, fmt.Sprintf("Có %d · còn cần %d", l.Owned, l.Required-l.Donated), 22, bark)
			u.label(dst, 640, 279, "Số lượng góp", 20, farmMuted)
			u.center(dst, 762, 333, fmt.Sprint(min(max(1, p.qty), l.Max)), 24, bark)
			if l.Disabled != r.GardenOK {
				u.fitLabel(dst, 640, 467, 484, gardenBlockLabel(l.Disabled), 19, farmMuted)
			}
			u.fitLabel(dst, 640, 509, 484, "Sau khi đủ, vườn hoàn thành vào 06:00 kế tiếp.", 19, farmMuted)
		case r.GardenConstruction:
			u.center(dst, 640, 184, "Đủ vật liệu · đang làm vườn", 29, farmGreen)
			u.center(dst, 640, 240, "Hoàn thành: "+gardenDayTime(v.ReadyMinute), 25, bark)
			left := max(0, v.ReadyMinute-scene.Minutes)
			u.center(dst, 640, 290, fmt.Sprintf("Còn %d giờ %02d phút", left/60, left%60), 22, bark)
			u.center(dst, 640, 390, "Hãy quay lại sau 06:00 để nhận hạt giống.", 22, farmMuted)
		case r.GardenCompleted:
			u.center(dst, 640, 174, "Vườn đã hoàn thành!", 30, farmGreen)
			g.farmIcon(dst, v.SeedReward.Item, 450, 260)
			u.label(dst, 485, 247, fmt.Sprintf("%d %s", v.SeedReward.Quantity, v.SeedReward.Item.Name()), 26, bark)
			if v.ClaimDisabled == r.GardenOK {
				u.center(dst, 640, 318, "Hạt đã sẵn sàng nhận.", 24, farmGreen)
			} else {
				u.center(dst, 640, 318, gardenBlockLabel(v.ClaimDisabled), 22, bark)
			}
			if v.ClaimReady {
				u.center(dst, 640, 363, "Nhận bất cứ lúc nào tại bảng.", 20, farmMuted)
			} else {
				u.center(dst, 640, 363, fmt.Sprintf("Lần tiếp theo: ngày %d · 06:00", v.NextClaimDawnDay+1), 20, farmMuted)
			}
			u.center(dst, 640, 493, "Nhận 3 hạt mỗi 3 ngày kể từ lần nhận thật; không cộng dồn.", 19, farmMuted)
		}
	}
	for _, b := range g.gardenButtons() {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := invLight, bark
		if b.id >= gardenLine && b.id < gardenLine+4 && b.id-gardenLine == p.selected {
			bg = rgb{224, 236, 198, 255}
		}
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		if b.enabled && p.pressed == b.id {
			y += 2
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if b.enabled && b.id == p.focus {
			border(dst, x+1, y+1, w-2, h-2, 3, farmGreen)
		}
		if b.id >= gardenLine && b.id < gardenLine+4 {
			l := v.Lines[b.id-gardenLine]
			g.gardenMaterialIcon(dst, l.Kind, x+22, y+22)
			u.label(dst, x+48, y+5, b.label, 20, bark)
			u.fitLabel(dst, x+275, y+7, 145, fmt.Sprintf("Có %d · thiếu %d", l.Owned, max(0, l.Required-l.Donated)), 17, farmMuted)
			fill(dst, x+48, y+35, w-64, 13, invField)
			if l.Required > 0 {
				fill(dst, x+48, y+35, (w-64)*float64(l.Donated)/float64(l.Required), 13, farmGreen)
			}
		} else {
			u.fitLabel(dst, x+9, y+(h-22)/2, w-18, b.label, 19, fg)
		}
	}
	if !g.gardenPreviewing() && v.Phase == r.GardenFunding && p.flash > 0 && !u.reduced && p.receiptMaterial != "" {
		for i, l := range v.Lines {
			if l.Kind == p.receiptMaterial {
				// Animate only in the dedicated gap between columns, never over text or controls.
				t := float64(p.flash) / 40
				x := 580 + 16*t*t
				y := 192 + float64(i*75) + 12*t
				u.fitLabel(dst, x, y, 42, fmt.Sprintf("+%d", p.receiptQty), 18, farmGreen)
				break
			}
		}
	}
	msg := p.message
	if msg == "" && !g.gardenPreviewing() {
		switch v.Phase {
		case r.GardenFunding:
			msg = "Góp từng loại từ túi hoặc ví. Xem trước rồi xác nhận."
		case r.GardenConstruction:
			msg = "Dự án sẽ tự hoàn thành đúng bình minh kế tiếp."
		case r.GardenCompleted:
			msg = "Túi đầy không mất phần hạt, hãy dọn chỗ rồi nhận."
		}
	}
	if g.gardenPreviewing() {
		// An informational strip, not a green success receipt or replay of old FX.
		fill(dst, 144, marketReceiptY, 992, marketReceiptH, invField)
		u.fitLabel(dst, 156, 594, 968, preview.guidance, 18, bark)
	} else {
		fill(dst, 144, marketReceiptY, 992, marketReceiptH, invGreen)
		if p.flash > 0 && !u.reduced {
			border(dst, 144, marketReceiptY, 992, marketReceiptH, 2, maize)
		}
		u.fitLabel(dst, 156, 594, 968, msg, 18, white)
	}
	u.fitLabel(dst, 144, marketHelpY, 992, marketHelpText, marketHelpSize, farmMuted)
}

// Give each material an equal share; do not let the larger coins count
// make the garden appear nearly funded when gỗ/đá/lúa are still missing.
func gardenOverallProgress(v r.GardenView) (full int, ratio float64) {
	for _, l := range v.Lines {
		if l.Required <= 0 {
			continue
		}
		if l.Donated >= l.Required {
			full++
		}
		ratio += min(1., float64(l.Donated)/float64(l.Required)) / 4
	}
	return
}

// Cô Thảo already lives and walks in the town. This is an alternative actual
// greeting, never a scripted extra actor, schedule, collision or reward.
func (g *riverGame) gardenResidentLine(id, fallback string) string {
	if id != "thao" || g.s == nil || g.s.CommunityGarden == nil {
		return fallback
	}
	switch g.s.CommunityGardenView().Phase {
	case r.GardenConstruction:
		return "Cả phố đang làm vườn. Ghé lại sau 06:00 nhé."
	case r.GardenCompleted:
		return "Vườn đã nở hoa rồi! Tới bảng nhận hạt giống nhé."
	}
	return fallback
}
func (g *riverGame) drawGardenCeremonyNotice(dst *e.Image) {
	if g.gardenCeremonyFlash <= 0 || g.notice <= 0 || g.townModalOpen() || g.ui.reduced {
		return
	}
	border(dst, 373, 639, 588, 66, 2, maize)
}

// Never called from Draw or F4. Require actual completed garden and verified
// project board in the active authored map, with its garden landmark visible
// in the ordinary world camera (not occluded by modal/debug/save UI).
func (g *riverGame) observeGardenInauguration() {
	if g.s == nil || !g.s.InTown() || g.townModalOpen() || g.debugCollision || g.notice > 0 || !g.s.CommunityGardenView().InaugurationPending {
		return
	}
	town := &rc.Active().Town
	landmark, approach, ok := rc.CommunityGardenLandmark(town)
	if !ok || landmark.Cell != ([2]int{4, 44}) || approach != ([2]int{4, 43}) {
		return
	}
	// Inspect C's exact completed-only visual projection, not guessed pixels.
	// At least one planted flower must be inside the ordinary world viewport.
	_, visual := gardenVisualLayers(town, r.GardenCompleted)
	cam := g.cameraPixels()
	visible := false
	for _, f := range visual.Fixtures[len(town.Fixtures):] {
		pos := townPt(f.Cell).Center()
		x, y := int(pos.X*2)-cam.x, int(pos.Y*2)-cam.y
		if x >= 32 && x <= 1248 && y >= 90 && y <= 610 {
			visible = true
			break
		}
	}
	if !visible {
		return
	}
	if g.s.MarkGardenInaugurationSeen() {
		g.say("Vườn cộng đồng đã khánh thành! Hãy tới bảng nhận hạt giống.")
		g.gardenCeremonyFlash = 45
	}
}
