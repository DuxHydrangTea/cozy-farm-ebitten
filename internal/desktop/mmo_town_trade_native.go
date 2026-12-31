//go:build !js

package desktop

import (
	"fmt"
	"math"
	"slices"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// D1 modal contains detached presentation values only, never an offline
// TownTradeTicket or State mutation. Native price/limit queries use the
// verified private snapshot plus exact current authoritative town self pose.
type mmoTownShop struct {
	open                     bool
	mode                     r.TownTradeMode
	venue                    string
	items                    []r.FarmItem
	index, quantity, pressed int
	review                   *mmoTownTradeReview
	confirmFocus             bool
	afterStopSeq             uint64
	message                  string
	special                  string
	serviceChoices           [3]int
	serviceReview            *mmoTownServiceReview
}
type mmoTownTradeReview struct {
	quote                 r.TownTradeQuote
	owner                 mmoCommandOwner
	revision              int64
	stream, lease         uint64
	channel, actor, venue string
}

func (p *mmoTownShop) item() r.FarmItem {
	if p.index < 0 || p.index >= len(p.items) {
		return -1
	}
	return p.items[p.index]
}
func (p *mmoTownShop) afterCommit(message string) {
	if p.open {
		p.review = nil
		p.serviceReview = nil
		p.confirmFocus = false
		p.pressed = 0
		p.quantity = 1
		p.message = message
	}
}
func (p *mmoTownShop) interrupt() {
	p.review = nil
	p.serviceReview = nil
	p.confirmFocus = false
	p.pressed = 0
}
func (p *mmoTownShop) choose(i int) {
	if i < 0 || i >= len(p.items) || p.review != nil {
		return
	}
	p.index = i
	p.quantity = 1
	p.pressed = 0
	p.message = ""
}
func (p *mmoTownDirectionPump) stopped() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.desired == protocol.DirectionStop
}

