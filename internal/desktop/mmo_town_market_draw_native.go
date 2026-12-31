//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"time"
)

func (g *mmoShell) drawMMOTownMarket(dst *e.Image) {
	p := &g.townMarket
	if !p.open || g.preview == nil {
		return
	}
	_, s, ok := g.marketProjection()
	if !ok {
		s = g.preview.s
	}
	if s == nil {
		return
	}
	panel := box{118, 70, 1044, 562}
	mmoRect(dst, panel, deep)
	mmoBorder(dst, panel, wood)
	title := "Quầy hàng của bạn · Bến Sậy"
	if p.mode == r.MarketFairMode {
		title = "Hội chợ nông sản"
	}
	g.ui.label(dst, 140, 84, title, 27, cream)
	if p.review != nil {
		q := p.review.quote
		g.ui.center(dst, 640, 158, q.title(), 23, cream)
		y := 204.0
		for _, a := range q.quote.Economy.Transaction.Inputs {
			g.ui.center(dst, 640, y, fmt.Sprintf("Từ túi: −%d %s", a.Quantity, a.Item.Name()), 20, maize)
			y += 28
		}
		for _, a := range q.quote.Economy.Transaction.Outputs {
			g.ui.center(dst, 640, y, fmt.Sprintf("Vào túi: +%d %s", a.Quantity, a.Item.Name()), 20, mint)
			y += 28
		}
		if c := q.quote.Economy.Transaction.CoinDelta; c != 0 {
			g.ui.center(dst, 640, y, fmt.Sprintf("Ví: %+d xu", c), 20, mint)
			y += 28
		}
		if q.command == protocol.CommandMarketDeposit || q.command == protocol.CommandMarketReprice {
			g.ui.center(dst, 640, y, fmt.Sprintf("Giá mới %d xu/đv · %d%% · giá cũ %d xu/đv", q.quote.UnitPrice, q.request.Percent, q.slot.UnitPrice), 20, mint)
			y += 28
			if q.slot.Quantity > 0 {
				g.ui.center(dst, 640, y, "Giá áp dụng cho toàn bộ hàng còn trong ô; biên nhận cũ giữ nguyên.", 18, cream)
				y += 28
			}
		}
		if q.quote.Economy.Transaction.BuildStockGrant != nil {
			g.ui.center(dst, 640, y, "Ghế ×1 vào kho xây dựng", 20, mint)
		}
		if q.command == protocol.CommandMarketOpen {
			g.ui.center(dst, 640, 278, "Có thể phát sinh lượt bán ngay tại giờ tròn; chỉ server quyết định.", 18, cream)
		}
		g.ui.center(dst, 640, 467, "Phiếu chỉ xem trước; chưa chuyển hàng, xu hay phần thưởng.", 18, cream)
	} else if p.mode == r.MarketStallMode {
		m := s.PlayerMarketView()
		status := "Đóng"
		if m.IsOpen {
			status = "Đang mở"
		}
		g.ui.fitLabel(dst, 140, 123, 650, fmt.Sprintf("%s · %02d:%02d · Mở 09:00–17:00 · Chờ nhận %d xu", status, s.Minutes%r.Day/60, s.Minutes%60, m.UnclaimedCoins), 17, mint)
		if p.tab == 1 {
			g.ui.label(dst, 140, 190, fmt.Sprintf("Hôm nay %d xu · Đã nhận %d xu", m.TodayRevenue, m.TodayCollected), 21, mint)
			for i, x := range m.Sales {
				if i >= 8 {
					break
				}
				g.ui.fitLabel(dst, 140, float64(225+i*32), 990, fmt.Sprintf("%02d:%02d · Ô %d · %s %s · %d xu/đv · +%d xu", x.Minute%r.Day/60, x.Minute%60, x.Slot+1, x.Item.Name(), marketSaleQuantity(x), x.UnitPrice, x.Total()), 19, cream)
			}
			if len(m.Sales) == 0 {
				g.ui.label(dst, 140, 235, "Chưa có lượt bán.", 20, cream)
			}
		} else {
			g.ui.center(dst, 259, 367, fmt.Sprint(p.qty), 22, cream)
			if p.item >= 0 {
				price, _ := s.StallUnitPrice(p.item, p.percent)
				g.ui.fitLabel(dst, 140, 498, 450, fmt.Sprintf("%s · %d xu/đv · %d%%", p.item.Name(), price, p.percent), 18, mint)
			}
		}
	} else {
		x := s.FairMarketView().Instance(p.day)
		phase := map[r.FairPhase]string{r.FairUpcoming: "Sắp mở", r.FairOpen: "Đang mở", r.FairClosed: "Đã đóng", r.FairSettled: "Đã kết toán"}[x.Phase(s.Minutes)]
		g.ui.center(dst, 365, 147, fmt.Sprintf("Ngày %d", p.day), 21, cream)
		g.ui.fitLabel(dst, 140, 190, 450, fmt.Sprintf("%s · %d điểm · %d/3 nhóm", phase, x.Score(), len(x.Entries)), 20, mint)
		g.ui.fitLabel(dst, 140, 220, 450, fmt.Sprintf("Kỳ tới: ngày %d · 09:00–17:00", r.FairNextDay(s.Minutes)), 17, cream)
		if x.Claimed2 || x.Claimed4 {
			g.ui.fitLabel(dst, 140, 492, 450, fmt.Sprintf("Đã nhận: mốc 2=%t · mốc 4=%t", x.Claimed2, x.Claimed4), 16, mint)
		}
	}
	for _, b := range g.marketButtons(s) {
		c := track
		if !b.enabled {
			c = farmMuted
		}
		if b.enabled && (b.id == p.focus || p.mode == r.MarketStallMode && b.id == tmSlot+p.slot || p.item >= 0 && b.id == tmItem+int(p.item)) {
			c = maize
		}
		mmoRect(dst, b.b, c)
		mmoBorder(dst, b.b, ink)
		size := 18.
		if g.ui.measure(b.label, size) > float64(b.b.w-12) {
			size = 15
		}
		g.ui.fitLabel(dst, float64(b.b.x+7), float64(b.b.y+7), float64(b.b.w-14), b.label, size, ink)
	}
	msg := p.message
	if g.notice != "" && msg == "" {
		msg = g.notice
	}
	if !g.marketFresh(time.Now()) && p.review == nil && g.pending == nil {
		if msg == "" {
			msg = "Dữ liệu đã cũ · chọn Làm mới giá trước khi giao dịch."
		} else {
			msg += " · Làm mới giá trước khi gửi."
		}
	}
	g.ui.fitLabel(dst, 140, 600, 1000, msg, 17, mint)
	g.ui.fitLabel(dst, 140, 627, 1000, "Mũi tên / D-pad: chọn · Enter / A: dùng · Esc / B: trở lại", 16, cream)
}
