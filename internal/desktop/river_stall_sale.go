package desktop

import (
	"fmt"
	"math"

	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	stallLess = 1 + iota
	stallOne
	stallFive
	stallAll
	stallMore
	stallCancel
	stallConfirm
)

type riverStallReview struct {
	open                                     bool
	quantity, wood, coins, unit, focus, down int
	note                                     string
}

func (g *riverGame) openRiverStallReview() {
	p := &g.farmPanel
	if !g.s.PlanStallMaterialSale(p.object, 1).Ready {
		p.message = "Không có vật liệu để bán ở quầy."
		return
	}
	p.stall = riverStallReview{open: true, quantity: 1, wood: g.s.Wood, coins: g.s.Coins, unit: g.s.StallMaterialUnitPrice(), focus: stallOne}
}

func (g *riverGame) stallReviewLimit() int {
	if !g.s.UnitEconomyActive() {
		return g.s.Wood
	}
	return max(0, min(g.s.Wood, (g.s.CoinBalanceLimit()-g.s.Coins)/g.s.StallMaterialUnitPrice()))
}
func (g *riverGame) stallReviewPreset() int {
	if g.s.UnitEconomyActive() {
		return 100
	}
	return 5
}
func (g *riverGame) stallReviewButtons() []farmButton {
	p := g.farmPanel.stall
	n, have := p.quantity, g.stallReviewLimit()
	preset := g.stallReviewPreset()
	return []farmButton{
		{stallLess, box{395, 349, 68, 42}, "−", n > 1},
		{stallOne, box{473, 349, 68, 42}, "1", have >= 1},
		{stallFive, box{551, 349, 68, 42}, fmt.Sprint(preset), have >= preset},
		{stallAll, box{629, 349, 144, 42}, "Tất cả", have >= 1},
		{stallMore, box{783, 349, 68, 42}, "+", n < have},
		{stallCancel, box{395, 423, 209, 47}, "Không bán", true},
		{stallConfirm, box{641, 423, 210, 47}, "Xác nhận bán", g.s.PlanStallMaterialSale(g.farmPanel.object, n).Ready},
	}
}

func (g *riverGame) stallReviewHit(x, y int) int {
	for _, b := range g.stallReviewButtons() {
		if b.enabled && b.b.contains(x, y) {
			return b.id
		}
	}
	return 0
}

func (g *riverGame) navigateStallReview(dx, dy int) {
	p := &g.farmPanel.stall
	a := g.stallReviewButtons()
	var sx, sy int
	for _, b := range a {
		if b.id == p.focus {
			sx, sy = b.b.x+b.b.w/2, b.b.y+b.b.h/2
			break
		}
	}
	best := math.Inf(1)
	id := p.focus
	for _, b := range a {
		if !b.enabled || b.id == p.focus {
			continue
		}
		x, y := b.b.x+b.b.w/2-sx, b.b.y+b.b.h/2-sy
		if dy == 0 && y != 0 {
			continue
		}
		forward, across := x*dx+y*dy, x*dy-y*dx
		if forward <= 0 {
			continue
		}
		score := float64(forward*forward + 4*across*across)
		if score < best {
			id, best = b.id, score
		}
	}
	p.focus = id
}

