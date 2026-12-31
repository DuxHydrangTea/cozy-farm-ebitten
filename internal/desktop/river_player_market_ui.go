package desktop

import (
	"errors"
	"fmt"
	"sort"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	mkClose = 1 + iota
	mkStock
	mkRevenue
	mkHours
	mkPrev
	mkNext
	mkMinus
	mkPlus
	mk90
	mk100
	mk110
	mkDeposit
	mkWithdraw
	mkCollect
	mkToggle
	mkPrice
	mkDayPrev
	mkDayNext
	mkEntry
	mkOrder
	mkClaim2
	mkClaim4
	mkCancel
	mkConfirm
	mkOne
	mkLot
	mkMax
	mkSlot   = 100
	mkItem   = 120
	mkReturn = 140
)
const marketPageSize = 8

// Logical-pixel bounds shared by rendering and two-viewport regression.
// Keep the receipt above the control help and reserve room for descenders.
const (
	marketPanelBottom = 674
	marketReceiptY    = 585
	marketReceiptH    = 39
	marketHelpY       = 633
	marketHelpSize    = 17
	marketHelpText    = "Mũi tên / D-pad: chọn · Enter / A: dùng · Esc / B: trở lại"
)

type riverMarketPanel struct {
	mode                                               r.MarketMode
	tab, slot, page, qty, percent, day, focus, pressed int
	selected                                           r.FarmItem
	ticket                                             *r.TownMarketTicket
	message                                            string
	flash                                              int
	lastSeq                                            uint64
}

