package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	sendLess = iota + 1
	sendOne
	sendFive
	sendTen
	sendAll
	sendMore
	sendCancel
	sendConfirm
)

type shipSendQuote struct {
	have, queued, unit, max int
	newUnits                bool
}

type riverShippingSendReview struct {
	open                      bool
	source                    *r.State
	item                      r.FarmItem
	at, quantity, focus, down int
	shown                     shipSendQuote
	note                      string
}

func (g *riverGame) quoteShippingSend(item r.FarmItem) shipSendQuote {
	s := g.s
	return shipSendQuote{have: s.BagQty(item), queued: s.ShipQty(item), unit: s.ItemPrice(item), max: s.MaxShip(item), newUnits: s.UnitEconomyActive()}
}

func (g *riverGame) openShippingSend(at int) {
	p := &g.farmPanel
	q := g.quoteShippingSend(p.item)
	if q.max == 0 || p.shipNeedsChoice {
		return
	}
	p.pressed = 0
	p.send = riverShippingSendReview{open: true, source: g.s, item: p.item, at: at, quantity: q.max, focus: sendAll, shown: q}
}

func (q shipSendQuote) presets() (int, int) {
	if q.newUnits {
		return 10, 100
	}
	return 5, 10
}
func shippingSendButtons(p riverShippingSendReview) []farmButton {
	a, b := p.shown.presets()
	n, max := p.quantity, p.shown.max
	return []farmButton{
		{sendLess, box{364, 333, 64, 42}, "−", n > 1},
		{sendOne, box{436, 333, 68, 42}, "1", max >= 1},
		{sendFive, box{512, 333, 68, 42}, fmt.Sprint(a), max >= a},
		{sendTen, box{588, 333, 68, 42}, fmt.Sprint(b), max >= b},
		{sendAll, box{664, 333, 164, 42}, "Tất cả", max > 0},
		{sendMore, box{836, 333, 78, 42}, "+", n < max},
		{sendCancel, box{366, 457, 240, 46}, "Không gửi", true},
		{sendConfirm, box{676, 457, 238, 46}, "Xác nhận gửi", n > 0 && n <= max},
	}
}

func shippingSendHit(p riverShippingSendReview, x, y int) int {
	for _, b := range shippingSendButtons(p) {
		if b.enabled && b.b.contains(x, y) {
			return b.id
		}
	}
	return 0
}

func (g *riverGame) navigateShippingSend(dx, dy int) {
	p := &g.farmPanel.send
	if !p.open {
		return
	}
	p.down = 0
	buttons := shippingSendButtons(*p)
	at := slices.IndexFunc(buttons, func(b farmButton) bool { return b.id == p.focus })
	if at < 0 {
		p.focus = sendCancel
		return
	}
	b := buttons[at].b
	x, y := b.x+b.w/2, b.y+b.h/2
	best, score := p.focus, 1<<30
	for _, c := range buttons {
		if !c.enabled || c.id == p.focus {
			continue
		}
		bx, by := c.b.x+c.b.w/2-x, c.b.y+c.b.h/2-y
		if dy == 0 && by != 0 {
			continue
		}
		forward, cross := bx*dx+by*dy, bx*dy-by*dx
		if forward <= 0 {
			continue
		}
		if cost := forward*forward + 4*cross*cross; cost < score {
			best, score = c.id, cost
		}
	}
	p.focus = best
}

func (g *riverGame) closeShippingSend(message string) {
	p := &g.farmPanel
	previous := p.send
	p.send = riverShippingSendReview{}
	p.pressed = 0
	if p.mode != farmShipping {
		return
	}
	items := g.farmGridItems()
	if at := slices.Index(items, previous.item); at >= 0 {
		g.selectShippingItem(items, at)
	} else {
		g.selectShippingItem(items, previous.at)
		p.shipNeedsChoice = p.item >= 0
	}
	p.message = message
}

func (g *riverGame) syncShippingSend() (shipSendQuote, bool) {
	p := &g.farmPanel
	x := &p.send
	if !x.open {
		return shipSendQuote{}, false
	}
	if p.mode != farmShipping || p.item != x.item || g.s != x.source {
		g.closeShippingSend("Món hàng đã đổi. Chưa gửi gì.")
		return shipSendQuote{}, false
	}
	return g.quoteShippingSend(x.item), true
}

func (g *riverGame) setShippingSendQuantity(n int) {
	q, ok := g.syncShippingSend()
	if !ok {
		return
	}
	x := &g.farmPanel.send
	x.shown, x.down, x.note = q, 0, ""
	x.quantity = min(q.max, max(1, n))
	if x.quantity == 0 {
		x.focus = sendCancel
	} else if x.focus == sendLess && x.quantity == 1 {
		x.focus = sendOne
	} else if x.focus == sendMore && x.quantity == q.max {
		x.focus = sendAll
	}
	if !slices.ContainsFunc(shippingSendButtons(*x), func(b farmButton) bool { return b.id == x.focus && b.enabled }) {
		x.focus = sendAll
	}
}