func (g *riverGame) activateStallReview(id int) {
	p := &g.farmPanel
	x := &p.stall
	if !x.open || id == 0 {
		return
	}
	enabled := false
	for _, b := range g.stallReviewButtons() {
		if b.id == id {
			enabled = b.enabled
			break
		}
	}
	if !enabled {
		return
	}
	x.focus = id
	switch id {
	case stallCancel:
		p.stall = riverStallReview{}
		p.focus = fTab + int(farmShipping)
		if g.s.PlanStallMaterialSale(p.object, 1).Ready {
			p.focus = fAct + 4
		}
		return
	case stallConfirm:
		if g.s.Wood != x.wood || g.s.Coins != x.coins || g.s.StallMaterialUnitPrice() != x.unit {
			x.quantity = max(1, min(x.quantity, g.stallReviewLimit()))
			x.wood, x.coins, x.unit = g.s.Wood, g.s.Coins, g.s.StallMaterialUnitPrice()
			x.note = "Số vật liệu hoặc xu đã đổi. Xem lại rồi xác nhận."
			return
		}
		plan := g.s.PlanStallMaterialSale(p.object, x.quantity)
		if !plan.Ready || !g.s.SellStallMaterials(p.object, x.quantity) {
			x.note = "Chưa bán được; vật liệu vẫn được giữ nguyên."
			return
		}
		p.stall = riverStallReview{}
		p.focus = fAct + 4
		if !g.s.PlanStallMaterialSale(p.object, 1).Ready {
			p.focus = fTab + int(farmShipping)
		}
		p.message = fmt.Sprintf("Đã bán %d vật liệu, nhận %d xu. Còn %d vật liệu.", plan.Quantity, plan.Value, plan.Keep)
		return
	case stallLess:
		x.quantity--
	case stallOne:
		x.quantity = 1
	case stallFive:
		x.quantity = g.stallReviewPreset()
	case stallAll:
		x.quantity = g.stallReviewLimit()
	case stallMore:
		x.quantity++
	}
	x.wood, x.coins, x.unit = g.s.Wood, g.s.Coins, g.s.StallMaterialUnitPrice()
	x.note = ""
}

func (g *riverGame) updateStallReview() {
	p := &g.farmPanel.stall
	if !e.IsFocused() {
		p.down = 0
		return
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || farmToggleTap() ||
		inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.activateStallReview(stallCancel)
		return
	}
	for _, d := range []struct {
		key    e.Key
		pad    e.StandardGamepadButton
		dx, dy int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0},
		{e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0},
		{e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1},
		{e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if key(d.key) || farmPadTap(d.pad) {
			g.navigateStallReview(d.dx, d.dy)
			return
		}
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.activateStallReview(p.focus)
		return
	}
	x, y := e.CursorPosition()
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		p.down = g.stallReviewHit(x, y)
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		hit := g.stallReviewHit(x, y)
		down := p.down
		p.down = 0
		if hit == down {
			g.activateStallReview(hit)
		}
	}
}

func (g *riverGame) drawStallReview(dst *e.Image) {
	x := g.farmPanel.stall
	plan := g.s.PlanStallMaterialSale(g.farmPanel.object, x.quantity)
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 369, 213, 516, 301, farmCream)
	g.ui.center(dst, 627, 232, "Quầy hàng · Bán vật liệu", 28, bark)
	if plan.Ready {
		g.ui.center(dst, 627, 280, fmt.Sprintf("%d vật liệu × %d xu = +%d xu", plan.Quantity, g.s.StallMaterialUnitPrice(), plan.Value), 22, farmGreen)
		g.ui.center(dst, 627, 313, fmt.Sprintf(riverStallMaterialCopy, plan.Have, plan.Keep, g.s.Coins+plan.Value), 16, bark)
	} else {
		g.ui.center(dst, 627, 282, "Không đủ vật liệu cho số lượng này.", 19, bark)
	}
	mx, my := e.CursorPosition()
	for _, c := range g.stallReviewButtons() {
		b := c.b
		px, py, pw, ph := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg, ink := paper, bark
		if c.id == stallConfirm && c.enabled {
			bg, ink = farmGreen, white
		}
		if !c.enabled {
			bg, ink = invField, farmMuted
		}
		fill(dst, px, py, pw, ph, bg)
		border(dst, px, py, pw, ph, 1, farmLine)
		if c.enabled && (c.id == x.focus || b.contains(mx, my)) {
			border(dst, px+1, py+1, pw-2, ph-2, 2, farmAmber)
		}
		g.ui.center(dst, px+pw/2, py+11, c.label, 18, ink)
	}
	note := x.note
	if note == "" {
		note = "Phím hướng / D-pad chọn · Enter / A xác nhận · Esc / B trở lại"
	}
	g.ui.center(dst, 627, 482, note, 14, farmMuted)
}
