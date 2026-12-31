package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The tree shop is a separate catalog tab of Liên's existing merchant.
// Tree stock is not a FarmItem or a build kind. Draw never begins a ticket.
func (p *riverTownTradePanel) treeSpecies() (r.TreeSpecies, bool) {
	rows := r.TreeCatalog()
	if p.treeIndex < 0 || p.treeIndex >= len(rows) {
		return r.TreeSpecies{}, false
	}
	sp := rows[p.treeIndex]
	return sp, r.IsPlantableTreeSpecies(sp.ID)
}
func (g *riverGame) toggleTreeShop() bool {
	p := &g.townTrade
	if !p.open || p.mode != r.TownBuy || p.reviewing || g.s == nil || !g.s.InTown() || g.s.NearbyTownService() != "seed_shop" {
		return false
	}
	p.treeTicket.Cancel()
	p.ticket.Cancel()
	p.trees = !p.trees
	p.treeIndex, p.quantity, p.pressed, p.message = 0, 1, 0, ""
	p.treeTicket, p.ticket = nil, nil
	return true
}
func (g *riverGame) treeShopChoose(i int) bool {
	p := &g.townTrade
	if !p.open || !p.trees || p.reviewing || i < 0 || i >= len(r.TreeCatalog()) {
		return false
	}
	p.treeIndex, p.quantity, p.pressed, p.message = i, 1, 0, ""
	return true
}
func (g *riverGame) treeShopQuote(quantity int) (r.TreeQuote, error) {
	scene := g.renderState()
	sp, ok := g.townTrade.treeSpecies()
	if !ok || scene == nil {
		return r.TreeQuote{Reason: "Giống cây không hợp lệ"}, r.ErrTreeUnavailable
	}
	return scene.QuoteTreeAction(r.TreeActionRequest{Action: r.TreeBuy, Species: sp.ID, Quantity: quantity})
}
func (g *riverGame) treeShopLimit() int {
	q, err := g.treeShopQuote(1)
	if err != nil || !q.Ready || q.UnitPrice <= 0 {
		return 0
	}
	return max(0, min(r.MaxTreeStock-q.StockBefore, q.CoinsBefore/q.UnitPrice))
}
func (g *riverGame) treeShopQty(qty int) bool {
	p := &g.townTrade
	if !p.open || !p.trees || p.reviewing {
		return false
	}
	limit := g.treeShopLimit()
	p.pressed, p.message = 0, ""
	if limit <= 0 {
		p.quantity = 1
		return false
	}
	p.quantity = min(max(1, qty), limit)
	return true
}
func (g *riverGame) treeShopReview() bool {
	p := &g.townTrade
	if !p.open || !p.trees || p.reviewing {
		return false
	}
	q, err := g.treeShopQuote(p.quantity)
	if err != nil || !q.Ready {
		p.message = q.Reason
		return false
	}
	t, err := g.s.BeginTreeAction(q.Request)
	if err != nil || t == nil {
		p.message = "Phiếu đã thay đổi. Kiểm tra lại."
		return false
	}
	p.treeTicket = t
	p.reviewing, p.confirmFocus, p.pressed, p.message = true, false, 0, ""
	return true
}
func (g *riverGame) treeShopConfirm() bool {
	p := &g.townTrade
	if !p.open || !p.trees || !p.reviewing || p.treeTicket == nil {
		return false
	}
	ticket := p.treeTicket
	p.reviewing, p.confirmFocus, p.pressed, p.treeTicket = false, false, 0, nil
	v, err := g.s.CommitTreeAction(ticket)
	if err != nil {
		p.message = "Phiếu đã thay đổi. Kiểm tra lại."
		return false
	}
	q := v.Quote
	p.quantity = 1
	p.message = fmt.Sprintf("Đã mua %d × %s · −%d xu · Kho giống: %d", q.Request.Quantity, q.Species.Name, q.Total, q.StockAfter)
	return true
}