// Current exact local stream and server lease; a fresh idle self frame is a
// genuine server pose, not an ACK that a stop input has been consumed. Town
// protocol has no such ACK. The server validates actual reach at commit.
func (g *mmoShell) townCommandProjection() (*r.State, bool) {
	t := &g.town
	if g.inputFocusBlocked || t.mode != "town" || t.conn == nil || !t.hasFrame || t.panel == nil || t.panel.open || !t.pump.stopped() || g.preview == nil || g.preview.s == nil || !g.loaded.Farm.ModeCommandsBound || g.loaded.Farm.FarmID != g.auth.FarmID || g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != g.auth.FarmID {
		return nil, false
	}
	lease, ok := t.conn.FishingModeLease()
	if !ok || lease.TownGeneration == 0 || t.frame.Generation != t.conn.Generation() || t.frame.Snapshot.ChannelID != t.joined.ChannelID || t.frame.Self.PublicActorID != t.joined.PublicActorID || t.frame.Self.Motion != protocol.MotionIdle || !freshTownFrame(time.Now(), t.frame) {
		return nil, false
	}
	return mmoTownProjection(g.preview.s, t.frame)
}
func (g *mmoShell) townShopMode() (r.TownTradeMode, string, bool) {
	s, ok := g.townCommandProjection()
	if !ok || s.NearTravel() {
		return 0, "", false
	}
	v := s.NearbyVenue()
	if v == "seed-house" && s.NearbyTownService() == "seed_shop" {
		return r.TownBuy, v, true
	}
	if v == "produce-hall" && s.NearbyTownService() == "produce_market" {
		return r.TownSell, v, true
	}
	return 0, "", false
}
func (g *mmoShell) openMMOTownShop() bool {
	if g.pending != nil || g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.shipping.open || g.townDirection() != protocol.DirectionStop {
		return false
	}
	if _, ok := g.api.(client.ModeCommandAPI); !ok {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	mode, venue, ok := g.townShopMode()
	if !ok {
		s, live := g.townCommandProjection()
		if !live || s.NearTravel() || (!s.AtForge() && !s.AtKitchen()) {
			return false
		}
		special := "forge"
		if s.AtKitchen() {
			special = "kitchen"
		}
		g.townShop = mmoTownShop{open: true, special: special, venue: s.NearbyVenue(), quantity: 1, afterStopSeq: g.town.frame.Snapshot.Sequence}
		g.town.requireNeutral = true
		g.notice = ""
		return true
	}
	s, _ := g.townCommandProjection()
	g.townShop = mmoTownShop{open: true, mode: mode, venue: venue, items: s.TownTradeItems(mode), quantity: 1, afterStopSeq: g.town.frame.Snapshot.Sequence}
	g.town.requireNeutral = true
	g.notice = ""
	return true
}
func (g *mmoShell) closeMMOTownShop() {
	g.townShop = mmoTownShop{}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
}
func (g *mmoShell) townShopProjection() (*r.State, bool) {
	s, ok := g.townCommandProjection()
	p := &g.townShop
	if !ok || !p.open || s.NearTravel() || s.NearbyVenue() != p.venue || s.NearbyTownService() != p.mode.Service() {
		return nil, false
	}
	return s, true
}
func (g *mmoShell) townShopLocked() bool {
	return g.pending != nil || g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.inputFocusBlocked
}
func (g *mmoShell) refreshTownShopItems(s *r.State) {
	p := &g.townShop
	item := p.item()
	p.items = s.TownTradeItems(p.mode)
	idx := slices.Index(p.items, item)
	if idx < 0 {
		idx = max(0, min(p.index, len(p.items)-1))
		p.interrupt()
		p.quantity = 1
	}
	p.index = idx
	if p.review == nil && p.item() >= 0 {
		limit := min(math.MaxInt32, s.QuoteTownTrade(p.mode, p.item(), 1).Limit)
		if limit > 0 {
			p.quantity = min(max(1, p.quantity), limit)
		}
	}
}
func (g *mmoShell) townShopQty(s *r.State, n int) {
	p := &g.townShop
	if p.review != nil || p.item() < 0 {
		return
	}
	limit := min(math.MaxInt32, s.QuoteTownTrade(p.mode, p.item(), 1).Limit)
	if limit > 0 {
		p.quantity = min(max(n, 1), limit)
		p.message = ""
	}
}
func (g *mmoShell) townShopQuote(s *r.State) (r.TownTradeQuote, bool) {
	p := &g.townShop
	q := s.QuoteTownTrade(p.mode, p.item(), p.quantity)
	return q, q.Ready() && q.Quantity == p.quantity && q.Quantity <= math.MaxInt32 && q.Venue == p.venue
}
func (g *mmoShell) reviewMMOTownShop() bool {
	p := &g.townShop
	if !p.open || p.review != nil || g.townShopLocked() || g.townDirection() != protocol.DirectionStop || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		return false
	}
	s, ok := g.townShopProjection()
	if !ok {
		return false
	}
	q, ok := g.townShopQuote(s)
	if !ok {
		p.message = q.Reason
		return false
	}
	lease, ok := g.town.conn.FishingModeLease()
	if !ok {
		return false
	}
	p.review = &mmoTownTradeReview{quote: q, owner: g.commandOwner(), revision: g.loaded.Farm.Revision, stream: g.town.conn.Generation(), lease: lease.TownGeneration, channel: g.town.joined.ChannelID, actor: g.town.joined.PublicActorID, venue: p.venue}
	p.confirmFocus = false
	p.pressed = 0
	p.message = ""
	return true
}
func (g *mmoShell) confirmMMOTownShop() bool {
	p := &g.townShop
	if p.review == nil || g.townShopLocked() || g.townDirection() != protocol.DirectionStop {
		return false
	}
	old := *p.review
	s, ok := g.townShopProjection()
	if !ok {
		p.interrupt()
		return false
	}
	lease, live := g.town.conn.FishingModeLease()
	q, ready := g.townShopQuote(s)
	if !live || !ready || old.quote != q || old.owner != g.commandOwner() || old.revision != g.loaded.Farm.Revision || old.stream != g.town.conn.Generation() || old.lease != lease.TownGeneration || old.channel != g.town.joined.ChannelID || old.actor != g.town.joined.PublicActorID || old.venue != p.venue {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại trước khi gửi."
		return false
	}
	mode := "buy"
	if p.mode == r.TownSell {
		mode = "sell"
	}
	req, err := client.NewNonToolCommand(old.revision, protocol.CommandTownTrade, protocol.TownTradePayload{Mode: mode, ItemID: int(q.Item), Quantity: q.Quantity})
	if err != nil {
		p.interrupt()
		return false
	}
	p.interrupt()
	g.sendTownCommand(req)
	if g.pending == nil {
		p.message = "Chưa gửi được. Xem lại phiếu."
		return false
	}
	p.message = "Đang chờ server xác nhận…"
	return true
}
func (g *mmoShell) townShopHit(x, y int) int {
	p := &g.townShop
	if p.review == nil && townControlBox(ttTrees).contains(x, y) {
		return ttTrees
	}
	if p.review != nil {
		for _, id := range []int{ttCancel, ttConfirm} {
			if townControlBox(id).contains(x, y) {
				return id
			}
		}
		return 0
	}
	for _, id := range []int{ttBack, ttPrev, ttNext, ttDown, ttOne, ttFive, ttMax, ttUp, ttReview} {
		if townControlBox(id).contains(x, y) {
			return id
		}
	}
	for i := 0; i < townPageSize; i++ {
		idx := p.index/townPageSize*townPageSize + i
		if idx < len(p.items) && townCellBox(i).contains(x, y) {
			return ttCell + idx
		}
	}
	return 0
}
func (g *mmoShell) townShopClick(s *r.State, id int) {
	p := &g.townShop
	if id == ttBack {
		g.closeMMOTownShop()
		return
	}
	if id == ttCancel {
		p.interrupt()
		return
	}
	if p.review != nil {
		if id == ttConfirm {
			g.confirmMMOTownShop()
		}
		return
	}
	switch id {
	case ttTrees:
		g.toggleMMOTreeShop()
	case ttPrev:
		p.choose(max(0, p.index-townPageSize))
	case ttNext:
		p.choose(min(len(p.items)-1, p.index+townPageSize))
	case ttDown:
		g.townShopQty(s, p.quantity-1)
	case ttUp:
		g.townShopQty(s, p.quantity+1)
	case ttOne:
		g.townShopQty(s, 1)
	case ttFive:
		g.townShopQty(s, max(10, s.ItemYield(p.item())))
	case ttMax:
		g.townShopQty(s, s.QuoteTownTrade(p.mode, p.item(), 1).Limit)
	case ttReview:
		g.reviewMMOTownShop()
	default:
		if id >= ttCell {
			p.choose(id - ttCell)
		}
	}
}
func (g *mmoShell) updateMMOTownShop() bool {
	p := &g.townShop
	if !p.open {
		return false
	}
	if p.special != "" {
		return g.updateMMOTownService()
	}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	if g.townShopLocked() {
		p.pressed = 0
		return true
	}
	s, ok := g.townShopProjection()
	if !ok {
		g.closeMMOTownShop()
		g.notice = "Quầy hoặc vị trí đã đổi."
		return true
	}
	g.refreshTownShopItems(s)
	key := g.controls.tap
	if key(e.KeyEscape) || g.controls.padTap(e.StandardGamepadButtonRightRight) || g.controls.mouseTap(e.MouseButtonRight) {
		if p.review != nil {
			p.interrupt()
		} else {
			g.closeMMOTownShop()
		}
		return true
	}
	if p.review != nil {
		if key(e.KeyArrowLeft) || g.controls.padTap(e.StandardGamepadButtonLeftLeft) {
			p.confirmFocus = false
		}
		if key(e.KeyArrowRight) || g.controls.padTap(e.StandardGamepadButtonLeftRight) {
			p.confirmFocus = true
		}
		if key(e.KeyEnter) || key(e.KeySpace) || g.controls.padTap(e.StandardGamepadButtonRightBottom) {
			if p.confirmFocus {
				g.confirmMMOTownShop()
			} else {
				p.interrupt()
			}
			return true
		}
	} else {
		switch {
		case key(e.KeyTab):
			g.toggleMMOTreeShop()
			return true
		case key(e.KeyArrowLeft) || g.controls.padTap(e.StandardGamepadButtonLeftLeft):
			if p.index%2 == 1 {
				p.choose(p.index - 1)
			}
			return true
		case key(e.KeyArrowRight) || g.controls.padTap(e.StandardGamepadButtonLeftRight):
			if p.index%2 == 0 {
				p.choose(p.index + 1)
			}
			return true
		case key(e.KeyArrowUp) || g.controls.padTap(e.StandardGamepadButtonLeftTop):
			p.choose(max(0, p.index-2))
			return true
		case key(e.KeyArrowDown) || g.controls.padTap(e.StandardGamepadButtonLeftBottom):
			p.choose(min(len(p.items)-1, p.index+2))
			return true
		case key(e.KeyPageUp) || g.controls.padTap(e.StandardGamepadButtonFrontTopLeft):
			g.townShopClick(s, ttPrev)
			return true
		case key(e.KeyPageDown) || g.controls.padTap(e.StandardGamepadButtonFrontTopRight):
			g.townShopClick(s, ttNext)
			return true
		case key(e.KeyMinus) || g.controls.padTap(e.StandardGamepadButtonFrontBottomLeft):
			g.townShopClick(s, ttDown)
			return true
		case key(e.KeyEqual) || g.controls.padTap(e.StandardGamepadButtonFrontBottomRight):
			g.townShopClick(s, ttUp)
			return true
		case key(e.KeyEnd) || g.controls.padTap(e.StandardGamepadButtonRightTop):
			g.townShopClick(s, ttMax)
			return true
		case key(e.KeyDigit1):
			g.townShopClick(s, ttOne)
			return true
		case key(e.KeyDigit5):
			g.townShopClick(s, ttFive)
			return true
		case key(e.KeyEnter) || key(e.KeySpace) || g.controls.padTap(e.StandardGamepadButtonRightBottom):
			g.reviewMMOTownShop()
			return true
		}
	}
	x, y := g.controls.x, g.controls.y
	hit := g.townShopHit(x, y)
	if g.controls.mouseTap(e.MouseButtonLeft) {
		p.pressed = hit
	}
	if g.controls.mouseRelease(e.MouseButtonLeft) {
		armed := p.pressed
		p.pressed = 0
		if armed != 0 && armed == hit {
			g.townShopClick(s, hit)
		}
	}
	return true
}

