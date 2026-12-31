//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"slices"
	"time"
)

func (g *mmoShell) marketButtons(s *r.State) []farmButton {
	p := &g.townMarket
	var b []farmButton
	add := func(id, x, y, w, h int, label string, enabled bool) {
		b = append(b, farmButton{id, box{x, y, w, h}, label, enabled})
	}
	busy := g.marketLocked()
	fresh := !busy && g.marketFresh(time.Now()) && g.town.frame.Snapshot.Sequence > p.afterStopSeq
	if p.review != nil {
		add(tmCancel, 300, 535, 300, 47, "Hủy / trở lại", !busy)
		add(tmConfirm, 680, 535, 300, 47, "Xác nhận", fresh)
		return b
	}
	add(tmClose, 1038, 84, 112, 40, "Đóng", !busy)
	add(tmRefresh, 840, 84, 182, 40, "Làm mới giá", !busy)
	if p.mode == r.MarketStallMode {
		m := s.PlayerMarketView()
		add(tmStock, 140, 143, 210, 35, "Hàng trưng bày", !busy)
		add(tmHistory, 360, 143, 210, 35, "Doanh thu / lịch", !busy)
		if p.tab == 1 {
			add(tmCollect, 140, 505, 450, 45, fmt.Sprintf("Nhận doanh thu (%d xu chờ)", m.UnclaimedCoins), fresh && m.UnclaimedCoins > 0)
			label := "Mở quầy"
			if m.IsOpen {
				label = "Đóng quầy"
			}
			add(tmToggle, 140, 555, 450, 42, label, fresh && (m.IsOpen || s.Minutes%r.Day >= r.MarketStart && s.Minutes%r.Day < r.MarketEnd))
			return b
		}
		for i, x := range m.Slots {
			label := fmt.Sprintf("Ô %d · Trống", i+1)
			if x.Quantity > 0 || x.Sold > 0 {
				label = fmt.Sprintf("Ô %d · %s ×%d · %d xu/đv · %d%%", i+1, x.Item.Name(), x.Quantity, x.UnitPrice, x.Percent)
			}
			add(tmSlot+i, 140, 188+i*41, 450, 37, label, !busy)
		}
		dep, wd := p.limits(s)
		add(tmMinus, 140, 358, 55, 35, "−", !busy && p.qty > 1)
		add(tmPlus, 324, 358, 55, 35, "+", !busy && p.qty < max(dep, wd))
		add(tm90, 388, 358, 62, 35, "90%", !busy && !m.IsOpen)
		add(tm100, 456, 358, 65, 35, "100%", !busy && !m.IsOpen)
		add(tm110, 527, 358, 63, 35, "110%", !busy && !m.IsOpen)
		add(tmOne, 140, 401, 96, 32, "1", !busy)
		lot := s.ItemYield(p.item)
		if p.item < 0 && m.Slots[p.slot].Quantity > 0 {
			lot = s.ItemYield(m.Slots[p.slot].Item)
		}
		add(tmLot, 242, 401, 112, 32, fmt.Sprintf("Lô %d", lot), !busy && lot > 0 && lot <= max(dep, wd))
		add(tmDepositMax, 360, 401, 113, 32, fmt.Sprintf("Bày tối đa %d", dep), !busy && dep > 0)
		add(tmWithdrawMax, 479, 401, 111, 32, fmt.Sprintf("Rút tối đa %d", wd), !busy && wd > 0)
		add(tmDeposit, 140, 443, 145, 40, "Trưng bày", fresh && p.qty > 0 && p.qty <= dep)
		add(tmWithdraw, 292, 443, 145, 40, "Rút hàng", fresh && p.qty > 0 && p.qty <= wd)
		slot := m.Slots[p.slot]
		add(tmPrice, 444, 443, 146, 40, "Đổi giá", fresh && !m.IsOpen && slot.Quantity > 0 && slot.Percent != p.percent)
	} else {
		f := s.FairMarketView()
		x := f.Instance(p.day)
		days := mmoMarketDays(s)
		i := slices.Index(days, p.day)
		add(tmDayPrev, 140, 143, 110, 35, "‹ Kỳ trước", !busy && i > 0)
		add(tmDayNext, 480, 143, 110, 35, "Kỳ sau ›", !busy && i >= 0 && i+1 < len(days))
		for i, entry := range x.Entries {
			label := fmt.Sprintf("%s ×%d · đang giữ", entry.Item.Name(), s.ItemYield(entry.Item))
			if entry.Returned {
				label = fmt.Sprintf("%s · đã trả", entry.Item.Name())
			}
			add(tmReturn+i, 140, 253+i*41, 450, 37, label, fresh && !entry.Returned && x.Phase(s.Minutes) == r.FairClosed && s.ItemRoom(entry.Item) >= s.ItemYield(entry.Item))
		}
		open := p.day == r.FairCalendarDay(s.Minutes) && x.Phase(s.Minutes) == r.FairOpen
		order := s.FairSpecialOrder()
		label := fmt.Sprintf("Giao %d lúa + %d trứng · +%d xu", order[0].Quantity, order[1].Quantity, s.CoinScale(20))
		if x.SubmittedOrder {
			label = "Đã giao đơn đặc biệt"
		}
		add(tmOrder, 140, 390, 450, 42, label, fresh && open && !x.SubmittedOrder)
		claim2 := fmt.Sprintf("2 điểm · %d xu", s.CoinScale(10))
		claim4 := "4 điểm · Ghế ×1"
		if x.Claimed2 {
			claim2 = "2 điểm · Đã nhận"
		}
		if x.Claimed4 {
			claim4 = "4 điểm · Đã nhận"
		}
		canClaim := x.Phase(s.Minutes) == r.FairOpen || x.Phase(s.Minutes) == r.FairClosed
		add(tmClaim2, 140, 440, 220, 40, claim2, fresh && canClaim && x.Score() >= 2 && !x.Claimed2)
		add(tmClaim4, 370, 440, 220, 40, claim4, fresh && canClaim && x.Score() >= 4 && !x.Claimed4)
		category, eligible := r.FairEntryCategory(p.item)
		for _, entry := range x.Entries {
			other, _ := r.FairEntryCategory(entry.Item)
			if other == category {
				eligible = false
			}
		}
		add(tmEntry, 660, 518, 480, 40, fmt.Sprintf("Trưng bày ×%d đơn vị", s.ItemYield(p.item)), fresh && open && eligible && len(x.Entries) < r.FairEntryLimit && s.BagQty(p.item) >= s.ItemYield(p.item))
	}
	items := mmoMarketItems(s, p.mode)
	for row, i := 0, p.page*tmPageSize; row < tmPageSize && i < len(items); row, i = row+1, i+1 {
		item := items[i]
		add(tmItem+int(item), 660, 188+row*41, 480, 37, fmt.Sprintf("%s · Có %d", item.Name(), s.BagQty(item)), !busy)
	}
	add(tmPrev, 660, 480, 110, 30, "‹ Trang", !busy && p.page > 0)
	add(tmNext, 1030, 480, 110, 30, "Trang ›", !busy && (p.page+1)*tmPageSize < len(items))
	return b
}
func (g *mmoShell) marketActivate(s *r.State, id int) {
	p := &g.townMarket
	if !slices.ContainsFunc(g.marketButtons(s), func(b farmButton) bool { return b.id == id && b.enabled }) {
		return
	}
	p.focus = id
	dep, wd := p.limits(s)
	switch {
	case id == tmClose:
		g.closeMMOTownMarket()
	case id == tmRefresh:
		g.beginMarketRead()
	case id == tmCancel:
		p.interrupt()
	case id == tmConfirm:
		g.confirmMMOMarket()
	case id == tmStock:
		p.tab = 0
	case id == tmHistory:
		p.tab = 1
	case id == tmPrev:
		p.page--
	case id == tmNext:
		p.page++
	case id == tmMinus:
		p.qty--
	case id == tmPlus:
		p.qty++
	case id == tmOne:
		p.qty = 1
	case id == tmLot:
		item := p.item
		if item < 0 {
			item = s.PlayerMarketView().Slots[p.slot].Item
		}
		p.qty = s.ItemYield(item)
	case id == tmDepositMax:
		p.qty = dep
	case id == tmWithdrawMax:
		p.qty = wd
	case id == tm90:
		p.percent = 90
	case id == tm100:
		p.percent = 100
	case id == tm110:
		p.percent = 110
	case id >= tmSlot && id < tmSlot+r.StallSlotCount:
		p.slot = id - tmSlot
		p.qty = 1
		x := s.PlayerMarketView().Slots[p.slot]
		if x.Quantity > 0 {
			p.item = x.Item
			p.percent = x.Percent
		}
	case id >= tmItem && id < tmItem+int(r.FarmItemCount):
		p.item = r.FarmItem(id - tmItem)
		p.qty = 1
	case id == tmDayPrev || id == tmDayNext:
		days := mmoMarketDays(s)
		i := slices.Index(days, p.day)
		if id == tmDayPrev {
			i--
		} else {
			i++
		}
		if i >= 0 && i < len(days) {
			p.day = days[i]
		}
	default:
		var action r.MarketAction
		switch id {
		case tmDeposit:
			action = r.MarketDepositGoods
		case tmWithdraw:
			action = r.MarketWithdrawGoods
		case tmPrice:
			action = r.MarketRepriceStall
		case tmToggle:
			action = r.MarketOpenStall
			if s.PlayerMarketView().IsOpen {
				action = r.MarketCloseStall
			}
		case tmCollect:
			action = r.MarketCollectCoins
		case tmEntry:
			action = r.MarketReserveEntry
		case tmOrder:
			action = r.MarketSpecialOrder
		case tmClaim2, tmClaim4:
			action = r.MarketClaimReward
		default:
			if id >= tmReturn && id < tmReturn+r.FairEntryLimit {
				action = r.MarketReturnEntry
			}
		}
		req := p.req(action)
		if action == r.MarketClaimReward {
			req.Threshold = 2
			if id == tmClaim4 {
				req.Threshold = 4
			}
		}
		if action == r.MarketReturnEntry {
			req.Slot = id - tmReturn
		}
		g.marketReview(req)
	}
}
