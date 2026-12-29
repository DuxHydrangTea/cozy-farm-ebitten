//go:build !js

package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type mmoMarketScope struct {
	auth                  client.Auth
	conn                  *client.TownConnection
	stream, lease         uint64
	channel, actor, venue string
	mode                  r.MarketMode
	x, y                  float64
	facing                protocol.Direction
}
type mmoMarketReview struct {
	quote    mmoMarketQuote
	scope    mmoMarketScope
	state    *r.State
	revision int64
	readAt   time.Time
}
type mmoTownMarketUI struct {
	open, neutral                                      bool
	mode                                               r.MarketMode
	venue                                              string
	afterStopSeq                                       uint64
	readAt                                             time.Time
	read                                               *mmoMarketScope
	review                                             *mmoMarketReview
	slot, qty, percent, day, page, tab, focus, pressed int
	item                                               r.FarmItem
	message                                            string
}

func (p *mmoTownMarketUI) interrupt() {
	p.review = nil
	p.pressed = 0
	p.focus = tmClose
	p.neutral = true
}
func (g *mmoShell) marketScope() (mmoMarketScope, *r.State, bool) {
	s, ok := g.townCommandProjection()
	t := &g.town
	if !ok || s.NearTravel() || s.NearbyMarket() == 0 || !g.hasRevision || g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[g.commandOwner()] {
		return mmoMarketScope{}, nil, false
	}
	lease, live := t.conn.FishingModeLease()
	if !live || lease.TownGeneration == 0 {
		return mmoMarketScope{}, nil, false
	}
	return mmoMarketScope{g.auth, t.conn, t.conn.Generation(), lease.TownGeneration, t.joined.ChannelID, t.joined.PublicActorID, s.NearbyVenue(), s.NearbyMarket(), t.frame.Self.X, t.frame.Self.Y, t.frame.Self.Facing}, s, true
}
func (g *mmoShell) marketLocked() bool {
	_, unresolved := g.unresolved[g.commandOwner()]
	return g.pending != nil || g.commands.busy || g.commands.retry != nil || unresolved || g.cadencePending() || g.cadenceVisualActive() || g.inputFocusBlocked || g.refillAnomalyLocked() || g.townShop.open || g.journal.ui.open || g.shipping.open || g.building.open
}
func (g *mmoShell) marketProjection() (mmoMarketScope, *r.State, bool) {
	q, s, ok := g.marketScope()
	p := &g.townMarket
	return q, s, ok && p.open && p.mode == q.mode && p.venue == q.venue
}
func (g *mmoShell) openMMOTownMarket() bool {
	if g.marketLocked() || townDirection() != protocol.DirectionStop {
		return false
	}
	if _, ok := g.api.(client.ModeCommandAPI); !ok {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	q, s, ok := g.marketScope()
	if !ok {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	g.townMarket = mmoTownMarketUI{open: true, neutral: true, mode: q.mode, venue: q.venue, item: -1, qty: 1, percent: r.StallDefaultPercent, day: mmoMarketDefaultDay(s), focus: tmClose, afterStopSeq: g.town.frame.Snapshot.Sequence}
	g.beginMarketRead()
	return true
}
func (g *mmoShell) closeMMOTownMarket() {
	g.townMarket = mmoTownMarketUI{}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	g.inputFocusBlocked = true
}
func (g *mmoShell) beginMarketRead() {
	p := &g.townMarket
	if !p.open || g.marketLocked() {
		return
	}
	q, _, ok := g.marketProjection()
	if !ok {
		g.closeMMOTownMarket()
		return
	}
	p.interrupt()
	p.readAt = time.Time{}
	p.read = &q
	p.message = "Đang đọc dữ liệu sở hữu từ server…"
	a, api := g.auth, g.api
	g.start(func(ctx context.Context) mmoResult {
		out := loadMMO(ctx, api, a)
		out.marketRead = &q
		return out
	})
}
func (g *mmoShell) finishMarketRead(out mmoResult) {
	q := out.marketRead
	if q == nil || g.auth != q.auth {
		return
	}
	// Even a canceled modal cannot silently retain an access token which an
	// authorized full fetch rotated. Break the old room lease on rotation.
	if out.auth.Account != q.auth.Account || out.auth.FarmID != q.auth.FarmID || out.auth.AccessToken == "" {
		if out.auth.AccessToken == "" {
			g.resetSession()
		} else {
			g.recoverTownCommandView()
		}
		g.notice = mmoNotice(client.ErrIdentity)
		return
	}
	if out.auth.AccessToken != q.auth.AccessToken {
		g.invalidateMMOModeAuth()
		g.auth = out.auth
		g.notice = "Phiên đã đổi. Kết nối lại kênh trước khi giao dịch."
		return
	}
	p := &g.townMarket
	if p.read != q {
		return
	}
	p.read = nil
	current, _, ok := g.marketProjection()
	if !ok || current != *q || out.err != nil || out.state == nil || out.loaded.Profile.Account != q.auth.Account || out.loaded.Profile.FarmID != q.auth.FarmID || out.loaded.Farm.FarmID != q.auth.FarmID || !out.loaded.Farm.ModeCommandsBound || out.state.InTown() || out.state.InInterior() || out.loaded.Farm.Revision < max(g.lastRevision, g.acknowledgedFloor[g.commandOwner()], g.town.revisionFloor) || out.loaded.Farm.ServerTime.Before(g.loaded.Farm.ServerTime) || out.loaded.Farm.LastSimulatedAt.Before(g.loaded.Farm.LastSimulatedAt) {
		p.message = "Không xác nhận được quầy/phiên. Làm mới giá."
		p.readAt = time.Time{}
		if out.err != nil {
			p.message = mmoNotice(out.err)
		}
		if out.state != nil && !out.loaded.Farm.ModeCommandsBound {
			g.loaded.Farm.ModeCommandsBound = false
			g.recoverTownCommandView()
			g.notice = "Server chưa xác nhận giao dịch theo phiên."
		}
		return
	}
	if !g.installMMOSnapshot(out.loaded, out.state) {
		g.recoverTownCommandView()
		return
	}
	p.readAt = time.Now()
	p.afterStopSeq = g.town.frame.Snapshot.Sequence
	p.message = ""
	if !slices.Contains(mmoMarketDays(out.state), p.day) {
		p.day = mmoMarketDefaultDay(out.state)
	}
}
func (g *mmoShell) marketFresh(now time.Time) bool {
	p, f := &g.townMarket, g.loaded.Farm
	if p.readAt.IsZero() || now.Before(p.readAt) || f.ServerTime.Before(f.LastSimulatedAt) {
		return false
	}
	age := now.Sub(p.readAt)
	return age < 15*time.Second && f.ServerTime.Sub(f.LastSimulatedAt)+age < time.Minute
}
func isMMOMarketCommand(k protocol.CommandType) bool {
	switch k {
	case protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect, protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim:
		return true
	}
	return false
}
func (g *mmoShell) marketAfterFailure(message string, retry bool) {
	p := &g.townMarket
	if !p.open {
		return
	}
	p.interrupt()
	p.readAt = time.Time{}
	p.message = message
	if retry {
		p.message = "Chưa xác nhận · Đang tự xác minh lệnh cũ / Esc đăng xuất."
	}
}
func mmoMarketReceiptMessage(k protocol.CommandType, raw json.RawMessage) string {
	var v struct {
		Quantity int `json:"quantity"`
		Commerce struct {
			CoinDelta  int                        `json:"coin_delta"`
			UnitPrice  int                        `json:"unit_price"`
			Unclaimed  *int                       `json:"unclaimed_coins"`
			BuildStock *struct{ Kind, Delta int } `json:"build_stock"`
			Score      *int                       `json:"fair_score"`
		} `json:"commerce"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return "Server đã xác nhận."
	}
	c := v.Commerce
	switch k {
	case protocol.CommandMarketDeposit:
		return fmt.Sprintf("Đã trưng bày %d đơn vị · %d xu/đv.", v.Quantity, c.UnitPrice)
	case protocol.CommandMarketWithdraw:
		return fmt.Sprintf("Đã rút %d đơn vị vào túi.", v.Quantity)
	case protocol.CommandMarketReprice:
		return fmt.Sprintf("Đã đổi giá %d xu/đv · biên nhận cũ giữ nguyên.", c.UnitPrice)
	case protocol.CommandMarketCollect:
		if c.Unclaimed != nil {
			return fmt.Sprintf("Đã nhận %d xu · còn giữ %d xu.", c.CoinDelta, *c.Unclaimed)
		}
	case protocol.CommandMarketOpen:
		return "Quầy đã mở · khách mua theo giờ thực."
	case protocol.CommandMarketClose:
		return "Quầy đã đóng · hàng và xu vẫn giữ."
	case protocol.CommandFairEntry:
		return fmt.Sprintf("Đã dành %d đơn vị trưng bày · +1 điểm.", v.Quantity)
	case protocol.CommandFairReturn:
		return fmt.Sprintf("Đã nhận lại %d đơn vị vào túi.", v.Quantity)
	case protocol.CommandFairOrder:
		return fmt.Sprintf("Đã giao đơn · +%d xu, +2 điểm.", c.CoinDelta)
	case protocol.CommandFairClaim:
		if c.BuildStock != nil {
			return "Đã nhận Ghế ×1 vào kho xây dựng."
		}
		return fmt.Sprintf("Đã nhận %d xu.", c.CoinDelta)
	}
	return "Server đã xác nhận."
}
func (g *mmoShell) marketAfterCommit(message string) {
	p := &g.townMarket
	if !p.open {
		return
	}
	p.interrupt()
	p.qty = 1
	p.readAt = time.Now()
	p.afterStopSeq = g.town.frame.Snapshot.Sequence
	p.message = message
}
func (g *mmoShell) marketReview(req r.MarketRequest) {
	p := &g.townMarket
	if g.marketLocked() || !g.marketFresh(time.Now()) || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		p.message = "Cần đồng bộ và chờ server xác nhận đứng yên."
		return
	}
	scope, s, ok := g.marketProjection()
	if !ok {
		p.message = "Quầy hoặc phiên đã đổi."
		return
	}
	q, err := marketQuoteNative(s, req)
	if err != nil {
		p.message = marketError(err)
		return
	}
	p.review = &mmoMarketReview{q, scope, g.preview.s, g.loaded.Farm.Revision, p.readAt}
	p.focus = tmCancel
	p.pressed = 0
	p.message = ""
}
func (g *mmoShell) confirmMMOMarket() {
	p := &g.townMarket
	old := p.review
	if old == nil || g.marketLocked() || townDirection() != protocol.DirectionStop {
		return
	}
	scope, s, ok := g.marketProjection()
	if !ok || scope != old.scope || g.preview.s != old.state || g.loaded.Farm.Revision != old.revision || !p.readAt.Equal(old.readAt) || !g.marketFresh(time.Now()) || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại."
		return
	}
	q, err := marketQuoteNative(s, old.quote.request)
	if err != nil || !reflect.DeepEqual(q, old.quote) {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại."
		return
	}
	cmd, err := client.NewNonToolCommand(old.revision, q.command, q.payload)
	if err != nil {
		p.interrupt()
		p.message = "Không tạo được lệnh."
		return
	}
	p.interrupt()
	g.sendTownCommand(cmd)
	if g.pending != nil {
		p.message = "Chờ server xác nhận…"
	} else {
		p.message = g.notice
	}
}
func mmoMarketItems(s *r.State, mode r.MarketMode) []r.FarmItem {
	var items []r.FarmItem
	for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
		if s.BagQty(i) <= 0 {
			continue
		}
		if mode == r.MarketStallMode {
			if _, ok := s.StallUnitPrice(i, 100); !ok {
				continue
			}
		} else {
			if _, ok := r.FairEntryCategory(i); !ok {
				continue
			}
		}
		items = append(items, i)
	}
	return items
}
func mmoMarketDefaultDay(s *r.State) int {
	day := r.FairCalendarDay(s.Minutes)
	if r.IsFairDay(day) {
		return day
	}
	return r.FairNextDay(s.Minutes)
}
func mmoMarketDays(s *r.State) []int {
	day := mmoMarketDefaultDay(s)
	days := []int{day}
	if next := r.FairNextDay(s.Minutes); next != day {
		days = append(days, next)
	}
	for d := range s.FairMarketView().Instances {
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	return days
}
func (p *mmoTownMarketUI) req(action r.MarketAction) r.MarketRequest {
	return r.MarketRequest{Action: action, Slot: p.slot, Quantity: p.qty, Percent: p.percent, Item: p.item, Day: p.day}
}
func (p *mmoTownMarketUI) limits(s *r.State) (deposit, withdraw int) {
	if p.slot < 0 || p.slot >= r.StallSlotCount {
		return 0, 0
	}
	m := s.PlayerMarketView()
	x := m.Slots[p.slot]
	if m.IsOpen {
		return 0, 0
	}
	if _, ok := s.StallUnitPrice(p.item, p.percent); ok && (x.Quantity == 0 || x.Item == p.item) {
		deposit = max(0, min(s.BagQty(p.item), s.StallSlotLimit(p.item)-x.Quantity))
	}
	if x.Quantity > 0 {
		withdraw = min(x.Quantity, s.ItemRoom(x.Item))
	}
	return
}

const (
	tmClose = 2000 + iota
	tmRefresh
	tmStock
	tmHistory
	tmPrev
	tmNext
	tmMinus
	tmPlus
	tmOne
	tmLot
	tmDepositMax
	tmWithdrawMax
	tm90
	tm100
	tm110
	tmDeposit
	tmWithdraw
	tmPrice
	tmToggle
	tmCollect
	tmDayPrev
	tmDayNext
	tmEntry
	tmOrder
	tmClaim2
	tmClaim4
	tmCancel
	tmConfirm
	tmSlot   = 2100
	tmItem   = 2200
	tmReturn = 2300
)
const tmPageSize = 7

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
func marketNeutral() bool {
	if len(inpututil.AppendPressedKeys(nil)) != 0 || e.IsMouseButtonPressed(e.MouseButtonLeft) || e.IsMouseButtonPressed(e.MouseButtonRight) {
		return false
	}
	for _, pad := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(pad) {
			for _, b := range []e.StandardGamepadButton{e.StandardGamepadButtonRightBottom, e.StandardGamepadButtonRightRight, e.StandardGamepadButtonLeftLeft, e.StandardGamepadButtonLeftRight, e.StandardGamepadButtonLeftTop, e.StandardGamepadButtonLeftBottom} {
				if e.IsStandardGamepadButtonPressed(pad, b) {
					return false
				}
			}
		}
	}
	return true
}
func (g *mmoShell) updateMMOTownMarket() bool {
	p := &g.townMarket
	if !p.open {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	if g.marketLocked() {
		p.pressed = 0
		return true
	}
	scope, s, ok := g.marketProjection()
	if !ok {
		g.closeMMOTownMarket()
		g.notice = "Quầy hoặc vị trí đã đổi."
		return true
	}
	if old := p.review; old != nil && (scope != old.scope || g.preview.s != old.state || g.loaded.Farm.Revision != old.revision || !p.readAt.Equal(old.readAt) || !g.marketFresh(time.Now())) {
		p.interrupt()
		p.message = "Phiếu đã đổi hoặc dữ liệu cũ. Làm mới giá và xem lại."
	}
	if p.neutral {
		if marketNeutral() {
			p.neutral = false
			p.pressed = 0
		}
		return true
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.review != nil {
			p.interrupt()
		} else {
			g.closeMMOTownMarket()
		}
		return true
	}
	buttons := g.marketButtons(s)
	var active []int
	for _, b := range buttons {
		if b.enabled {
			active = append(active, b.id)
		}
	}
	i := slices.Index(active, p.focus)
	if i < 0 && len(active) > 0 {
		p.focus = active[0]
		i = 0
	}
	if len(active) > 0 {
		if key(e.KeyArrowUp) || key(e.KeyArrowLeft) || farmPadTap(e.StandardGamepadButtonLeftTop) || farmPadTap(e.StandardGamepadButtonLeftLeft) {
			p.focus = active[(i+len(active)-1)%len(active)]
			return true
		}
		if key(e.KeyArrowDown) || key(e.KeyArrowRight) || key(e.KeyTab) || farmPadTap(e.StandardGamepadButtonLeftBottom) || farmPadTap(e.StandardGamepadButtonLeftRight) {
			p.focus = active[(i+1)%len(active)]
			return true
		}
		if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
			g.marketActivate(s, p.focus)
			return true
		}
	}
	x, y := e.CursorPosition()
	hit := 0
	for _, b := range buttons {
		if b.enabled && b.b.contains(x, y) {
			hit = b.id
			break
		}
	}
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		p.pressed = hit
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		armed := p.pressed
		p.pressed = 0
		if armed != 0 && armed == hit {
			g.marketActivate(s, hit)
		}
	}
	return true
}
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