func (g *riverGame) activateShippingSend(id int) {
	p := &g.farmPanel
	x := &p.send
	if !x.open || id == 0 {
		return
	}
	x.down = 0
	if id == sendCancel {
		g.closeShippingSend("Đã hủy. Chưa gửi gì.")
		return
	}
	q, ok := g.syncShippingSend()
	if !ok {
		return
	}
	if id == sendConfirm {
		if q != x.shown {
			g.setShippingSendQuantity(x.quantity)
			x.note = "Số hàng đã đổi. Kiểm tra lại rồi xác nhận."
			return
		}
		if x.quantity < 1 || x.quantity > q.max {
			return
		}
		item, n := x.item, x.quantity
		if !g.s.Ship(item, n) {
			x.note = "Chưa gửi được. Hàng vẫn còn trong túi."
			return
		}
		g.closeShippingSend(fmt.Sprintf("Đã gửi %d · %s; còn %d trong túi.", n, item.Name(), g.s.BagQty(item)))
		return
	}
	if !slices.ContainsFunc(shippingSendButtons(*x), func(b farmButton) bool { return b.id == id && b.enabled }) {
		return
	}
	x.focus = id
	switch id {
	case sendLess:
		g.setShippingSendQuantity(x.quantity - 1)
	case sendOne:
		g.setShippingSendQuantity(1)
	case sendFive:
		a, _ := x.shown.presets()
		g.setShippingSendQuantity(a)
	case sendTen:
		_, b := x.shown.presets()
		g.setShippingSendQuantity(b)
	case sendAll:
		g.setShippingSendQuantity(q.max)
	case sendMore:
		g.setShippingSendQuantity(x.quantity + 1)
	}
}

func (g *riverGame) shippingSendPointer(x, y int, press, release bool) {
	p := &g.farmPanel.send
	hit := shippingSendHit(*p, x, y)
	if press {
		p.down = hit
	}
	if release {
		down := p.down
		p.down = 0
		if hit == down {
			g.activateShippingSend(hit)
		}
	}
}

func (g *riverGame) updateShippingSend() {
	p := &g.farmPanel.send
	if !e.IsFocused() {
		p.down = 0
		return
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || farmToggleTap() ||
		inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.activateShippingSend(sendCancel)
		return
	}
	for _, d := range [...]struct {
		k    e.Key
		b    e.StandardGamepadButton
		x, y int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0},
		{e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0},
		{e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1},
		{e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if key(d.k) || farmPadTap(d.b) {
			g.navigateShippingSend(d.x, d.y)
			return
		}
	}
	if key(e.KeyPageUp) || farmPadTap(e.StandardGamepadButtonFrontTopRight) {
		_, b := p.shown.presets()
		g.setShippingSendQuantity(p.quantity + b)
		return
	}
	if key(e.KeyPageDown) || farmPadTap(e.StandardGamepadButtonFrontTopLeft) {
		_, b := p.shown.presets()
		g.setShippingSendQuantity(p.quantity - b)
		return
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.activateShippingSend(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.shippingSendPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}

func riverShippingDeparture(s *r.State) string {
	return fmt.Sprintf("06:00 ngày %d", s.NextDawnDay()+1)
}

func (g *riverGame) drawShippingSend(dst *e.Image) {
	p := g.farmPanel.send
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 334, 191, 612, 363, farmCream)
	u.fitLabel(dst, 364, 211, 552, "Gửi hàng · "+p.item.Name(), 28, bark)
	if p.quantity > 0 {
		u.fitLabel(dst, 364, 256, 552, fmt.Sprintf("%d × %d xu = %d xu · dự kiến %s", p.quantity, p.shown.unit, int64(p.quantity)*int64(p.shown.unit), riverShippingDeparture(g.s)), 22, farmGreen)
		u.fitLabel(dst, 364, 292, 552, fmt.Sprintf(riverShippingQuantityCopy,
			p.shown.have, p.shown.have-p.quantity, p.shown.queued, p.shown.queued+p.quantity), 18, bark)
	} else {
		u.fitLabel(dst, 364, 256, 552, "Không thể gửi thêm món này.", 22, bark)
	}
	mx, my := e.CursorPosition()
	for _, c := range shippingSendButtons(p) {
		b := c.b
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg, ink := paper, bark
		if !c.enabled {
			bg, ink = invField, farmMuted
		} else if c.id == sendConfirm {
			bg, ink = farmGreen, white
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if c.enabled && (p.focus == c.id || b.contains(mx, my)) {
			border(dst, x+1, y+1, w-2, h-2, 2, farmAmber)
		}
		u.center(dst, x+w/2, y+10, c.label, 18, ink)
	}
	if p.note != "" {
		u.fitLabel(dst, 365, 402, 549, p.note, 16, bark)
	}
	_, step := p.shown.presets()
	u.fitLabel(dst, 364, 515, 552, fmt.Sprintf("Mũi tên / D-pad chọn · PgUp/PgDn / RB/LB ±%d · Enter / A dùng · Esc / B hủy", step), 14, farmMuted)
}
