package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"slices"
)

const townPageSize = 6

type riverTownTradePanel struct {
	open, reviewing, confirmFocus bool
	mode                          r.TownTradeMode
	items                         []r.FarmItem
	index, quantity, pressed      int
	ticket                        *r.TownTradeTicket
	message                       string
	trees                         bool
	treeIndex                     int
	treeTicket                    *r.TreeTicket
}

func (g *riverGame) openTownTrade(mode r.TownTradeMode) bool {
	if g.s == nil || !g.s.InTown() || mode.Service() == "" || g.s.NearbyTownService() != mode.Service() {
		return false
	}
	g.townTrade.ticket.Cancel()
	g.townTrade.treeTicket.Cancel()
	g.townTrade = riverTownTradePanel{open: true, mode: mode, quantity: 1, items: g.s.TownTradeItems(mode)}
	resident := g.s.NearbyAffinityResidentAt(g.townPoseTime())
	before := g.s.ResidentAffinityAt(resident, g.townPoseTime()).Score
	id, _ := g.s.MeetResidentAtCounter()
	after := g.s.ResidentAffinityAt(id, g.townPoseTime()).Score
	if after > before {
		g.townTrade.message = fmt.Sprintf("%s · +%d thiện cảm", r.ResidentOrderName(id), after-before)
		if after/25 > before/25 {
			g.townTrade.message += " · Mẩu chuyện mới!"
		}
		g.say(g.townTrade.message)
	}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
	return true
}
func (g *riverGame) openTownTradeForSeed(c r.Crop) bool {
	if !g.openTownTrade(r.TownBuy) {
		return false
	}
	if c.Valid() {
		g.townTradeChoose(r.SeedItem(c))
	}
	return true
}
func (p *riverTownTradePanel) item() r.FarmItem {
	if p.index < 0 || p.index >= len(p.items) {
		return -1
	}
	return p.items[p.index]
}
func (g *riverGame) townTradeChoose(id r.FarmItem) bool {
	p := &g.townTrade
	at := slices.Index(p.items, id)
	if !p.open || p.trees || p.reviewing || at < 0 {
		return false
	}
	p.index, p.quantity, p.pressed, p.message = at, 1, 0, ""
	return true
}
func (g *riverGame) townTradePreset() int {
	if g.s.UnitEconomyActive() && !g.townTrade.trees {
		return max(10, g.s.ItemYield(g.townTrade.item()))
	}
	return 5
}
func (g *riverGame) townTradeMax() int {
	if g.townTrade.trees {
		return r.MaxTreeStock
	}
	return g.s.QuoteTownTrade(g.townTrade.mode, g.townTrade.item(), 1).Limit
}
func (g *riverGame) townTradeQty(qty int) bool {
	p := &g.townTrade
	if p.trees {
		return g.treeShopQty(qty)
	}
	if !p.open || p.reviewing || p.item() < 0 {
		return false
	}
	limit := g.s.QuoteTownTrade(p.mode, p.item(), 1).Limit
	if limit <= 0 {
		p.quantity = 1
		return false
	}
	p.quantity, p.pressed, p.message = min(max(1, qty), limit), 0, ""
	return true
}
func (g *riverGame) townTradeReview() bool {
	p := &g.townTrade
	if p.trees {
		return g.treeShopReview()
	}
	if !p.open || p.reviewing || p.item() < 0 {
		return false
	}
	q := g.s.QuoteTownTrade(p.mode, p.item(), p.quantity)
	if !q.Ready() {
		p.message = q.Reason
		return false
	}
	p.ticket = g.s.BeginTownTrade(p.mode, p.item(), q.Quantity)
	if p.ticket == nil {
		return false
	}
	p.reviewing, p.confirmFocus, p.pressed, p.message = true, false, 0, ""
	return true
}
func (g *riverGame) townTradeConfirm() bool {
	p := &g.townTrade
	if p.trees {
		return g.treeShopConfirm()
	}
	if !p.open || !p.reviewing || p.ticket == nil {
		return false
	}
	q := p.ticket.Quote()
	ok := g.s.CommitTownTrade(p.ticket)
	p.reviewing, p.confirmFocus, p.pressed, p.ticket = false, false, 0, nil
	if !ok {
		p.message = "Phiếu đã thay đổi. Kiểm tra lại trước khi giao dịch."
		return false
	}
	verb, sign := "mua", "−"
	if p.mode == r.TownSell {
		verb, sign = "bán", "+"
	}
	prev := p.index
	p.items = g.s.TownTradeItems(p.mode)
	p.index = slices.Index(p.items, q.Item)
	if p.index < 0 {
		p.index = max(0, min(prev, len(p.items)-1))
	}
	p.quantity = 1
	p.message = fmt.Sprintf("Đã %s %d × %s. %s%d xu.", verb, q.Quantity, q.Item.Name(), sign, q.Total)
	return true
}
func (g *riverGame) townTradeBack() {
	p := &g.townTrade
	p.ticket.Cancel()
	p.treeTicket.Cancel()
	if p.trees {
		if p.reviewing {
			g.interruptTreeShopInput()
			return
		}
		g.toggleTreeShop()
		return
	}
	if p.reviewing {
		p.reviewing, p.confirmFocus, p.ticket, p.pressed = false, false, nil, 0
		p.message = "Đã hủy phiếu. Xu và túi giữ nguyên."
		return
	}
	*p = riverTownTradePanel{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
}
func (g *riverGame) townTradeNav(dx, dy int) {
	p := &g.townTrade
	if !p.open {
		return
	}
	p.pressed = 0
	if p.reviewing {
		if dx != 0 {
			p.confirmFocus = dx > 0
		}
		return
	}
	if p.trees {
		delta := dy
		if delta == 0 {
			delta = dx
		}
		g.treeShopChoose(p.treeIndex + delta)
		return
	}
	if len(p.items) == 0 {
		return
	}
	next := p.index
	switch {
	case dy != 0:
		next = max(0, min(len(p.items)-1, p.index+2*dy))
	case dx > 0 && p.index%2 == 0 && p.index+1 < len(p.items):
		next++
	case dx < 0 && p.index%2 == 1:
		next--
	}
	if next != p.index {
		g.townTradeChoose(p.items[next])
	}
}
func (g *riverGame) townTradePage(d int) {
	p := &g.townTrade
	if !p.open || p.reviewing || p.trees || len(p.items) == 0 {
		return
	}
	pages := (len(p.items) + townPageSize - 1) / townPageSize
	n := min(max(0, p.index/townPageSize+d), pages-1)
	if n == p.index/townPageSize {
		return
	}
	g.townTradeChoose(p.items[min(n*townPageSize+p.index%townPageSize, len(p.items)-1)])
}
func (g *riverGame) townTradeActivate() {
	p := &g.townTrade
	if p.reviewing {
		if p.confirmFocus {
			g.townTradeConfirm()
		} else {
			g.townTradeBack()
		}
		return
	}
	g.townTradeReview()
}

const (
	ttBack = 1 + iota
	ttPrev
	ttNext
	ttOne
	ttFive
	ttDown
	ttUp
	ttMax
	ttReview
	ttCancel
	ttConfirm
	ttTrees
	ttTreeCell = 200
	ttCell     = 50
)

func townCellBox(i int) box { return box{125 + i%2*238, 224 + i/2*87, 225, 73} }
func townControlBox(id int) box {
	switch id {
	case ttBack:
		return box{1052, 114, 103, 38}
	case ttTrees:
		return box{409, 168, 176, 42}
	case ttPrev:
		return box{123, 498, 105, 40}
	case ttNext:
		return box{475, 498, 110, 40}
	case ttDown:
		return box{660, 375, 62, 40}
	case ttOne:
		return box{731, 375, 66, 40}
	case ttFive:
		return box{806, 375, 66, 40}
	case ttMax:
		return box{881, 375, 152, 40}
	case ttUp:
		return box{1042, 375, 65, 40}
	case ttReview:
		return box{660, 500, 447, 46}
	case ttCancel:
		return box{336, 468, 237, 48}
	case ttConfirm:
		return box{653, 468, 287, 48}
	}
	return box{}
}
func (g *riverGame) townTradeHit(x, y int) int {
	p := &g.townTrade
	if p.trees {
		return g.treeShopHit(x, y)
	}
	if !p.reviewing && p.mode == r.TownBuy && townControlBox(ttTrees).contains(x, y) {
		return ttTrees
	}
	if p.reviewing {
		for _, id := range []int{ttCancel, ttConfirm} {
			if townControlBox(id).contains(x, y) {
				return id
			}
		}
		return 0
	}
	for _, id := range []int{ttBack, ttPrev, ttNext, ttDown, ttUp, ttOne, ttFive, ttMax, ttReview} {
		if !townControlBox(id).contains(x, y) {
			continue
		}
		if id == ttBack {
			return id
		}
		if len(p.items) == 0 {
			return 0
		}
		if id == ttPrev && p.index/townPageSize == 0 || id == ttNext && (p.index/townPageSize+1)*townPageSize >= len(p.items) {
			return 0
		}
		if id == ttReview && !g.s.QuoteTownTrade(p.mode, p.item(), p.quantity).Ready() {
			return 0
		}
		return id
	}
	for i := 0; i < townPageSize; i++ {
		idx := p.index/townPageSize*townPageSize + i
		if idx < len(p.items) && townCellBox(i).contains(x, y) {
			return ttCell + idx
		}
	}
	return 0
}
func (g *riverGame) townTradePointer(x, y int, down, up bool) {
	p := &g.townTrade
	hit := g.townTradeHit(x, y)
	if down {
		p.pressed = hit
	}
	if !up {
		return
	}
	armed := p.pressed
	p.pressed = 0
	if armed == 0 || armed != hit {
		return
	}
	switch hit {
	case ttBack, ttCancel:
		g.townTradeBack()
	case ttTrees:
		g.toggleTreeShop()
	case ttConfirm:
		g.townTradeConfirm()
	case ttReview:
		g.townTradeReview()
	case ttPrev:
		g.townTradePage(-1)
	case ttNext:
		g.townTradePage(1)
	case ttDown:
		g.townTradeQty(p.quantity - 1)
	case ttUp:
		g.townTradeQty(p.quantity + 1)
	case ttOne:
		g.townTradeQty(1)
	case ttFive:
		g.townTradeQty(g.townTradePreset())
	case ttMax:
		if p.trees {
			g.townTradeQty(r.MaxTreeStock)
		} else {
			g.townTradeQty(g.townTradeMax())
		}
	default:
		if p.trees && hit >= ttTreeCell {
			g.treeShopChoose(hit - ttTreeCell)
			return
		}
		if hit >= ttCell {
			g.townTradeChoose(p.items[hit-ttCell])
		}
	}
}
func (g *riverGame) tickTownTrade() {
	p := &g.townTrade
	if !p.open {
		return
	}
	if g.s == nil || !g.s.InTown() || g.s.NearbyTownService() != p.mode.Service() {
		p.ticket.Cancel()
		p.treeTicket.Cancel()
		*p = riverTownTradePanel{}
		return
	}
	if !e.IsFocused() {
		p.pressed = 0
		if p.reviewing {
			g.townTradeBack()
		}
		return
	}
	key := inpututil.IsKeyJustPressed
	if !p.reviewing && p.mode == r.TownBuy && (key(e.KeyTab) || farmPadTap(e.StandardGamepadButtonLeftStick)) {
		g.toggleTreeShop()
		return
	}
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.townTradeBack()
		return
	}
	for _, v := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if key(v.k) || farmPadTap(v.b) {
			g.townTradeNav(v.dx, v.dy)
			return
		}
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		p.pressed = 0
		g.townTradeActivate()
		return
	}
	if !p.reviewing {
		switch {
		case key(e.KeyPageUp) || farmPadTap(e.StandardGamepadButtonFrontTopLeft):
			g.townTradePage(-1)
			return
		case key(e.KeyPageDown) || farmPadTap(e.StandardGamepadButtonFrontTopRight):
			g.townTradePage(1)
			return
		case key(e.KeyMinus) || farmPadTap(e.StandardGamepadButtonFrontBottomLeft):
			g.townTradeQty(p.quantity - 1)
			return
		case key(e.KeyEqual) || farmPadTap(e.StandardGamepadButtonFrontBottomRight):
			g.townTradeQty(p.quantity + 1)
			return
		case key(e.KeyEnd) || farmPadTap(e.StandardGamepadButtonRightTop):
			if p.trees {
				g.townTradeQty(r.MaxTreeStock)
			} else {
				g.townTradeQty(g.townTradeMax())
			}
			return
		case key(e.Key1):
			g.townTradeQty(1)
			return
		case key(e.Key5):
			g.townTradeQty(g.townTradePreset())
			return
		}
	}
	mx, my := e.CursorPosition()
	g.townTradePointer(mx, my, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}
