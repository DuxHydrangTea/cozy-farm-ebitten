package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/journal"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type journalView struct {
	parcel                       journal.Event // Successful typed parcel handoff in this action frame.
	sponsor                      journal.Event // Verified successful combined deed, consumed in this step.
	book                         journal.Book
	epoch                        uint64
	filter                       journal.Filter
	neighbor                     journal.Neighbor
	offset                       int
	summary, previous, fromPause bool
}
type journalFrame struct {
	epoch  uint64
	source journal.Source
	before journal.Stamp
	active bool
}

func (g *Game) journalBefore() journalFrame {
	g.journal.sponsor = journal.Event{}
	g.journal.parcel = journal.Event{}
	c := journalFrame{epoch: g.journal.epoch, active: true, source: journal.Farm}
	// Only gameplay and actual transaction panels yield events. Read-only
	// panels, photo composition, profile recovery and menu/account settings
	// do not become a newly earned balance or a new animal in the log.
	switch g.menu {
	case playing, sleep, chest, care, rehomePanel, planning, artisanPanel, plazaPanel, focusPanel:
	case merchant, pairBench:
		c.source = journal.Trade
	case neighbor, courier:
		c.source = journal.Quest
	default:
		c.active = false
		return c
	}
	c.before = journal.Probe(&g.state)
	return c
}
func (g *Game) journalAfter(c journalFrame) {
	if c.active && c.epoch == g.journal.epoch {
		g.journal.book.Record(c.before, &g.state, c.source)
		q := g.journal.parcel
		if c.source == journal.Quest && q.Kind == journal.Courier && q.Day == g.state.Day &&
			c.before.OrderClaimDay < g.state.Day && g.state.OrderClaimDay == g.state.Day {
			g.journal.book.Add(q)
		}
		p := g.journal.sponsor
		if c.source == journal.Trade && p.Kind == journal.Courier && p.Day == g.state.Day &&
			c.before.OrderClaimDay < g.state.Day && g.state.OrderClaimDay == g.state.Day &&
			g.state.Level == c.before.Level+1 {
			g.journal.book.Add(p)
		}
	}
}
func (g *Game) journalParcel(r orders.ParcelReceipt) {
	if r.Day != g.state.Day || r.Qty != 2 || r.Coins <= 0 || r.Kind != orders.Breakfast && r.Kind != orders.Specialty {
		return
	}
	marker := 0
	if r.Kind == orders.Specialty {
		marker = -1
	}
	g.journal.parcel = journal.Event{Kind: journal.Courier, Source: journal.Quest, Neighbor: marker, Delta: 2, Day: r.Day, Minute: journal.Minute(g.state.Clock)}
}
func (g *Game) journalSponsor(item, n int) {
	if item <= 0 || item >= farm.NumItems || n < 1 || n > 4 {
		return
	}
	g.journal.sponsor = journal.Event{Kind: journal.Courier, Source: journal.Quest, Item: item, Delta: n, Day: g.state.Day, Minute: journal.Minute(g.state.Clock)}
}
func (g *Game) journalReset() { g.journal = journalView{epoch: g.journal.epoch + 1}; g.journalClear() }
func (g *Game) journalRestore(saved journalView) {
	saved.epoch = g.journal.epoch + 1
	g.journal = saved
	g.journalClear()
}
func (g *Game) journalClear() {
	if g.pressedButton >= journalBack && g.pressedButton <= journalLast {
		g.pressedButton = 0
	}
}
func (g *Game) openJournal() {
	if g.menu != playing && g.menu != paused {
		return
	}
	g.journal.fromPause = g.menu == paused
	g.journal.summary = false
	g.journal.previous = false
	g.enter(journalPanel)
	g.journalClear()
}
func (g *Game) journalBack() {
	v := &g.journal
	if v.summary {
		v.summary = false
		v.previous = false
		g.journalClear()
		return
	}
	if v.fromPause {
		g.enter(paused)
	} else {
		g.enter(playing)
	}
	v.fromPause = false
}

