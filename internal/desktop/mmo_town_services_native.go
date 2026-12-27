//go:build !js

package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Typed presentation only. Never retain an offline transaction ticket or
// modify the private snapshot while quoting.
type mmoTownServiceQuote struct {
	kind                                                                    protocol.CommandType
	id, name, note, reason                                                  string
	qty, limit, coinsBefore, coinsAfter, stockBefore, stockAfter, wood, ore int
	choices                                                                 [3]int
	choiceCount                                                             int
	jobID                                                                   uint64
	proof                                                                   [32]byte
	details                                                                 [3]string
	ready                                                                   bool
}
type mmoTownServiceReview struct {
	quote                 mmoTownServiceQuote
	owner                 mmoCommandOwner
	revision              int64
	stream, lease         uint64
	channel, actor, venue string
}

func (g *mmoShell) toggleMMOTreeShop() {
	p := &g.townShop
	if !p.open || p.review != nil || p.serviceReview != nil || g.townShopLocked() {
		return
	}
	s, ok := g.townCommandProjection()
	if !ok || s.NearTravel() || s.NearbyVenue() != p.venue {
		return
	}
	switch {
	case s.NearbyVenue() == "seed-house" && s.NearbyTownService() == "seed_shop":
		if p.special == "trees" {
			p.special = ""
			p.items = s.TownTradeItems(r.TownBuy)
		} else {
			p.special = "trees"
		}
	case s.AtResidentOrderBoard():
		if p.special == "orders" {
			p.special = ""
			p.items = s.TownTradeItems(r.TownSell)
		} else {
			p.special = "orders"
		}
	case s.AtKitchen():
		switch p.special {
		case "kitchen":
			p.special = "kitchen_collect"
		case "kitchen_collect":
			p.special = "orders"
		default:
			p.special = "kitchen"
		}
	default:
		return
	}
	p.serviceChoices = [3]int{}

	p.index, p.quantity, p.pressed, p.afterStopSeq = 0, 1, 0, g.town.frame.Snapshot.Sequence
	p.message = ""
}
func (g *mmoShell) townServiceProjection() (*r.State, bool) {
	p := &g.townShop
	s, ok := g.townCommandProjection()
	if !ok || !p.open || s.NearTravel() || s.NearbyVenue() != p.venue {
		return nil, false
	}
	switch p.special {
	case "trees":
		return s, s.NearbyVenue() == "seed-house" && s.NearbyTownService() == "seed_shop"
	case "forge":
		return s, s.AtForge()
	case "orders":
		return s, s.AtResidentOrderBoard() || s.AtKitchen()
	case "kitchen", "kitchen_collect":
		return s, s.AtKitchen()
	}
	return nil, false
}
func mmoTownServiceRows(s *r.State, kind string) int {
	if kind == "trees" {
		return len(s.TreeCatalog())
	}
	if kind == "forge" {
		return len(forgeTools)
	}
	switch kind {
	case "orders":
		return len(mmoResidentOrderRows(s))
	case "kitchen":
		return len(r.KitchenRecipes())
	case "kitchen_collect":
		return len(s.KitchenJobs())
	}
	return 0
}
func quoteMMOTownService(s *r.State, kind string, index, qty int) mmoTownServiceQuote {
	return quoteMMOTownServiceChoices(s, kind, index, qty, [3]int{})
}
func quoteMMOTownServiceChoices(s *r.State, kind string, index, qty int, choices [3]int) mmoTownServiceQuote {
	q := mmoTownServiceQuote{qty: qty, reason: "Không có dịch vụ hợp lệ"}
	if s == nil || !s.InTown() || s.NearTravel() || index < 0 || index >= mmoTownServiceRows(s, kind) {
		return q
	}
	q.coinsBefore, q.coinsAfter = s.Coins, s.Coins
	switch kind {
	case "trees":
		sp := s.TreeCatalog()[index]
		q.kind, q.id, q.name = protocol.CommandTreeBuy, sp.ID, sp.Name
		q.note = fmt.Sprintf("Kho giống riêng · %d gỗ khi chặt", sp.WoodYield)
		q.stockBefore, q.stockAfter = s.TreeStock(sp.ID), s.TreeStock(sp.ID)
		if sp.UnitPrice <= 0 {
			return q
		}
		q.limit = max(0, min(math.MaxInt32, r.MaxTreeStock-q.stockBefore, s.Coins/sp.UnitPrice))
		native, err := s.QuoteTreeAction(r.TreeActionRequest{Action: r.TreeBuy, Species: sp.ID, Quantity: qty})
		q.reason = native.Reason
		if err == nil && native.Ready && qty >= 1 && qty <= q.limit && native.Request.Quantity == qty {
			q.coinsAfter, q.stockAfter, q.ready = native.CoinsAfter, native.StockAfter, true
		}
	case "forge":
		ft := forgeTools[index]
		q.kind, q.id, q.name, q.note = protocol.CommandForgeUpgrade, string(ft.id), ft.name, ft.benefit
		q.stockBefore, q.stockAfter = int(s.ToolUpgrades.Tier(ft.id)), int(s.ToolUpgrades.Tier(ft.id))
		if !s.AtForge() || qty != 1 {
			return q
		}
		offer, err := s.ToolUpgradeOffer(s.ToolUpgrades, r.DefaultToolUpgradeCatalog(), ft.id)
		if err != nil {
			q.reason = forgeError(err)
			return q
		}
		q.wood, q.ore = offer.Price.Wood, offer.Price.Ore
		q.coinsAfter = s.Coins - offer.Price.Coins
		q.stockAfter = int(offer.Tier)
		if s.Coins < offer.Price.Coins || s.Wood < q.wood || s.BagQty(r.OreItem) < q.ore {
			q.reason = "Thiếu xu, gỗ hoặc quặng"
			return q
		}
		q.limit, q.ready, q.reason = 1, true, ""
	}
	if kind == "orders" || kind == "kitchen" || kind == "kitchen_collect" {
		return quoteMMOTownFood(s, kind, index, qty, choices)
	}
	return q
}