func (g *riverGame) openPlayerMarket(mode r.MarketMode) bool {
	if !g.s.EnterTownMarket(mode) {
		return false
	}
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.marketPanel = riverMarketPanel{mode: mode, qty: 1, percent: r.StallDefaultPercent, day: r.FairCalendarDay(g.s.Minutes), focus: mkClose, selected: -1, lastSeq: g.s.Economy.TransactionSeq}
	return true
}
func (g *riverGame) interruptMarketInput() {
	p := &g.marketPanel
	p.pressed = 0
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
		p.focus = mkClose
		p.message = "Đã hủy xác nhận. Hãy chọn lại."
	}
	p.flash = 0
}
func (g *riverGame) closePlayerMarket() { g.interruptMarketInput(); g.marketPanel = riverMarketPanel{} }
func (g *riverGame) marketItems() []r.FarmItem {
	p := &g.marketPanel
	var out []r.FarmItem
	for item := r.FarmItem(0); item < r.FarmItemCount; item++ {
		info, ok := r.FarmItemInfo(item)
		if !ok || !info.Sellable || g.s.BagQty(item) <= 0 {
			continue
		}
		if p.mode == r.MarketFairMode {
			if _, ok = r.FairEntryCategory(item); !ok {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}
func (g *riverGame) marketDays() []int {
	now := r.FairCalendarDay(g.s.Minutes)
	seen := map[int]bool{now: true}
	for d := range g.s.FairMarketView().Instances {
		seen[d] = true
	}
	days := make([]int, 0, len(seen))
	for d := range seen {
		days = append(days, d)
	}
	sort.Ints(days)
	return days
}
func (g *riverGame) marketRequest(id int) (r.MarketRequest, bool) {
	p := &g.marketPanel
	q := r.MarketRequest{Slot: p.slot, Quantity: p.qty, Percent: p.percent, Item: p.selected, Day: p.day}
	switch id {
	case mkDeposit:
		q.Action = r.MarketDepositGoods
	case mkWithdraw:
		q.Action = r.MarketWithdrawGoods
	case mkCollect:
		q.Action = r.MarketCollectCoins
	case mkToggle:
		if g.s.PlayerMarketView().IsOpen {
			q.Action = r.MarketCloseStall
		} else {
			q.Action = r.MarketOpenStall
		}
	case mkPrice:
		q.Action = r.MarketRepriceStall
	case mkEntry:
		q.Action = r.MarketReserveEntry
	case mkOrder:
		q.Action = r.MarketSpecialOrder
	case mkClaim2:
		q.Action = r.MarketClaimReward
		q.Threshold = 2
	case mkClaim4:
		q.Action = r.MarketClaimReward
		q.Threshold = 4
	default:
		if id >= mkReturn && id < mkReturn+r.FairEntryLimit {
			q.Action = r.MarketReturnEntry
			q.Slot = id - mkReturn
		} else {
			return q, false
		}
	}
	return q, true
}
func (g *riverGame) marketQtyLimit(m r.PlayerStall) int {
	if !g.s.UnitEconomyActive() {
		return r.StallSlotLimit
	}
	p := &g.marketPanel
	x := m.Slots[p.slot]
	deposit, withdraw := 0, 0
	if p.selected >= 0 && (x.Quantity == 0 || x.Item == p.selected) {
		if _, ok := g.s.StallUnitPrice(p.selected, p.percent); ok {
			deposit = min(g.s.BagQty(p.selected), max(0, g.s.StallSlotLimit(p.selected)-x.Quantity))
		}
	}
	if x.Quantity > 0 {
		withdraw = min(x.Quantity, g.s.ItemRoom(x.Item))
	}
	return max(1, deposit, withdraw)
}
func (g *riverGame) marketLot() int { return max(1, g.s.ItemYield(g.marketPanel.selected)) }
func marketSaleQuantity(x r.StallSale) string {
	if x.LegacyLot {
		return fmt.Sprintf("×%d lô cũ", x.Quantity)
	}
	return fmt.Sprintf("×%d", x.Quantity)
}
func (g *riverGame) marketButtons() []farmButton {
	scene := g.renderState()
	p := &g.marketPanel
	var b []farmButton
	add := func(id, x, y, w, h int, label string, enabled bool) {
		b = append(b, farmButton{id, box{x, y, w, h}, label, enabled})
	}
	if p.mode == 0 {
		return nil
	}
	if p.ticket != nil {
		add(mkCancel, 320, 523, 270, 51, "Hủy / trở lại", true)
		add(mkConfirm, 690, 523, 270, 51, "Xác nhận", true)
		return b
	}
	add(mkClose, 1030, 88, 105, 42, "Đóng", true)
	if p.mode == r.MarketStallMode {
		m := scene.PlayerMarketView()
		add(mkStock, 144, 144, 230, 43, "Hàng trưng bày", true)
		add(mkRevenue, 390, 144, 230, 43, "Doanh thu", true)
		add(mkHours, 636, 144, 230, 43, "Lịch / mở cửa", true)
		switch p.tab {
		case 0:
			for i, x := range m.Slots {
				name := fmt.Sprintf("Ô %d · Trống", i+1)
				if x.Quantity > 0 || x.Sold > 0 {
					name = fmt.Sprintf("Ô %d · %s ×%d · %d xu", i+1, x.Item.Name(), x.Quantity, x.UnitPrice)
					if scene.UnitEconomyActive() {
						name = fmt.Sprintf("Ô %d · %s ×%d · %d xu/đv", i+1, x.Item.Name(), x.Quantity, x.UnitPrice)
					}
				}
				add(mkSlot+i, 144, 218+i*49, 472, 42, name, true)
			}
			add(mkMinus, 144, 430, 54, 36, "−", p.qty > 1)
			add(mkPlus, 326, 430, 54, 36, "+", p.qty < g.marketQtyLimit(m))
			add(mk90, 390, 430, 66, 36, "90%", !m.IsOpen)
			add(mk100, 462, 430, 70, 36, "100%", !m.IsOpen)
			add(mk110, 538, 430, 78, 36, "110%", !m.IsOpen)
			add(mkDeposit, 144, 480, 150, 40, "Trưng bày", !m.IsOpen && p.selected >= 0)
			add(mkWithdraw, 302, 480, 150, 40, "Rút hàng", !m.IsOpen && m.Slots[p.slot].Quantity > 0)
			add(mkPrice, 460, 480, 156, 40, "Đổi giá", !m.IsOpen && m.Slots[p.slot].Quantity > 0)
			if scene.UnitEconomyActive() {
				limit := g.marketQtyLimit(m)
				add(mkOne, 144, 552, 150, 26, "1", !m.IsOpen && p.qty > 1)
				add(mkLot, 304, 552, 150, 26, fmt.Sprintf("Lô ×%d", g.marketLot()), !m.IsOpen && limit > 1)
				add(mkMax, 464, 552, 152, 26, "Tối đa", !m.IsOpen && limit > 1)
			}
		case 1:
			add(mkCollect, 144, 505, 472, 45, "Nhận doanh thu", m.UnclaimedCoins > 0)
		case 2:
			name := "Mở quầy"
			if m.IsOpen {
				name = "Đóng quầy"
			}
			add(mkToggle, 144, 505, 472, 45, name, m.IsOpen || scene.Minutes%r.Day >= r.MarketStart && scene.Minutes%r.Day < r.MarketEnd)
		}
	} else {
		f := scene.FairMarketView()
		x := f.Instance(p.day)
		days := g.marketDays()
		idx := sort.SearchInts(days, p.day)
		add(mkDayPrev, 144, 144, 110, 41, "‹ Kỳ trước", idx > 0)
		add(mkDayNext, 511, 144, 125, 41, "Kỳ sau ›", idx+1 < len(days))
		for i, ent := range x.Entries {
			st := "Đang giữ"
			if ent.Returned {
				st = "Đã trả"
			}
			name := ent.Item.Name()
			if scene.UnitEconomyActive() {
				name = fmt.Sprintf("%s ×%d", name, scene.ItemYield(ent.Item))
			}
			add(mkReturn+i, 144, 253+i*44, 472, 38, fmt.Sprintf("%s · %s%s", name, st, func() string {
				if !ent.Returned && x.Phase(scene.Minutes) == r.FairClosed {
					return " · Nhận lại"
				}
				return ""
			}()), !ent.Returned && x.Phase(scene.Minutes) == r.FairClosed)
		}
		open := p.day == r.FairCalendarDay(scene.Minutes) && x.Phase(scene.Minutes) == r.FairOpen
		entryLabel := "Trưng bày một món"
		if scene.UnitEconomyActive() {
			entryLabel = fmt.Sprintf("Trưng bày ×%d đơn vị", g.marketLot())
		}
		add(mkEntry, 656, 520, 480, 40, entryLabel, open && p.selected >= 0 && len(x.Entries) < r.FairEntryLimit && (!scene.UnitEconomyActive() || scene.BagQty(p.selected) >= g.marketLot()))
		order := scene.FairSpecialOrder()
		label := fmt.Sprintf("Giao %d lúa + %d trứng · +%d xu", order[0].Quantity, order[1].Quantity, scene.CoinScale(20))
		if x.SubmittedOrder {
			label = "Đã giao đơn đặc biệt"
		}
		add(mkOrder, 144, 398, 472, 42, label, open && !x.SubmittedOrder)
		label = fmt.Sprintf("2 điểm · %d xu", scene.CoinScale(10))
		if x.Claimed2 {
			label = "2 điểm · Đã nhận"
		}
		add(mkClaim2, 144, 451, 231, 43, label, x.Score() >= 2 && !x.Claimed2)
		label = "4 điểm · Ghế ×1"
		if x.Claimed4 {
			label = "4 điểm · Đã nhận"
		}
		add(mkClaim4, 385, 451, 231, 43, label, x.Score() >= 4 && !x.Claimed4)
	}
	if p.mode == r.MarketFairMode || p.tab == 0 {
		items := g.marketItems()
		page := min(p.page, max(0, (len(items)-1)/marketPageSize))
		for row, i := 0, page*marketPageSize; row < marketPageSize && i < len(items); row, i = row+1, i+1 {
			item := items[i]
			add(mkItem+row, 656, 218+row*34, 480, 32, fmt.Sprintf("%s   ·   Có %d", item.Name(), scene.BagQty(item)), true)
		}
		add(mkPrev, 656, 492, 102, 27, "‹ Trang", page > 0)
		add(mkNext, 1034, 492, 102, 27, "Trang ›", (page+1)*marketPageSize < len(items))
	}
	return b
}
func marketError(err error) string {
	switch {
	case errors.Is(err, r.ErrEconomyCapacity):
		return "Túi đầy · hàng vẫn được giữ, không mất."
	case errors.Is(err, r.ErrEconomyFunds):
		return "Ví hoặc kho đã chạm giới hạn · thử lại khi còn chỗ."
	case errors.Is(err, r.ErrEconomyInput):
		return "Không đủ hàng trong túi."
	case errors.Is(err, r.ErrMarketSlot):
		return "Ô đầy, sai mặt hàng hoặc nhóm đã trưng bày."
	case errors.Is(err, r.ErrMarketStale) || errors.Is(err, r.ErrEconomyStale):
		return "Phiếu đã thay đổi · hãy xem trước lại."
	}
	return "Chưa thể thực hiện lúc này. Hãy kiểm tra giờ, vị trí và điều kiện."
}
func (g *riverGame) marketActivate(id int) {
	p := &g.marketPanel
	p.pressed = 0
	ok := false
	for _, b := range g.marketButtons() {
		if b.id == id && b.enabled {
			ok = true
			break
		}
	}
	if !ok {
		return
	}
	if p.ticket != nil {
		if id == mkCancel {
			g.interruptMarketInput()
			return
		}
		if id != mkConfirm {
			return
		}
		t := p.ticket
		p.ticket = nil
		p.focus = mkClose
		q := t.Quote()
		ev, sales, err := g.s.CommitTownMarket(t)
		if err != nil {
			p.message = marketError(err)
			return
		}
		// Cosmetic acknowledgement only after the authoritative action.
		p.message = "Đã xác nhận · dữ liệu đã cập nhật."
		switch q.Request.Action {
		case r.MarketDepositGoods:
			p.message = fmt.Sprintf("Đã trưng bày ×%d · hàng không còn trong túi.", q.Quantity)
		case r.MarketWithdrawGoods:
			p.message = fmt.Sprintf("Đã nhận lại ×%d · phần dư vẫn ở quầy.", q.Quantity)
		case r.MarketCollectCoins:
			p.message = fmt.Sprintf("Đã nhận +%d xu.", ev.Transaction.CoinDelta)
		case r.MarketOpenStall:
			p.message = "Quầy đã mở · khách mua theo giờ game."
			if g.riverRealClockActive() {
				p.message = "Quầy đã mở · khách mua theo giờ thực."
			}
		case r.MarketCloseStall:
			p.message = "Đã đóng quầy · hàng và doanh thu vẫn giữ."
		case r.MarketRepriceStall:
			p.message = "Đã đổi giá · không đổi biên nhận cũ."
		case r.MarketReserveEntry:
			p.message = "Đã trưng bày · +1 điểm, hàng được giữ đến khi hội đóng."
		case r.MarketReturnEntry:
			p.message = "Đã nhận lại vật trưng bày."
		case r.MarketSpecialOrder:
			p.message = fmt.Sprintf("Đã giao đơn · +%d xu, +2 điểm.", ev.Transaction.CoinDelta)
		case r.MarketClaimReward:
			if ev.Transaction.BuildStockGrant != nil {
				p.message = "Đã nhận Ghế ×1 vào Kho xây dựng."
			} else {
				p.message = fmt.Sprintf("Đã nhận +%d xu.", ev.Transaction.CoinDelta)
			}
		}
		p.page = min(p.page, max(0, (len(g.marketItems())-1)/marketPageSize))
		if ev.Sequence > p.lastSeq {
			p.lastSeq = ev.Sequence
			if g.ui == nil || !g.ui.reduced {
				p.flash = 36
			}
		}
		if len(sales) > 0 {
			last := sales[len(sales)-1]
			p.message = fmt.Sprintf("Khách mua %s %s · +%d xu chờ nhận.", last.Item.Name(), marketSaleQuantity(last), last.Total())
			if g.ui == nil || !g.ui.reduced {
				p.flash = 36
			}
		}
		return
	}
	p.focus = id
	switch {
	case id == mkClose:
		g.closePlayerMarket()
		return
	case id == mkStock:
		p.tab = 0
	case id == mkRevenue:
		p.tab = 1
	case id == mkHours:
		p.tab = 2
	case id == mkPrev:
		p.page = max(0, p.page-1)
	case id == mkNext:
		p.page++
	case id == mkMinus:
		p.qty = max(1, p.qty-1)
	case id == mkPlus:
		p.qty = min(g.marketQtyLimit(g.s.PlayerMarketView()), p.qty+1)
	case id == mkOne:
		p.qty = 1
	case id == mkLot:
		p.qty = min(g.marketQtyLimit(g.s.PlayerMarketView()), g.marketLot())
	case id == mkMax:
		p.qty = g.marketQtyLimit(g.s.PlayerMarketView())
	case id == mk90:
		p.percent = 90
	case id == mk100:
		p.percent = 100
	case id == mk110:
		p.percent = 110
	case id >= mkSlot && id < mkSlot+r.StallSlotCount:
		p.slot = id - mkSlot
		m := g.s.PlayerMarketView()
		x := m.Slots[p.slot]
		if x.Quantity > 0 {
			p.selected = x.Item
			p.percent = x.Percent
		}
		p.qty = 1
	case id >= mkItem && id < mkItem+marketPageSize:
		items := g.marketItems()
		page := min(p.page, max(0, (len(items)-1)/marketPageSize))
		i := page*marketPageSize + id - mkItem
		if i < len(items) {
			p.selected = items[i]
			p.qty = 1
		}
	case id == mkDayPrev || id == mkDayNext:
		ds := g.marketDays()
		i := sort.SearchInts(ds, p.day)
		if id == mkDayPrev {
			i--
		} else {
			i++
		}
		if i >= 0 && i < len(ds) {
			p.day = ds[i]
		}
	default:
		if req, valid := g.marketRequest(id); valid {
			q, err := g.s.PreviewTownMarket(req)
			if err != nil {
				p.message = marketError(err)
				return
			}
			p.ticket = q
			p.focus = mkCancel
			p.message = ""
		}
	}
}
func (g *riverGame) marketPointer(x, y int, press, release bool) {
	p := &g.marketPanel
	hit := 0
	for _, b := range g.marketButtons() {
		if b.enabled && b.b.contains(x, y) {
			hit = b.id
			break
		}
	}
	if press {
		p.pressed = hit
	}
	if release {
		old := p.pressed
		p.pressed = 0
		if old != 0 && old == hit {
			g.marketActivate(hit)
		}
	}
}
func (g *riverGame) marketNavigate(dir int) {
	p := &g.marketPanel
	p.pressed = 0
	var ids []int
	for _, b := range g.marketButtons() {
		if b.enabled {
			ids = append(ids, b.id)
		}
	}
	if len(ids) == 0 {
		return
	}
	i := 0
	for j, id := range ids {
		if id == p.focus {
			i = j
			break
		}
	}
	p.focus = ids[(i+dir+len(ids))%len(ids)]
}
func (g *riverGame) marketInput() {
	p := &g.marketPanel
	if g.s.NearbyMarket() != p.mode {
		g.closePlayerMarket()
		return
	}
	if !e.IsFocused() {
		g.interruptMarketInput()
		return
	}
	if g.ui != nil && g.ui.reduced {
		p.flash = 0
	} else if p.flash > 0 {
		p.flash--
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || townPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.ticket != nil {
			g.interruptMarketInput()
		} else {
			g.closePlayerMarket()
		}
		return
	}
	if key(e.KeyUp) || key(e.KeyLeft) || townPadTap(e.StandardGamepadButtonLeftTop) || townPadTap(e.StandardGamepadButtonLeftLeft) {
		g.marketNavigate(-1)
		return
	}
	if key(e.KeyDown) || key(e.KeyRight) || key(e.KeyTab) || townPadTap(e.StandardGamepadButtonLeftBottom) || townPadTap(e.StandardGamepadButtonLeftRight) {
		g.marketNavigate(1)
		return
	}
	if key(e.KeyEnter) || key(e.KeySpace) || townPadTap(e.StandardGamepadButtonRightBottom) {
		g.marketActivate(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.marketPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}

func (g *riverGame) drawPlayerMarket(dst *e.Image) {
	scene := g.renderState()
	p := &g.marketPanel
	if p.mode == 0 {
		return
	}
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 116, 72, 1046, marketPanelBottom-72, farmCream)
	fill(dst, 126, 82, 1026, 61, farmGreen)
	title := "Quầy hàng bên bến"
	if p.mode == r.MarketFairMode {
		title = "Hội chợ nông sản"
	}
	titleX := 148.
	if g.drawOriginalUIIcon(dst, "market_stall", 148, 94, 2) {
		titleX += 42
	}
	u.fitLabel(dst, titleX, 94, 640-titleX, title, 27, farmCream)
	u.fitLabel(dst, 660, 98, 350, fmt.Sprintf("Ngày %d · %02d:%02d · %d xu", r.FairCalendarDay(scene.Minutes), scene.Minutes%r.Day/60, scene.Minutes%60, scene.Coins), 20, farmCream)
	if p.ticket != nil {
		q := p.ticket.Quote()
		u.center(dst, 640, 177, "Xem trước · chưa thay đổi hàng hay tiền", 28, bark)
		y := 235.
		for _, a := range q.Economy.Transaction.Inputs {
			u.label(dst, 320, y, fmt.Sprintf("Túi −%d %s", a.Quantity, a.Item.Name()), 23, bark)
			y += 40
		}
		for _, a := range q.Economy.Transaction.Outputs {
			u.label(dst, 320, y, fmt.Sprintf("Túi +%d %s", a.Quantity, a.Item.Name()), 23, farmGreen)
			y += 40
		}
		if q.Economy.Transaction.CoinDelta != 0 {
			u.label(dst, 320, y, fmt.Sprintf("Xu: %d → %d", q.Economy.CoinsBefore, q.Economy.CoinsAfter), 23, farmGreen)
			y += 40
		}
		if q.Economy.Transaction.BuildStockGrant != nil {
			u.label(dst, 320, y, fmt.Sprintf("Kho xây dựng · Ghế: %d → %d", q.Economy.StockBefore, q.Economy.StockAfter), 25, farmGreen)
			y += 45
		}
		if q.UnitPrice > 0 {
			u.label(dst, 320, y, fmt.Sprintf("Đơn giá %d xu / món", q.UnitPrice), 23, bark)
			y += 40
		}
		switch q.Request.Action {
		case r.MarketOpenStall:
			u.label(dst, 320, y, "Mở cửa · khách mua đến 17:00.", 23, bark)
		case r.MarketCloseStall:
			u.label(dst, 320, y, "Đóng cửa · giữ hàng và doanh thu.", 23, bark)
		case r.MarketRepriceStall:
			u.label(dst, 320, y, "Đổi đơn giá cho hàng còn lại.", 23, bark)
		}
	} else if p.mode == r.MarketStallMode {
		m := scene.PlayerMarketView()
		open := "Đã đóng"
		if m.IsOpen {
			open = "Đang mở"
		}
		u.label(dst, 144, 188, open+" · 09:00–17:00", 20, farmGreen)
		switch p.tab {
		case 0:
			u.fitLabel(dst, 210, 437, 110, fmt.Sprintf("SL %d", p.qty), 21, bark)
			label := fmt.Sprintf("Giá %d%% · mỗi ô tối đa 10 món", p.percent)
			if scene.UnitEconomyActive() {
				label = fmt.Sprintf("Giá %d%% · chọn mặt hàng", p.percent)
			}
			if p.selected >= 0 {
				if price, ok := scene.StallUnitPrice(p.selected, p.percent); ok {
					label = fmt.Sprintf("%s · %d xu/món · Có %d", p.selected.Name(), price, scene.BagQty(p.selected))
					if scene.UnitEconomyActive() {
						label = fmt.Sprintf("%s · %d xu/đv · Có %d · Ô tối đa %d", p.selected.Name(), price, scene.BagQty(p.selected), scene.StallSlotLimit(p.selected))
					}
				}
			}
			u.fitLabel(dst, 144, 530, 472, label, 18, farmMuted)
			u.label(dst, 656, 188, "Chọn hàng trong túi", 21, bark)
		case 1:
			u.fitLabel(dst, 144, 240, 472, fmt.Sprintf("Bán hôm nay: %d xu", m.TodayRevenue), 25, bark)
			u.fitLabel(dst, 144, 292, 472, fmt.Sprintf("Đã nhận hôm nay: %d xu", m.TodayCollected), 23, bark)
			u.fitLabel(dst, 144, 344, 472, fmt.Sprintf("Còn nhận: %d xu", m.UnclaimedCoins), 25, farmGreen)
			u.label(dst, 656, 203, "Biên nhận hôm nay", 23, bark)
			for i, x := range m.Sales {
				g.farmIcon(dst, x.Item, 672, 255+float64(i)*34)
				u.fitLabel(dst, 695, 245+float64(i)*34, 441, fmt.Sprintf("%02d:00 · %s %s · +%d xu", x.Minute%r.Day/60, x.Item.Name(), marketSaleQuantity(x), x.Total()), 19, bark)
			}
			if len(m.Sales) == 0 {
				u.label(dst, 656, 250, "Chưa bán được hàng.", 22, farmMuted)
			}
		case 2:
			u.label(dst, 144, 246, "Đặt hàng vào 4 ô trước khi mở.", 23, bark)
			marketCopy := "Khách mua theo từng giờ game, tối đa 8 lượt."
			if g.riverRealClockActive() {
				marketCopy = "Khách mua theo từng giờ thực, tối đa 8 lượt."
			}
			u.label(dst, 144, 294, marketCopy, 21, bark)
			u.label(dst, 144, 342, "Đóng cửa không mất hàng, doanh thu giữ qua ngày.", 20, bark)
			u.label(dst, 144, 391, "Không cần đứng quầy · chơi tiếp ở nông trại.", 20, farmGreen)
		}
	} else {
		f := scene.FairMarketView()
		x := f.Instance(p.day)
		phase := "Chưa đến kỳ"
		switch x.Phase(scene.Minutes) {
		case r.FairOpen:
			phase = "Đang diễn ra"
		case r.FairClosed:
			phase = "Đã đóng · còn nhận"
		case r.FairSettled:
			phase = "Đã hoàn tất"
		}
		u.fitLabel(dst, 264, 153, 236, fmt.Sprintf("Ngày %d · %s", p.day, phase), 19, bark)
		u.fitLabel(dst, 144, 199, 320, fmt.Sprintf("Điểm %d/5 · Kỳ tiếp: ngày %d", x.Score(), r.FairNextDay(scene.Minutes)), 21, farmGreen)
		for i := 0; i < 5; i++ {
			c := farmLine
			if i < x.Score() {
				c = farmGreen
			}
			fill(dst, 480+float64(i*27), 202, 23, 16, c)
		}
		u.fitLabel(dst, 144, 376, 472, fmt.Sprintf("Đơn: lúa %d/%d · trứng %d/%d", scene.BagQty(r.ProduceItem(r.CropWheat)), scene.FairSpecialOrder()[0].Quantity, scene.BagQty(r.EggItem), scene.FairSpecialOrder()[1].Quantity), 17, farmMuted)
		u.label(dst, 144, 229, "Ba nhóm: nông sản / chăn nuôi / chế biến", 17, farmMuted)
		u.label(dst, 656, 188, "Chọn món từ túi · giữ lại đến 17:00", 21, bark)
		u.fitLabel(dst, 144, 508, 472, "Túi đầy không mất hàng; Ghế vào Kho xây dựng.", 18, farmMuted)
		for i := len(x.Entries); i < r.FairEntryLimit; i++ {
			u.label(dst, 158, 263+float64(i)*44, "Ô trưng bày trống", 18, farmMuted)
		}
	}
	for _, b := range g.marketButtons() {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := invLight, bark
		selected := p.ticket == nil && (b.id == mkSlot+p.slot && p.mode == r.MarketStallMode && p.tab == 0 || b.id == mk90 && p.percent == 90 || b.id == mk100 && p.percent == 100 || b.id == mk110 && p.percent == 110 || b.id == mkStock && p.tab == 0 || b.id == mkRevenue && p.tab == 1 || b.id == mkHours && p.tab == 2)
		if b.id >= mkItem && b.id < mkItem+marketPageSize {
			items := g.marketItems()
			page := min(p.page, max(0, (len(items)-1)/marketPageSize))
			i := page*marketPageSize + b.id - mkItem
			selected = i < len(items) && items[i] == p.selected
		}
		if selected {
			bg = rgb{224, 236, 198, 255}
		}
		if !b.enabled {
			bg = invField
			fg = farmMuted
		}
		if b.enabled && b.b.contains(g.mouseX, g.mouseY) && p.pressed != b.id {
			bg = rgb{231, 234, 198, 255}
		}
		if p.pressed == b.id && b.enabled {
			y += 2
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if p.focus == b.id && b.enabled {
			border(dst, x+1, y+1, w-2, h-2, 3, farmGreen)
		}
		var icon r.FarmItem = -1
		if p.ticket == nil {
			if b.id >= mkItem && b.id < mkItem+marketPageSize {
				items := g.marketItems()
				page := min(p.page, max(0, (len(items)-1)/marketPageSize))
				i := page*marketPageSize + b.id - mkItem
				if i < len(items) {
					icon = items[i]
				}
			}
			if b.id >= mkSlot && b.id < mkSlot+r.StallSlotCount && p.mode == r.MarketStallMode {
				slot := scene.PlayerMarketView().Slots[b.id-mkSlot]
				if slot.Quantity > 0 || slot.Sold > 0 {
					icon = slot.Item
				}
			}
			if b.id >= mkReturn && b.id < mkReturn+r.FairEntryLimit && p.mode == r.MarketFairMode {
				entries := scene.FairMarketView().Instance(p.day).Entries
				i := b.id - mkReturn
				if i < len(entries) {
					icon = entries[i].Item
				}
			}
		}
		if icon >= 0 {
			g.farmIcon(dst, icon, x+19, y+h/2)
			u.fitLabel(dst, x+40, y+max(2, (h-22)/2), w-48, b.label, 18, fg)
		} else {
			u.fitLabel(dst, x+8, y+max(2, (h-22)/2), w-16, b.label, 18, fg)
		}
	}
	msg := p.message
	if msg == "" && p.ticket == nil {
		msg = "Xem số lượng và xác nhận từng thao tác. Hủy không làm mất đồ."
	}
	fill(dst, 144, marketReceiptY, 992, marketReceiptH, invGreen)
	if p.flash > 0 && !u.reduced {
		border(dst, 144, marketReceiptY, 992, marketReceiptH, 2, farmAmber)
	}
	u.fitLabel(dst, 156, 594, 967, msg, 18, white)
	u.fitLabel(dst, 144, marketHelpY, 992, marketHelpText, marketHelpSize, farmMuted)
}
func (g *riverGame) consumeMarketClock() {
	if g.s == nil {
		return
	}
	records := g.s.DrainMarketClockEvents()
	if g.s.NearbyMarket() == r.MarketStallMode && len(records.Sales) > 0 {
		sale := records.Sales[len(records.Sales)-1]
		g.say(fmt.Sprintf("Khách mua %s %s · +%d xu chờ nhận.", sale.Item.Name(), marketSaleQuantity(sale), sale.Total()))
	}
	if g.s.NearbyMarket() == r.MarketFairMode && len(records.Returns) > 0 {
		g.say("Hội chợ đã đóng · hàng vừa được trả vào túi.")
	}
}