const (
	journalBack = 621 + iota
	journalSummary
	journalNeighbors
	journalToday
	journalYesterday
	journalFirst = 630
	journalLast  = 634
	journalPage  = 9
)

func (g *Game) journalRect(id int) box {
	x, y := (g.w-752)/2, 57
	switch id {
	case journalBack:
		return box{x + 642, y + 20, 84, 31}
	case journalSummary:
		return box{x + 475, y + 20, 156, 31}
	case journalNeighbors:
		return box{x + 300, y + 20, 163, 31}
	case journalToday:
		return box{x + 25, y + 81, 218, 33}
	case journalYesterday:
		return box{x + 258, y + 81, 218, 33}
	default:
		if id >= journalFirst && id <= journalLast {
			return box{x + 24 + 142*(id-journalFirst), y + 78, 130, 32}
		}
	}
	return box{}
}
func (g *Game) journalHit(i input) int {
	ids := []int{journalBack}
	if g.journal.summary {
		ids = append(ids, journalToday, journalYesterday)
	} else {
		ids = append(ids, journalSummary)
		if g.journal.filter == journal.QuestOnly {
			ids = append(ids, journalNeighbors)
		}
		for j := journalFirst; j <= journalLast; j++ {
			ids = append(ids, j)
		}
	}
	for _, id := range ids {
		if g.journalRect(id).contains(i.mx, i.my) {
			return id
		}
	}
	return 0
}
func (g *Game) journalInput(i input) error {
	v := &g.journal
	if i.back || i.pause || i.openJournal {
		g.journalBack()
		return nil
	}
	hit := 0
	if i.click || i.release {
		h := g.journalHit(i)
		if !g.clickButton(i, h) {
			return nil
		}
		hit = h
	}
	if hit == journalBack {
		g.journalBack()
		return nil
	}
	if v.summary {
		if i.journalSummary {
			g.journalBack()
			return nil
		}
		if i.bagLeft || hit == journalToday {
			v.previous = false
		}
		if (i.bagRight || hit == journalYesterday) && g.state.Day > 1 {
			v.previous = true
		}
		return nil
	}
	if i.journalSummary || hit == journalSummary {
		v.summary = true
		v.previous = false
		return nil
	}
	if i.journalFilter {
		v.filter = (v.filter + 1) % 5
		v.offset = 0
		return nil
	}
	if i.journalNeighbor || hit == journalNeighbors {
		if v.filter == journal.QuestOnly {
			v.neighbor = (v.neighbor + 1) % 3
			v.offset = 0
		}
		return nil
	}
	if hit >= journalFirst && hit <= journalLast {
		v.filter = journal.Filter(hit - journalFirst)
		v.offset = 0
		return nil
	}
	end := max(0, len(v.book.Visible(v.filter, v.neighbor))-journalPage)
	if i.bagHome {
		v.offset = 0
	} else if i.bagEnd {
		v.offset = end
	} else {
		v.offset = max(0, min(end, v.offset+flag(i.down)-flag(i.up)+i.roll+journalPage*(flag(i.bagPageNext)-flag(i.bagPagePrev))))
	}
	return nil
}
func (g *Game) journalKind(e journal.Event) string {
	switch e.Kind {
	case journal.Item:
		return fmt.Sprintf("%+d %s", e.Delta, g.item(e.Item))
	case journal.Coins:
		return fmt.Sprintf(g.tr("%+d coins", "%+d xu"), e.Delta)
	case journal.Level:
		return fmt.Sprintf(g.tr("Farm expanded to level %d", "Nông trại lên cấp %d"), e.Delta)
	case journal.Sleep:
		return g.tr("Rested until morning", "Đã ngủ đến sáng")
	case journal.Gate:
		if e.Delta == farm.Town {
			return g.tr("Arrived in Shop Town", "Đã đến thị trấn")
		}
		return g.tr("Returned to the farm", "Đã về nông trại")
	case journal.Season:
		en := []string{"Spring", "Summer", "Autumn", "Winter"}
		vi := []string{"Mùa xuân", "Mùa hè", "Mùa thu", "Mùa đông"}
		i := max(0, min(3, e.Delta))
		return fmt.Sprintf(g.tr("%s began", "%s bắt đầu"), g.tr(en[i], vi[i]))
	case journal.Accepted:
		return fmt.Sprintf(g.tr("%s: accepted %d %s", "%s: nhận đơn %d %s"), town.Name(e.Neighbor), e.Delta, g.item(e.Item))
	case journal.Delivered:
		return fmt.Sprintf(g.tr("%s: delivered %d %s", "%s: giao %d %s"), town.Name(e.Neighbor), e.Delta, g.item(e.Item))
	case journal.Expired:
		return fmt.Sprintf(g.tr("%s: %s order expired", "%s: đơn %s hết hạn"), town.Name(e.Neighbor), g.item(e.Item))
	case journal.Courier:
		if e.Item == 0 {
			if e.Neighbor == -1 {
				return g.tr("Courier: specialty basket delivered", "Giao hàng: đã giao giỏ đặc sản")
			}
			return g.tr("Courier: breakfast basket delivered", "Giao hàng: đã giao giỏ bữa sáng")
		}
		return fmt.Sprintf(g.tr("Courier: delivered %d %s", "Giao hàng: gửi %d %s"), e.Delta, g.item(e.Item))
	case journal.Arrived:
		return fmt.Sprintf(g.tr("Arrived on the farm: %s", "Về nông trại: %s"), g.penName(e.Beast))
	case journal.Rehomed:
		return fmt.Sprintf(g.tr("Found a new home: %s", "Đã tìm nhà mới: %s"), g.penName(e.Beast))
	}
	return ""
}
func (g *Game) journalDraw(s *ebiten.Image) {
	v := &g.journal
	x, y := float64((g.w-752)/2), 57.
	paper, ink, soft, black := cream, deep, trackDark, wood
	if g.highContrast {
		paper, ink, soft, black = white, rgb{20, 24, 22, 255}, rgb{221, 223, 221, 255}, rgb{15, 17, 17, 255}
	}
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{29, 40, 32, 145})
	fill(s, x+4, y+6, 752, 488, rgb{27, 33, 28, 145})
	fill(s, x, y, 752, 488, paper)
	border(s, x, y, 752, 488, 3, ink)
	title := g.tr("Farm Daybook", "Nhật ký nông trại")
	if v.summary {
		title = g.tr("Daybook summary", "Tổng kết nhật ký")
	}
	g.label(s, x+25, y+22, title, 23, ink)
	btn := func(h int, str string, on bool) {
		r := g.journalRect(h)
		bg, fg := soft, ink
		if on {
			bg, fg = ink, paper
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+9), float64(r.y+(r.h-16)/2), float64(r.w-18), str, 14, fg)
	}
	btn(journalBack, g.tr("Back", "Quay lại"), true)
	retention := g.tr("Session only. No recorded history is loaded from a save.", "Chỉ ghi trong phiên này. Không lấy lịch sử từ file lưu.")
	if v.book.Limited() {
		retention = g.tr("Only the latest 36 events are kept; older days can be incomplete.", "Chỉ giữ 36 sự kiện mới nhất; ngày cũ có thể không đầy đủ.")
	}
	if v.summary {
		g.fitLabel(s, x+25, y+57, 700, retention, 14, black)
		day := g.state.Day
		btn(journalToday, g.tr("Today", "Hôm nay"), !v.previous)
		if day <= 1 {
			btn(journalYesterday, g.tr("Yesterday: not available", "Hôm qua: chưa có"), false)
		} else {
			btn(journalYesterday, g.tr("Yesterday", "Hôm qua"), v.previous)
			if v.previous {
				day--
			}
		}
		summary := v.book.Summary(day)
		g.fitLabel(s, x+25, y+133, 703, fmt.Sprintf(g.tr("Day %d  ·  %d retained events", "Ngày %d  ·  %d sự kiện còn ghi"), day, summary.Events), 19, ink)
		cells := [][2]string{
			{g.tr("Coin flow", "Dòng xu"), fmt.Sprintf(g.tr("In %d    Out %d", "Vào %d    Ra %d"), summary.CoinIn, summary.CoinOut)},
			{g.tr("Bag movement", "Thay đổi trong túi"), fmt.Sprintf(g.tr("In %d    Out %d", "Vào %d    Ra %d"), summary.UnitIn, summary.UnitOut)},
			{g.tr("Neighbor orders", "Đơn của hàng xóm"), fmt.Sprintf(g.tr("Accepted %d · Delivered %d · Expired %d", "Nhận %d · Giao %d · Hết hạn %d"), summary.Accepted, summary.Delivered, summary.Expired)},
			{g.tr("Animals", "Vật nuôi"), fmt.Sprintf(g.tr("Arrived %d · Rehomed %d", "Về trại %d · Chuyển nhà %d"), summary.Arrivals, summary.Rehomes)},
			{g.tr("Travel and rest", "Đi lại và nghỉ"), fmt.Sprintf(g.tr("Gates %d · Sleeps %d · Courier %d", "Qua cổng %d · Ngủ %d · Giao hàng %d"), summary.Gates, summary.Rests, summary.Courier)},
			{g.tr("Largest net item change", "Vật phẩm thay đổi nhiều nhất"), g.tr("None", "Không có")},
		}
		if summary.Top > 0 {
			cells[5][1] = fmt.Sprintf("%+d %s", summary.TopDelta, g.item(summary.Top))
		}
		for j, d := range cells {
			xx, yy := x+25+float64(j%2)*353, y+171+float64(j/2)*79
			fill(s, xx, yy, 344, 69, soft)
			g.fitLabel(s, xx+11, yy+10, 322, d[0], 16, ink)
			g.fitLabel(s, xx+11, yy+39, 322, d[1], 15, ink)
		}
		g.fitLabel(s, x+25, y+416, 702, fmt.Sprintf(g.tr("Farm %d  ·  Trade %d  ·  Quests %d  ·  Travel %d", "Nông trại %d  ·  Mua bán %d  ·  Đơn hàng %d  ·  Chuyến đi %d"), summary.BySource[journal.Farm], summary.BySource[journal.Trade], summary.BySource[journal.Quest], summary.BySource[journal.Travel]), 13, black)
		h := g.tr("Left/right: date  ·  T / Esc: back to journal", "Trái/phải: đổi ngày  ·  T / Esc: về nhật ký")
		if g.activePad {
			h = g.tr("D-pad left/right: date  ·  RB / B: back to journal", "D-pad trái/phải: đổi ngày  ·  RB / B: về nhật ký")
		}
		g.fitLabel(s, x+25, y+446, 702, h, 14, black)
		return
	}
	button := g.tr("T: Summary", "T: Tổng kết")
	if g.activePad {
		button = g.tr("RB: Summary", "RB: Tổng kết")
	}
	btn(journalSummary, button, false)
	if v.filter == journal.QuestOnly {
		name := []string{g.tr("All neighbors", "Mọi hàng xóm"), "Mira", "Theo"}[v.neighbor]
		key := "R: "
		if g.activePad {
			key = "L3: "
		}
		btn(journalNeighbors, key+name, false)
	}
	for i, text := range []string{g.tr("All", "Tất cả"), g.tr("Farm", "Nông trại"), g.tr("Trade", "Mua bán"), g.tr("Quests", "Nhiệm vụ"), g.tr("Travel", "Chuyến đi")} {
		btn(journalFirst+i, text, int(v.filter) == i)
	}
	shown := v.book.Visible(v.filter, v.neighbor)
	v.offset = max(0, min(v.offset, len(shown)-journalPage))
	if len(shown) == 0 {
		txt := g.tr("No events recorded in this session yet.", "Phiên này chưa ghi sự kiện nào.")
		if v.book.Count() > 0 {
			txt = g.tr("No events match this filter.", "Không có sự kiện nào khớp bộ lọc.")
		}
		if v.filter == journal.TravelOnly {
			txt = g.tr("No gate crossings this session.", "Chưa ghi chuyến qua cổng trong phiên này.")
		}
		g.fitLabel(s, x+25, y+147, 702, txt, 17, ink)
	}
	for j := 0; j < min(journalPage, len(shown)-v.offset); j++ {
		e := shown[v.offset+j]
		yy := y + 123 + 29*float64(j)
		if j%2 == 0 {
			fill(s, x+25, yy, 702, 26, soft)
		}
		stamp := fmt.Sprintf(g.tr("Day %d · %02d:%02d", "Ngày %d · %02d:%02d"), e.Day, e.Minute/60, e.Minute%60)
		g.fitLabel(s, x+35, yy+5, 153, stamp, 13, black)
		g.fitLabel(s, x+204, yy+5, 508, g.journalKind(e), 15, ink)
	}
	g.fitLabel(s, x+25, y+403, 703, retention, 15, black)
	key := g.tr("Tab: filter  ·  Up/down: scroll  ·  L / Esc: close", "Tab: lọc  ·  Lên/xuống: cuộn  ·  L / Esc: đóng")
	if g.activePad {
		key = g.tr("LB: filter  ·  D-pad: scroll  ·  B: close", "LB: lọc  ·  D-pad: cuộn  ·  B: đóng")
	}
	g.fitLabel(s, x+25, y+449, 704, key, 14, ink)
}
func (g *Game) setupJournalSmoke(summary bool) error {
	g.state.Area = farm.Town
	g.state.Player = world.Stalls[trade.Seeds]
	run := func(i input) error { return g.step(i) }
	if e := run(input{slot: -1, interact: true}); e != nil {
		return e
	}
	if g.menu != merchant || g.market.counter != trade.Seeds {
		return fmt.Errorf("Daybook fixture cannot open Seeds")
	}
	r := trade.Rows(&g.state, trade.Seeds, false)
	if len(r) == 0 {
		return fmt.Errorf("Daybook fixture has no seed quote")
	}
	g.market.quote, g.market.painted = r[0], true
	if e := run(input{slot: -1, ok: true}); e != nil {
		return e
	}
	if e := run(input{slot: -1, back: true}); e != nil {
		return e
	}
	if g.journal.book.Summary(g.state.Day).CoinOut != 5 {
		return fmt.Errorf("Daybook fixture did not record actual seed purchase")
	}
	g.state.Area = farm.Farm
	g.state.Player = world.BedPos
	g.state.Clock = farm.Dusk
	if e := run(input{slot: -1, interact: true}); e != nil {
		return e
	}
	if e := run(input{slot: -1, nav: true}); e != nil {
		return e
	}
	if e := run(input{slot: -1, ok: true}); e != nil {
		return e
	}
	if g.state.Day != 2 || g.journal.book.Summary(2).Rests != 1 {
		return fmt.Errorf("Daybook fixture did not record actual sleep")
	}
	if e := run(input{slot: -1, openJournal: true}); e != nil {
		return e
	}
	if summary {
		if e := run(input{slot: -1, journalSummary: true}); e != nil {
			return e
		}
		if e := run(input{slot: -1, bagRight: true}); e != nil {
			return e
		}
	}
	if g.menu != journalPanel || g.journal.summary != summary {
		return fmt.Errorf("Daybook fixture could not open view")
	}
	return nil
}