func (g *mmoShell) reviewMMOTownService() bool {
	p := &g.townShop
	if p.serviceReview != nil || g.townShopLocked() || townDirection() != protocol.DirectionStop || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		return false
	}
	s, ok := g.townServiceProjection()
	if !ok {
		return false
	}
	q := quoteMMOTownServiceChoices(s, p.special, p.index, p.quantity, p.serviceChoices)
	if !q.ready || !validateMMOKitchenQuote(s, q) {
		p.message = q.reason
		if p.message == "" {
			p.message = "Bếp hoặc túi chưa sẵn sàng."
		}
		return false
	}
	lease, ok := g.town.conn.FishingModeLease()
	if !ok {
		return false
	}
	p.serviceReview = &mmoTownServiceReview{quote: q, owner: g.commandOwner(), revision: g.loaded.Farm.Revision, stream: g.town.conn.Generation(), lease: lease.TownGeneration, channel: g.town.joined.ChannelID, actor: g.town.joined.PublicActorID, venue: p.venue}
	p.confirmFocus, p.pressed, p.message = false, 0, ""
	return true
}
func (g *mmoShell) confirmMMOTownService() bool {
	p := &g.townShop
	if p.serviceReview == nil || g.townShopLocked() || townDirection() != protocol.DirectionStop {
		return false
	}
	old := *p.serviceReview
	s, ok := g.townServiceProjection()
	if !ok {
		p.interrupt()
		return false
	}
	lease, live := g.town.conn.FishingModeLease()
	q := quoteMMOTownServiceChoices(s, p.special, p.index, p.quantity, p.serviceChoices)
	if !live || !q.ready || !validateMMOKitchenQuote(s, q) || q != old.quote || old.owner != g.commandOwner() || old.revision != g.loaded.Farm.Revision || old.stream != g.town.conn.Generation() || old.lease != lease.TownGeneration || old.channel != g.town.joined.ChannelID || old.actor != g.town.joined.PublicActorID || old.venue != p.venue {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại trước khi gửi."
		return false
	}
	var req protocol.CommandRequest
	var err error
	switch q.kind {
	case protocol.CommandTreeBuy:
		req, err = client.NewNonToolCommand(old.revision, q.kind, protocol.TreeBuyPayload{Species: q.id, Quantity: q.qty})
	case protocol.CommandForgeUpgrade:
		req, err = client.NewNonToolCommand(old.revision, q.kind, protocol.ForgeUpgradePayload{Tool: q.id})
	case protocol.CommandResidentDelivery:
		req, err = client.NewNonToolCommand(old.revision, q.kind, protocol.ResidentDeliveryPayload{OfferID: q.id})
	case protocol.CommandKitchenStart:
		req, err = client.NewNonToolCommand(old.revision, q.kind, protocol.KitchenStartPayload{RecipeID: q.id, Choices: append([]int(nil), q.choices[:q.choiceCount]...), Batches: q.qty})
	case protocol.CommandKitchenCollect:
		req, err = client.NewNonToolCommand(old.revision, q.kind, protocol.KitchenCollectPayload{JobID: q.jobID})
	default:
		return false
	}
	p.interrupt()
	if err != nil {
		return false
	}
	g.sendTownCommand(req)
	if g.pending == nil {
		p.message = "Chưa gửi được. Xem lại phiếu."
		return false
	}
	p.message = "Đang chờ server xác nhận…"
	return true
}
func (g *mmoShell) serviceClick(s *r.State, id int) {
	p := &g.townShop
	if p.serviceReview != nil {
		if id == ttCancel {
			p.interrupt()
		} else if id == ttConfirm {
			g.confirmMMOTownService()
		}
		return
	}
	q := quoteMMOTownServiceChoices(s, p.special, p.index, 1, p.serviceChoices)
	switch id {
	case ttBack:
		g.closeMMOTownShop()
	case ttTrees:
		g.toggleMMOTreeShop()
	case ttReview:
		g.reviewMMOTownService()
	case ttPrev:
		p.index, p.quantity, p.serviceChoices = max(0, p.index-3), 1, [3]int{}
	case ttNext:
		p.index, p.quantity, p.serviceChoices = max(0, min(mmoTownServiceRows(s, p.special)-1, p.index+3)), 1, [3]int{}
	case ttDown:
		p.quantity = max(1, p.quantity-1)
	case ttOne:
		p.quantity = 1
	case ttFive:
		p.quantity = max(1, min(5, q.limit))
	case ttMax:
		p.quantity = max(1, q.limit)
	case ttUp:
		p.quantity = max(1, min(q.limit, p.quantity+1))
	default:
		if id >= ttChoiceBase && id < ttChoiceBase+3 {
			g.cycleMMOKitchenChoice(s, id-ttChoiceBase)
			return
		}
		if n := id - ttTreeCell; n >= 0 && n < mmoTownServiceRows(s, p.special) {
			p.index, p.quantity, p.serviceChoices = n, 1, [3]int{}
		}
	}
}
func (g *mmoShell) updateMMOTownService() bool {
	p := &g.townShop
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	if g.townShopLocked() {
		p.pressed = 0
		return true
	}
	s, ok := g.townServiceProjection()
	if !ok {
		g.closeMMOTownShop()
		g.notice = "Quầy hoặc vị trí đã đổi."
		return true
	}
	if p.serviceReview == nil && p.index >= mmoTownServiceRows(s, p.special) {
		p.index, p.quantity, p.serviceChoices = max(0, mmoTownServiceRows(s, p.special)-1), 1, [3]int{}
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.serviceReview != nil {
			p.interrupt()
		} else {
			g.closeMMOTownShop()
		}
		return true
	}
	if p.serviceReview != nil {
		if key(e.KeyArrowLeft) || farmPadTap(e.StandardGamepadButtonLeftLeft) {
			p.confirmFocus = false
		}
		if key(e.KeyArrowRight) || farmPadTap(e.StandardGamepadButtonLeftRight) {
			p.confirmFocus = true
		}
		if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
			if p.confirmFocus {
				g.confirmMMOTownService()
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
		case key(e.KeyArrowUp) || key(e.KeyArrowLeft) || farmPadTap(e.StandardGamepadButtonLeftTop):
			p.index, p.quantity, p.serviceChoices = max(0, p.index-1), 1, [3]int{}
			return true
		case key(e.KeyArrowDown) || key(e.KeyArrowRight) || farmPadTap(e.StandardGamepadButtonLeftBottom):
			p.index, p.quantity, p.serviceChoices = max(0, min(mmoTownServiceRows(s, p.special)-1, p.index+1)), 1, [3]int{}
			return true
		case key(e.Key1):
			g.cycleMMOKitchenChoice(s, 0)
			return true
		case key(e.Key2):
			g.cycleMMOKitchenChoice(s, 1)
			return true
		case key(e.Key3):
			g.cycleMMOKitchenChoice(s, 2)
			return true
		case key(e.KeyPageUp):
			g.serviceClick(s, ttPrev)
			return true
		case key(e.KeyPageDown):
			g.serviceClick(s, ttNext)
			return true
		case key(e.KeyMinus):
			g.serviceClick(s, ttDown)
			return true
		case key(e.KeyEqual):
			g.serviceClick(s, ttUp)
			return true
		case key(e.KeyEnd):
			g.serviceClick(s, ttMax)
			return true
		case key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom):
			g.reviewMMOTownService()
			return true
		}
	}
	x, y := e.CursorPosition()
	hit := 0
	ids := []int{ttCancel, ttConfirm}
	if p.serviceReview == nil {
		ids = []int{ttBack, ttReview}
		if p.special != "forge" {
			ids = append(ids, ttTrees)
		}
		if p.special == "trees" || p.special == "kitchen" {
			ids = append(ids, ttDown, ttOne, ttFive, ttMax, ttUp)
		}
		if p.special == "orders" || p.special == "kitchen" || p.special == "kitchen_collect" {
			ids = append(ids, ttPrev, ttNext)
		}
	}
	for _, id := range ids {
		if townControlBox(id).contains(x, y) {
			hit = id
		}
	}
	if p.serviceReview == nil {
		start := max(0, p.index/3*3)
		for i := 0; i < 3 && start+i < mmoTownServiceRows(s, p.special); i++ {
			if treeShopRow(i).contains(x, y) {
				hit = ttTreeCell + start + i
			}
		}
		if p.special == "kitchen" {
			for i := 0; i < 3; i++ {
				if townKitchenChoiceBox(i).contains(x, y) {
					hit = ttChoiceBase + i
				}
			}
		}
	}
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		p.pressed = hit
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		armed := p.pressed
		p.pressed = 0
		if armed != 0 && armed == hit {
			g.serviceClick(s, hit)
		}
	}
	return true
}

