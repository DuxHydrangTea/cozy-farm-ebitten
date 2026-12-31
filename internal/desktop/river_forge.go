package desktop

import (
	"errors"
	"fmt"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverForgePanel struct {
	owner    *r.State
	selected int
	ticket   *r.ToolUpgradeTicket
	confirm  bool
	message  string
	pressed  int
	receipts [2]riverForgeReceipt
}

type forgeTool struct {
	id                  r.UpgradeToolID
	name, icon, benefit string
}

var forgeTools = [2]forgeTool{
	{r.UpgradeAxe, "Rìu", "axe", "Cây lớn còn 2 nhát thay vì 3. Cây non vẫn 1 nhát."},
	{r.UpgradeHoe, "Cuốc", "hoe", "Cuốc dải 1×2 theo hướng nhắm. Bỏ ô không hợp lệ."},
}

const (
	forgeAxe = iota + 1
	forgeHoe
	forgeClose
	forgeReview
	forgeCancel
	forgeConfirm
)

var forgeBoxes = [...]box{
	forgeAxe: {324, 200, 295, 76}, forgeHoe: {661, 200, 295, 76},
	forgeClose: {870, 121, 88, 38}, forgeReview: {694, 478, 260, 47},
	forgeCancel: {326, 478, 232, 47}, forgeConfirm: {694, 478, 260, 47},
}

func (g *riverGame) openForge() bool {
	if !g.s.AtForge() || g.townModalOpen() {
		return false
	}
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.forge = riverForgePanel{owner: g.s}
	g.townUI.pressed = 0
	g.velocity = world.Vec{}
	return true
}

func (g *riverGame) forgeBack() {
	p := &g.forge
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket, p.confirm, p.pressed = nil, false, 0
		p.message = "Đã hủy · Chưa trừ vật liệu."
		return
	}
	*p = riverForgePanel{}
}

// An intervening save/exit/focus frame owns input edges. Disarm the
// review itself, not just the mouse, so Enter cannot confirm an old quote.
func (g *riverGame) interruptForgeInput() {
	p := &g.forge
	if p.owner == nil {
		return
	}
	p.pressed = 0
	p.settleReceipts()
	if p.ticket != nil {
		g.forgeBack()
	}
}

func (g *riverGame) forgeHere() bool {
	scene := g.renderState()
	return g.forge.owner != nil && g.forge.owner == scene && scene.AtForge()
}

func (g *riverGame) forgeReview() {
	p := &g.forge
	if !g.forgeHere() || p.ticket != nil {
		return
	}
	t, err := g.s.PreviewForgeUpgrade(forgeTools[p.selected].id)
	if err != nil {
		p.message = forgeError(err)
		return
	}
	p.settleSparks() // an intervening quote must not replay a prior burst
	p.ticket, p.confirm, p.pressed, p.message = t, false, 0, ""
}

func (g *riverGame) forgePurchase() bool {
	p := &g.forge
	if p.owner == nil || p.ticket == nil {
		return false
	}
	t := p.ticket
	p.ticket, p.confirm, p.pressed = nil, false, 0
	if p.owner != g.s {
		t.Cancel()
		*p = riverForgePanel{}
		return false
	}
	event, err := g.s.CommitForgeUpgrade(t)
	if err != nil {
		p.message = forgeError(err)
		return false
	}
	p.showReceipt(t.Offer(), event)
	p.message = "Đã nâng cấp " + forgeTools[p.selected].name + " lên cấp 1."
	return true
}

func forgeError(err error) string {
	switch {
	case errors.Is(err, r.ErrToolUpgradeMaxed):
		return "Công cụ đã đạt cấp tối đa."
	case errors.Is(err, r.ErrToolUpgradeUnavailable):
		return "Đến trước cửa lò rèn rồi thử lại."
	case errors.Is(err, r.ErrEconomyInput), errors.Is(err, r.ErrEconomyFunds):
		return "Chưa đủ xu, gỗ hoặc quặng."
	default:
		return "Phiếu không còn hợp lệ. Hãy xem lại chi phí."
	}
}