func (g *mmoShell) drawMMOTownShop(dst *e.Image) {
	p := &g.townShop
	if !p.open || g.preview == nil {
		return
	}
	if p.special != "" {
		g.drawMMOTownService(dst)
		return
	}
	s, ok := mmoTownProjection(g.preview.s, g.town.frame)
	if !ok {
		return
	}
	u := g.ui
	accent := farmGreen
	title, section, verb := "Liên · Tiệm hạt giống", "Hạt giống & thức ăn", "mua"
	if p.mode == r.TownSell {
		title, section, verb = "Hải · Chợ nông sản", "Hàng trong túi", "bán"
		accent = rgb{108, 70, 47, 255}
	}
	locked := g.townShopLocked()
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 155})
	bevel(dst, 98, 90, 1084, 535, farmCream)
	fill(dst, 108, 100, 1064, 65, accent)
	u.label(dst, 128, 108, title, 31, farmCream)
	u.fitLabel(dst, 700, 122, 332, fmt.Sprintf("Ví server: %d xu", s.Coins), 22, farmCream)
	button := func(id int, label string, focus, enabled bool) {
		g.preview.drawTradeButton(dst, id, label, focus, enabled && !locked, accent)
	}
	button(ttBack, "Đóng", false, true)
	u.label(dst, 125, 176, section, 23, accent)
	if p.mode == r.TownBuy {
		button(ttTrees, "Cây gỗ · Tab", false, p.review == nil)
	} else {
		button(ttTrees, "Đơn hàng · Tab", false, p.review == nil)
	}
	u.label(dst, 661, 176, "Giao dịch server", 23, accent)
	if p.item() < 0 {
		fill(dst, 125, 224, 460, 255, invLight)
		u.fitLabel(dst, 148, 281, 404, "Túi chưa có hàng bán ở quầy.", 24, bark)
		u.fitLabel(dst, 148, 338, 404, "Giỏ giao hàng và kho không được bán tại đây.", 18, farmMuted)
	} else {
		start := p.index / townPageSize * townPageSize
		for row := 0; row < townPageSize && start+row < len(p.items); row++ {
			i := start + row
			id := p.items[i]
			b := townCellBox(row)
			x, y := float64(b.x), float64(b.y)
			bg, edge := invLight, farmLine
			if i == p.index {
				bg, edge = rgb{241, 226, 172, 255}, accent
			}
			fill(dst, x, y, float64(b.w), float64(b.h), bg)
			border(dst, x, y, float64(b.w), float64(b.h), 2, edge)
			g.preview.farmIcon(dst, id, x+30, y+37)
			u.fitLabel(dst, x+57, y+12, 158, id.Name(), 19, bark)
			u.fitLabel(dst, x+57, y+43, 158, fmt.Sprintf("%d xu · Túi %d", s.TownUnitPrice(p.mode, id), s.BagQty(id)), 15, farmMuted)
		}
		button(ttPrev, "‹ Trước", false, start > 0)
		button(ttNext, "Sau ›", false, start+townPageSize < len(p.items))
		u.center(dst, 352, 505, fmt.Sprintf("%d / %d", start/townPageSize+1, (len(p.items)+townPageSize-1)/townPageSize), 19, farmMuted)
		q, ready := g.townShopQuote(s)
		g.preview.farmIcon(dst, p.item(), 689, 246)
		u.fitLabel(dst, 723, 225, 379, p.item().Name(), 25, bark)
		u.fitLabel(dst, 662, 276, 444, fmt.Sprintf("Đơn giá %d xu · Túi %d", q.Unit, q.BagBefore), 18, farmMuted)
		u.fitLabel(dst, 662, 311, 444, fmt.Sprintf("Tối đa %d · Chọn %d", min(q.Limit, math.MaxInt32), p.quantity), 20, accent)
		button(ttDown, "−", false, p.quantity > 1)
		button(ttOne, "×1", false, q.Limit > 0)
		button(ttFive, fmt.Sprintf("×%d", max(10, s.ItemYield(p.item()))), false, q.Limit > 0)
		button(ttMax, "Tối đa", false, q.Limit > 0)
		button(ttUp, "+", false, p.quantity < q.Limit)
		if ready {
			money := "Cần trả"
			if p.mode == r.TownSell {
				money = "Nhận"
			}
			u.fitLabel(dst, 662, 432, 445, fmt.Sprintf("%s %d xu · Dự kiến ví %d", money, q.Total, q.WalletAfter), 21, bark)
			u.fitLabel(dst, 662, 467, 445, fmt.Sprintf("Túi dự kiến: %d", q.BagAfter), 17, farmMuted)
		} else {
			u.fitLabel(dst, 662, 438, 443, q.Reason, 19, clay)
		}
		button(ttReview, "Xem phiếu "+verb, false, ready && g.town.frame.Snapshot.Sequence > p.afterStopSeq)
	}
	msg := p.message
	if locked {
		msg = g.notice
		if msg == "" {
			msg = "Đang xác nhận server…"
		}
	}
	if msg == "" {
		if g.notice != "" {
			msg = g.notice
		} else {
			msg = "Chưa đổi xu/túi đến khi server xác nhận. Chỉ hàng trong túi."
		}
	}
	u.fitLabel(dst, 125, 558, 988, msg, 18, accent)
	u.fitLabel(dst, 125, 594, 1010, "Mũi tên: chọn · PgUp/PgDn: trang · −/+ số lượng · End: tối đa · Enter: xem phiếu · Esc: đóng", 15, farmMuted)
	if p.review != nil {
		q := p.review.quote
		fill(dst, 0, 0, 1280, 720, rgb{13, 24, 20, 182})
		bevel(dst, 301, 164, 679, 375, farmCream)
		fill(dst, 312, 174, 657, 58, accent)
		u.label(dst, 336, 183, "Xác nhận "+verb+" · server", 28, farmCream)
		g.preview.farmIcon(dst, q.Item, 362, 274)
		u.fitLabel(dst, 405, 254, 527, fmt.Sprintf("%d × %s", q.Quantity, q.Item.Name()), 27, bark)
		u.fitLabel(dst, 339, 307, 601, fmt.Sprintf("%d xu/món · Tổng %d xu", q.Unit, q.Total), 21, accent)
		u.fitLabel(dst, 339, 354, 601, fmt.Sprintf("Ví dự kiến: %d → %d", q.WalletBefore, q.WalletAfter), 20, bark)
		u.fitLabel(dst, 339, 390, 601, fmt.Sprintf("Túi dự kiến: %d → %d", q.BagBefore, q.BagAfter), 20, bark)
		u.fitLabel(dst, 339, 430, 601, "Server kiểm tra lại quầy, số lượng và phiên hiện tại.", 15, farmMuted)
		button(ttCancel, "Quay lại", !p.confirmFocus, true)
		button(ttConfirm, "Xác nhận "+verb, p.confirmFocus, true)
	}
}