func (g *mmoShell) drawMMOTownService(dst *e.Image) {
	p, u := &g.townShop, g.ui
	if p.special == "orders" || p.special == "kitchen" || p.special == "kitchen_collect" {
		g.drawMMOTownFood(dst)
		return
	}
	s, ok := mmoTownProjection(g.preview.s, g.town.frame)
	if !ok {
		return
	}
	title, section := "Liên · Giống cây gỗ", "Kho riêng theo loài"
	accent := farmGreen
	if p.special == "forge" {
		title, section = "Sơn · Lò rèn phố Đông", "Nâng cấp rìu / cuốc"
		accent = rgb{105, 70, 49, 255}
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
	if p.special == "trees" {
		button(ttTrees, "Hạt giống · Tab", false, true)
	}
	u.label(dst, 125, 176, section, 23, accent)
	u.label(dst, 661, 176, "Phiếu giao dịch server", 23, accent)
	for i := 0; i < mmoTownServiceRows(s, p.special); i++ {
		q := quoteMMOTownService(s, p.special, i, 1)
		b := treeShopRow(i)
		x, y := float64(b.x), float64(b.y)
		bg, edge := invLight, farmLine
		if i == p.index {
			bg, edge = rgb{241, 226, 172, 255}, accent
		}
		fill(dst, x, y, float64(b.w), float64(b.h), bg)
		border(dst, x, y, float64(b.w), float64(b.h), 2, edge)
		if p.special == "trees" {
			g.preview.drawTreeShopIcon(dst, q.id, x+39, y+37)
		} else if im := g.preview.art[forgeTools[i].icon]; im != nil {
			op := &e.DrawImageOptions{Filter: e.FilterNearest}
			op.GeoM.Scale(2, 2)
			op.GeoM.Translate(x+15, y+20)
			dst.DrawImage(im, op)
		}
		u.fitLabel(dst, x+76, y+10, 370, q.name, 22, bark)
		detail := fmt.Sprintf("Kho giống: %d", q.stockBefore)
		if p.special == "forge" {
			detail = fmt.Sprintf("Cấp hiện tại: %d", q.stockBefore)
		}
		u.fitLabel(dst, x+76, y+43, 370, detail, 18, farmMuted)
	}
	q := quoteMMOTownServiceChoices(s, p.special, p.index, p.quantity, p.serviceChoices)
	u.fitLabel(dst, 662, 225, 445, q.name, 27, bark)
	u.fitLabel(dst, 662, 269, 445, q.note, 18, farmMuted)
	if p.special == "trees" {
		u.fitLabel(dst, 662, 311, 445, fmt.Sprintf("Tối đa %d · Chọn %d", q.limit, p.quantity), 20, accent)
		button(ttDown, "−", false, p.quantity > 1)
		button(ttOne, "×1", false, q.limit > 0)
		button(ttFive, "×5", false, q.limit > 0)
		button(ttMax, "Tối đa", false, q.limit > 0)
		button(ttUp, "+", false, p.quantity < q.limit)
	} else {
		u.fitLabel(dst, 662, 315, 445, fmt.Sprintf("Gỗ cần %d / %d · Quặng %d / %d", q.wood, s.Wood, q.ore, s.BagQty(r.OreItem)), 20, accent)
	}
	if q.ready {
		u.fitLabel(dst, 662, 432, 445, fmt.Sprintf("Cần trả %d xu · Ví sau %d", q.coinsBefore-q.coinsAfter, q.coinsAfter), 21, bark)
	} else {
		u.fitLabel(dst, 662, 432, 445, q.reason, 20, clay)
	}
	button(ttReview, "Xem phiếu", false, q.ready && g.town.frame.Snapshot.Sequence > p.afterStopSeq)
	msg := p.message
	if locked || msg == "" {
		msg = g.notice
	}
	if msg == "" {
		msg = "Chỉ cập nhật sau khi server xác nhận."
	}
	u.fitLabel(dst, 125, 558, 988, msg, 18, accent)
	u.fitLabel(dst, 125, 594, 1010, "Mũi tên: chọn · Tab: giống · −/+ số lượng · Enter: xem phiếu · Esc: đóng", 15, farmMuted)
	if p.serviceReview != nil {
		q = p.serviceReview.quote
		fill(dst, 0, 0, 1280, 720, rgb{13, 24, 20, 182})
		bevel(dst, 301, 164, 679, 375, farmCream)
		fill(dst, 312, 174, 657, 58, accent)
		u.label(dst, 336, 183, "Xác nhận giao dịch server", 28, farmCream)
		u.fitLabel(dst, 339, 254, 601, fmt.Sprintf("%d × %s", q.qty, q.name), 27, bark)
		u.fitLabel(dst, 339, 307, 601, fmt.Sprintf("Ví: %d → %d xu", q.coinsBefore, q.coinsAfter), 21, accent)
		if p.special == "forge" {
			u.fitLabel(dst, 339, 354, 601, fmt.Sprintf("Cấp %d → %d · Gỗ −%d · Quặng −%d", q.stockBefore, q.stockAfter, q.wood, q.ore), 20, bark)
		} else {
			u.fitLabel(dst, 339, 354, 601, fmt.Sprintf("Kho giống %d → %d", q.stockBefore, q.stockAfter), 20, bark)
		}
		u.fitLabel(dst, 339, 430, 601, "Server kiểm tra lại phiên, giá và quầy.", 15, farmMuted)
		button(ttCancel, "Quay lại", !p.confirmFocus, true)
		button(ttConfirm, "Xác nhận", p.confirmFocus, true)
	}
}