func (g *riverGame) forgeActivate() bool {
	p := &g.forge
	if p.ticket == nil {
		g.forgeReview()
	} else if p.confirm {
		return g.forgePurchase()
	} else {
		g.forgeBack()
	}
	return false
}

func (g *riverGame) forgeMove(delta int) {
	p := &g.forge
	p.pressed = 0
	if p.ticket != nil {
		p.confirm = delta > 0
	} else {
		p.selected = max(0, min(1, p.selected+delta))
		p.message = ""
	}
}

func (g *riverGame) forgePointer(x, y int, down, up bool) bool {
	p := &g.forge
	controls := []int{forgeAxe, forgeHoe, forgeClose, forgeReview}
	if p.ticket != nil {
		controls = []int{forgeCancel, forgeConfirm}
	}
	hit := 0
	for _, id := range controls {
		if forgeBoxes[id].contains(x, y) {
			hit = id
			break
		}
	}
	if down {
		p.pressed = hit
	}
	if !up {
		return false
	}
	armed := p.pressed
	p.pressed = 0
	if hit == 0 || hit != armed {
		return false
	}
	switch hit {
	case forgeClose, forgeCancel:
		g.forgeBack()
	case forgeAxe, forgeHoe:
		p.selected, p.message = hit-forgeAxe, ""
	case forgeReview:
		g.forgeReview()
	case forgeConfirm:
		return g.forgePurchase()
	}
	return false
}

// Returns true only on a B0 commit; the caller requests one observed save
// after the tier and debits are both in the same State. Normalize actual
// keyboard and standard pad commands into the same testable input path.
type riverForgeInput struct {
	focused, cancel, prev, next, activate, down, up bool
	x, y                                            int
}

func (g *riverGame) tickForge() bool {
	key := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	return g.stepForgeInput(riverForgeInput{
		focused:  e.IsFocused(),
		cancel:   key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight),
		prev:     key(e.KeyArrowLeft) || key(e.KeyArrowUp) || farmPadTap(e.StandardGamepadButtonLeftLeft) || farmPadTap(e.StandardGamepadButtonLeftTop),
		next:     key(e.KeyArrowRight) || key(e.KeyArrowDown) || farmPadTap(e.StandardGamepadButtonLeftRight) || farmPadTap(e.StandardGamepadButtonLeftBottom),
		activate: key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom),
		down:     inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), up: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft), x: x, y: y,
	})
}
func (g *riverGame) stepForgeInput(in riverForgeInput) bool {
	p := &g.forge
	if !g.forgeHere() {
		p.ticket.Cancel()
		*p = riverForgePanel{}
		return false
	}
	if !in.focused {
		g.interruptForgeInput()
		return false
	}
	p.advanceReceipts()
	switch {
	case in.cancel:
		g.forgeBack()
	case in.prev:
		g.forgeMove(-1)
	case in.next:
		g.forgeMove(1)
	case in.activate:
		p.pressed = 0
		return g.forgeActivate()
	default:
		g.mouseX, g.mouseY = in.x, in.y
		return g.forgePointer(in.x, in.y, in.down, in.up)
	}
	return false
}

