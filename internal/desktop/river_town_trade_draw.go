package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *riverGame) drawTownTrade(dst *e.Image) {
	scene := g.renderState()
	p := &g.townTrade
	if !p.open {
		return
	}
	if p.trees {
		g.drawTreeShop(dst)
		return
	}
	u := g.ui
	title, section, verb := "Tiệm hạt giống", "Hạt giống & thức ăn", "mua"
	accent := farmGreen
	if p.mode == r.TownSell {
		title, section, verb = "Quầy thu mua", "Nông sản trong túi", "bán"
		accent = rgb{108, 70, 47, 255}
	}
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 155})
	bevel(dst, 98, 90, 1084, 535, farmCream)
	fill(dst, 108, 100, 1064, 65, accent)
	u.label(dst, 128, 108, title, 31, farmCream)
	u.fitLabel(dst, 687, 122, 342, fmt.Sprintf("Ví của bạn: %d xu", scene.Coins), 22, farmCream)
	g.drawTradeButton(dst, ttBack, "Đóng", false, true, accent)
	u.label(dst, 125, 176, section, 23, accent)
	if p.mode == r.TownBuy {
		g.drawTradeButton(dst, ttTrees, "Cây gỗ · Tab", false, true, accent)
	}
	u.label(dst, 661, 176, "Giao dịch tại quầy", 23, accent)
	if p.item() < 0 {
		fill(dst, 125, 224, 460, 255, invLight)
		u.fitLabel(dst, 148, 281, 404, "Túi chưa có nông sản để bán.", 24, bark)
		u.fitLabel(dst, 148, 338, 404, "Mang rau quả, trứng, sữa hoặc đồ chế biến đến đây.", 18, farmMuted)
		u.fitLabel(dst, 661, 241, 440, "Chỉ thu mua hàng đang ở trong túi.", 22, bark)
		u.fitLabel(dst, 661, 285, 440, "Hạt giống, thức ăn và hàng đã gửi không bán ở quầy này.", 17, farmMuted)
	} else {
		start := p.index / townPageSize * townPageSize
		for row := 0; row < townPageSize && start+row < len(p.items); row++ {
			i := start + row
			id := p.items[i]
			b := townCellBox(row)
			x, y := float64(b.x), float64(b.y)
			selected := i == p.index
			bg, edge := invLight, farmLine
			if selected {
				bg, edge = rgb{241, 226, 172, 255}, accent
			}
			fill(dst, x, y, float64(b.w), float64(b.h), bg)
			border(dst, x, y, float64(b.w), float64(b.h), 2, edge)
			if selected {
				fill(dst, x, y, 5, float64(b.h), accent)
			}
			g.farmIcon(dst, id, x+30, y+37)
			u.fitLabel(dst, x+57, y+12, 158, id.Name(), 19, bark)
			u.fitLabel(dst, x+57, y+43, 158, fmt.Sprintf("%d xu  ·  Túi: %d", scene.TownUnitPrice(p.mode, id), scene.BagQty(id)), 15, farmMuted)
		}
		g.drawTradeButton(dst, ttPrev, "‹ Trước", false, start > 0, accent)
		g.drawTradeButton(dst, ttNext, "Sau ›", false, start+townPageSize < len(p.items), accent)
		u.center(dst, 352, 505, fmt.Sprintf("%d / %d", start/townPageSize+1, (len(p.items)+townPageSize-1)/townPageSize), 19, farmMuted)
		q := scene.QuoteTownTrade(p.mode, p.item(), p.quantity)
		g.farmIcon(dst, p.item(), 689, 246)
		u.fitLabel(dst, 723, 225, 379, p.item().Name(), 25, bark)
		u.fitLabel(dst, 662, 276, 444, fmt.Sprintf("Đơn giá: %d xu    ·    Trong túi: %d", q.Unit, q.BagBefore), 18, farmMuted)
		line := "Mua được"
		if p.mode == r.TownSell {
			line = "Bán được"
		}
		u.fitLabel(dst, 662, 311, 444, fmt.Sprintf("%s tối đa %d   ·   Đang chọn: %d", line, q.Limit, q.Quantity), 20, accent)
		for _, v := range []struct {
			id      int
			caption string
			enabled bool
		}{
			{ttDown, "−", q.Quantity > 1}, {ttOne, "×1", q.Limit > 0}, {ttFive, fmt.Sprintf("×%d", g.townTradePreset()), q.Limit > 0}, {ttMax, "Tối đa", q.Limit > 0}, {ttUp, "+", q.Quantity < q.Limit}} {
			g.drawTradeButton(dst, v.id, v.caption, false, v.enabled, accent)
		}
		if q.Ready() {
			money := "Cần trả"
			if p.mode == r.TownSell {
				money = "Nhận ngay"
			}
			u.fitLabel(dst, 662, 432, 445, fmt.Sprintf("%s: %d xu   ·   Ví sau: %d xu", money, q.Total, q.WalletAfter), 21, bark)
			u.fitLabel(dst, 662, 467, 445, fmt.Sprintf("Trong túi sau khi %s: %d", verb, q.BagAfter), 17, farmMuted)
		} else {
			u.fitLabel(dst, 662, 438, 443, q.Reason, 19, clay)
		}
		g.drawTradeButton(dst, ttReview, "Xem phiếu "+verb, false, q.Ready(), accent)
	}
	status := p.message
	if status == "" {
		if p.mode == r.TownBuy {
			status = "Hàng mua vào túi nông sản. Chưa trừ xu khi chưa xác nhận."
		} else {
			status = "Quầy trả xu ngay. Hàng trong giỏ giao vẫn để nguyên."
		}
	}
	u.fitLabel(dst, 125, 558, 988, status, 18, accent)
	u.fitLabel(dst, 125, 594, 1010, "Mũi tên/D-pad: chọn   ·   PgUp/PgDn, LB/RB: trang   ·   −/+, LT/RT: số lượng   ·   End/Y: tối đa   ·   Enter/A: xem phiếu   ·   Esc/B: đóng", 15, farmMuted)
	if !p.reviewing {
		return
	}
	q := p.ticket.Quote()
	fill(dst, 0, 0, 1280, 720, rgb{13, 24, 20, 182})
	bevel(dst, 301, 164, 679, 375, farmCream)
	fill(dst, 312, 174, 657, 58, accent)
	u.label(dst, 336, 183, "Xác nhận "+verb, 28, farmCream)
	g.farmIcon(dst, q.Item, 362, 274)
	u.fitLabel(dst, 405, 254, 527, fmt.Sprintf("%d × %s", q.Quantity, q.Item.Name()), 27, bark)
	u.fitLabel(dst, 339, 307, 601, fmt.Sprintf("%d xu / món   ·   Tổng: %d xu", q.Unit, q.Total), 21, accent)
	u.fitLabel(dst, 339, 354, 601, fmt.Sprintf(riverTownTradeWalletCopy, q.WalletBefore, q.WalletAfter), 20, bark)
	u.fitLabel(dst, 339, 390, 601, fmt.Sprintf(riverTownTradeBagCopy, q.BagBefore, q.BagAfter), 20, bark)
	u.fitLabel(dst, 339, 430, 601, riverTownTradeConfirmHint, 15, farmMuted)
	g.drawTradeButton(dst, ttCancel, "Quay lại", !p.confirmFocus, true, accent)
	g.drawTradeButton(dst, ttConfirm, "Xác nhận "+verb, p.confirmFocus, true, accent)
}
func (g *riverGame) drawTradeButton(dst *e.Image, id int, label string, focus, enabled bool, accent rgb) {
	b := townControlBox(id)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fillColor, ink, edge := invLight, bark, farmLine
	if focus || id == ttReview {
		fillColor, ink, edge = accent, farmCream, accent
	}
	if !enabled {
		fillColor, ink, edge = rgb{215, 214, 191, 255}, rgb{103, 109, 92, 255}, farmLine
	}
	fill(dst, x, y, w, h, fillColor)
	border(dst, x, y, w, h, 2, edge)
	if focus {
		border(dst, x+3, y+3, w-6, h-6, 2, farmAmber)
	}
	g.ui.center(dst, x+w*.5, y+(h-22)*.5, label, 18, ink)
}