// Safe to call on F5, focus loss, modal transition or game-state replacement.
func (g *riverGame) interruptTreeShopInput() {
	p := &g.townTrade
	if !p.trees {
		return
	}
	p.treeTicket.Cancel()
	p.reviewing, p.confirmFocus, p.pressed, p.treeTicket = false, false, 0, nil
	p.message = "Đã hủy phiếu. Xu và kho giống giữ nguyên."
}
func treeShopRow(i int) box { return box{125, 224 + 87*i, 460, 73} }
func (g *riverGame) treeShopHit(x, y int) int {
	p := &g.townTrade
	if !p.open || !p.trees {
		return 0
	}
	if p.reviewing {
		for _, id := range []int{ttCancel, ttConfirm} {
			if townControlBox(id).contains(x, y) {
				return id
			}
		}
		return 0
	}
	for _, id := range []int{ttTrees, ttBack, ttDown, ttUp, ttOne, ttFive, ttMax, ttReview} {
		if !townControlBox(id).contains(x, y) {
			continue
		}
		if id == ttReview {
			q, err := g.treeShopQuote(p.quantity)
			if err != nil || !q.Ready {
				return 0
			}
		}
		return id
	}
	for i := range r.TreeCatalog() {
		if treeShopRow(i).contains(x, y) {
			return ttTreeCell + i
		}
	}
	return 0
}
func treeShopArtKey(id string) string {
	switch id {
	case "tree.oak":
		return "oak"
	case "tree.birch":
		return "birch"
	case "tree.spruce":
		return "spruce"
	}
	return ""
}