func (g *riverGame) drawForge(dst *e.Image) {
	p, u := &g.forge, g.ui
	accent := rgb{105, 70, 49, 255}
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 155})
	bevel(dst, 300, 102, 680, 478, farmCream)
	fill(dst, 310, 112, 660, 55, accent)
	title := "Lò rèn phố Đông"
	if p.ticket != nil {
		title = "Xác nhận nâng cấp"
	}
	u.label(dst, 327, 120, title, 28, farmCream)
	button := func(id int, label string, focus, enabled bool) {
		b := forgeBoxes[id]
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg, ink := invLight, bark
		if focus && enabled {
			bg, ink = accent, farmCream
		}
		if !enabled {
			bg, ink = invField, farmMuted
		}
		active := enabled && b.contains(g.mouseX, g.mouseY)
		if active && !focus {
			bg = paper
		}
		dip := g.forgePressDip(active, id)
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 2, farmLine)
		if focus && enabled {
			border(dst, x+3, y+3, w-6, h-6, 2, farmAmber)
		} else if active {
			border(dst, x+3, y+3, w-6, h-6, 1, farmLine)
		}
		u.center(dst, x+w/2, y+(h-21)/2+dip, label, 18, ink)
	}
	for i, t := range forgeTools {
		b := forgeBoxes[forgeAxe+i]
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg := invLight
		if p.ticket == nil && b.contains(g.mouseX, g.mouseY) {
			bg = paper
		}
		fill(dst, x, y, w, h, bg)
		edge := farmLine
		if i == p.selected {
			edge = accent
		}
		border(dst, x, y, w, h, 2, edge)
		if im := g.art[t.icon]; im != nil {
			op := e.DrawImageOptions{Filter: e.FilterNearest}
			op.GeoM.Scale(2, 2)
			op.GeoM.Translate(x+19, y+22)
			dst.DrawImage(im, &op)
		}
		u.label(dst, x+66, y+12, t.name, 22, bark)
		u.label(dst, x+67, y+43, fmt.Sprintf("Cấp %d", g.s.ToolUpgrades.Tier(t.id)), 16, edge)
		g.drawForgeReceiptMarker(dst, i, x, y, w, h)
	}
	t := forgeTools[p.selected]
	u.fitLabel(dst, 326, 298, 626, t.benefit, 20, bark)
	price, err := g.s.ToolUpgradeOffer(g.s.ToolUpgrades, r.DefaultToolUpgradeCatalog(), t.id)
	if p.ticket != nil {
		price, err = p.ticket.Offer(), nil
	}
	enough := false
	if err == nil {
		want := price.Price
		have := [3]int{g.s.Coins, g.s.Wood, g.s.BagQty(r.OreItem)}
		need := [3]int{want.Coins, want.Wood, want.Ore}
		enough = true
		for i, label := range []string{"Xu", "Gỗ", "Quặng"} {
			ink := farmGreen
			if have[i] < need[i] {
				ink = clay
				enough = false
			}
			x := 326 + float64(i)*210
			u.fitLabel(dst, x, 345, 198, fmt.Sprintf("%s: %d / %d", label, have[i], need[i]), 20, ink)
		}
		u.fitLabel(dst, 326, 380, 625, riverForgeLevelCopy, 17, farmMuted)
	} else {
		u.fitLabel(dst, 326, 345, 625, "Đã đạt cấp tối đa.", 20, farmGreen)
	}
	if p.ticket != nil {
		u.fitLabel(dst, 326, 423, 626, "Chỉ trừ chi phí khi xác nhận.", 19, accent)
		button(forgeCancel, "Quay lại", !p.confirm, true)
		button(forgeConfirm, "Xác nhận nâng cấp", p.confirm, true)
	} else {
		button(forgeClose, "Đóng", false, true)
		note := p.message
		if note == "" && err == nil && !enough {
			note = "Chưa đủ vật liệu. Đào mỏ quặng ở nông trại."
		}
		if q := p.receipts[p.selected]; q.visible() {
			u.fitLabel(dst, float64(forgeReceiptLine.x), float64(forgeReceiptLine.y), float64(forgeReceiptLine.w), q.label(), 16, farmGreen)
		}
		if note != "" {
			u.fitLabel(dst, float64(forgeStatusLine.x), float64(forgeStatusLine.y), float64(forgeStatusLine.w), note, 19, accent)
		}
		button(forgeReview, "Xem phiếu nâng cấp", true, err == nil && enough)
	}
	u.fitLabel(dst, 326, 544, 627, g.riverHint(riverForgeConfirmHint, "D-pad chọn · A xem/đồng ý · B quay lại"), 16, farmMuted)
}