// Use already loaded, audited game art. The full silhouette fits 46×54.
func (g *riverGame) drawTreeShopIcon(dst *e.Image, id string, x, y float64) {
	im := g.art[treeShopArtKey(id)]
	if im == nil {
		return
	}
	w, h := float64(im.Bounds().Dx()), float64(im.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return
	}
	scale := min(46/w, 54/h)
	op := &e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(x-w*scale/2, y-h*scale/2)
	dst.DrawImage(im, op)
}
func (g *riverGame) drawTreeShop(dst *e.Image) {
	p, u := &g.townTrade, g.ui
	accent := farmGreen
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 155})
	bevel(dst, 98, 90, 1084, 535, farmCream)
	fill(dst, 108, 100, 1064, 65, accent)
	u.label(dst, 128, 108, "Tiệm hạt giống · Liên", 31, farmCream)
	u.fitLabel(dst, 687, 122, 342, fmt.Sprintf("Ví của bạn: %d xu", g.s.Coins), 22, farmCream)
	g.drawTradeButton(dst, ttBack, "Quay lại", false, true, accent)
	u.label(dst, 125, 176, "Giống cây gỗ", 23, accent)
	g.drawTradeButton(dst, ttTrees, "Hạt giống · Tab", false, true, accent)
	u.label(dst, 661, 176, "Kho giống cây riêng", 23, accent)
	for i, sp := range g.s.TreeCatalog() {
		b := treeShopRow(i)
		x, y := float64(b.x), float64(b.y)
		bg, edge := invLight, farmLine
		if i == p.treeIndex {
			bg, edge = rgb{241, 226, 172, 255}, accent
		}
		fill(dst, x, y, float64(b.w), float64(b.h), bg)
		border(dst, x, y, float64(b.w), float64(b.h), 2, edge)
		if i == p.treeIndex {
			fill(dst, x, y, 5, float64(b.h), accent)
		}
		g.drawTreeShopIcon(dst, sp.ID, x+39, y+37)
		u.fitLabel(dst, x+75, y+10, 370, sp.Name, 22, bark)
		detail := fmt.Sprintf("%d xu · Kho giống: %d · %d ngày", sp.UnitPrice, g.s.TreeStock(sp.ID), sp.GrowDays)
		if g.riverRealClockActive() {
			detail = fmt.Sprintf("%d xu · Kho giống: %d · %s", sp.UnitPrice, g.s.TreeStock(sp.ID), realtimeDuration(g.s.TreeGrowMinutes(sp.ID)))
		}
		u.fitLabel(dst, x+75, y+43, 370, detail, 16, farmMuted)
	}
	q, err := g.treeShopQuote(p.quantity)
	sp, ok := p.treeSpecies()
	if ok {
		g.drawTreeShopIcon(dst, sp.ID, 689, 246)
		u.fitLabel(dst, 723, 225, 379, sp.Name, 25, bark)
		detail := fmt.Sprintf("Lớn sau %d bình minh · %d gỗ khi chặt", sp.GrowDays, sp.WoodYield)
		if g.riverRealClockActive() {
			detail = fmt.Sprintf("Lớn sau %s · %d gỗ khi chặt", realtimeDuration(g.s.TreeGrowMinutes(sp.ID)), sp.WoodYield)
		}
		u.fitLabel(dst, 662, 276, 444, detail, 18, farmMuted)
		limit := g.treeShopLimit()
		u.fitLabel(dst, 662, 311, 444, fmt.Sprintf("Mua tối đa: %d · Đang chọn: %d", limit, p.quantity), 20, accent)
		for _, v := range []struct {
			id      int
			caption string
			enabled bool
		}{
			{ttDown, "−", p.quantity > 1}, {ttOne, "×1", limit > 0}, {ttFive, "×5", limit > 0}, {ttMax, "Tối đa", limit > 0}, {ttUp, "+", p.quantity < limit},
		} {
			g.drawTradeButton(dst, v.id, v.caption, false, v.enabled, accent)
		}
		if err == nil && q.Ready {
			u.fitLabel(dst, 662, 432, 445, fmt.Sprintf("Cần trả: %d xu · Ví sau: %d xu", q.Total, q.CoinsAfter), 21, bark)
			u.fitLabel(dst, 662, 467, 445, fmt.Sprintf("Kho giống: %d > %d", q.StockBefore, q.StockAfter), 18, farmMuted)
		} else {
			u.fitLabel(dst, 662, 438, 443, q.Reason, 19, clay)
		}
		g.drawTradeButton(dst, ttReview, "Xem phiếu mua", false, err == nil && q.Ready, accent)
	}
	status := p.message
	if status == "" {
		status = "Giống riêng theo loài. Về nông trại, mở B để trồng; không cần tưới."
	}
	u.fitLabel(dst, 125, 558, 988, status, 18, accent)
	u.fitLabel(dst, 125, 594, 1010, "Mũi tên/D-pad: chọn · Tab/LS: mục · −/+: số lượng · End/Y: tối đa · Enter/A: xem phiếu · Esc/B: quay lại", 15, farmMuted)
	if !p.reviewing || p.treeTicket == nil {
		return
	}
	q = p.treeTicket.Quote()
	fill(dst, 0, 0, 1280, 720, rgb{13, 24, 20, 182})
	bevel(dst, 301, 164, 679, 375, farmCream)
	fill(dst, 312, 174, 657, 58, accent)
	u.label(dst, 336, 183, "Xác nhận mua giống cây", 28, farmCream)
	g.drawTreeShopIcon(dst, q.Species.ID, 362, 274)
	u.fitLabel(dst, 405, 254, 527, fmt.Sprintf("%d × %s", q.Request.Quantity, q.Species.Name), 27, bark)
	u.fitLabel(dst, 339, 307, 601, fmt.Sprintf("%d xu / giống · Tổng: %d xu", q.UnitPrice, q.Total), 21, accent)
	u.fitLabel(dst, 339, 354, 601, fmt.Sprintf("Ví: %d > %d xu", q.CoinsBefore, q.CoinsAfter), 20, bark)
	u.fitLabel(dst, 339, 390, 601, fmt.Sprintf("Kho giống: %d > %d", q.StockBefore, q.StockAfter), 20, bark)
	u.fitLabel(dst, 339, 430, 601, riverTownTradeConfirmHint, 15, farmMuted)
	g.drawTradeButton(dst, ttCancel, "Quay lại", !p.confirmFocus, true, accent)
	g.drawTradeButton(dst, ttConfirm, "Xác nhận mua", p.confirmFocus, true, accent)
}
