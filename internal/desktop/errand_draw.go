package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/errands"
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

func (g *Game) ePlace(s errands.Stop) string { return s.Place().Label(g.vi) }
func (g *Game) eBack(back errands.Return) string {
	switch back {
	case errands.Farm:
		return g.tr("Farm", "Về trại")
	case errands.Bed:
		return g.tr("Bed", "Về giường")
	}
	return g.tr("Stay", "Ở lại")
}
func (g *Game) eButton(s *ebiten.Image, id int, name string, selected bool) {
	b := g.errandBox(id)
	paper := mint
	if selected {
		paper = maize
	}
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(s, x, y, w, h, paper)
	border(s, x, y, w, h, 1, deep)
	if selected {
		fill(s, x+2, y+2, 3, h-4, ink)
	}
	g.fitLabel(s, x+7, y+float64(b.h-16)/2, w-12, name, 14, ink)
}
func (g *Game) eWhen(l errands.Leg) string {
	d := &g.navView.errand.plan
	switch l.State {
	case errands.Pending:
		return g.tr("Finding route", "Đang dò đường")
	case errands.NoPath:
		return g.tr("No route", "Không có đường")
	case errands.NotReached:
		return g.tr("Not reached", "Chưa thể tới")
	}
	t, dark := d.Arrival(g.state.Clock, l)
	clock := timeText(t)
	if t >= farm.DayLength {
		clock = "23:59 " + g.tr("(cap)", "(dừng)")
	} else if dark {
		clock += " " + g.tr("(dusk)", "(tối)")
	}
	return fmt.Sprintf("~%ds · %s", d.Seconds(l), clock)
}
func (g *Game) eReturnDuration(l errands.Leg) string {
	if l.State == errands.Found {
		return fmt.Sprintf("~%ds", g.navView.errand.plan.Seconds(l))
	}
	return g.eWhen(l)
}
func (g *Game) eAdvice(s errands.Stop) (title, detail string) {
	v := &g.navView.errand
	if v.noteStop != s || v.noteState != g.state {
		v.note = errands.Counter(&g.state, s)
		v.noteStop = s
		v.noteState = g.state
	}
	n := v.note
	switch n.Status {
	case "ready":
		title = fmt.Sprintf("%s: %d", g.tr("Available now", "Có thể giao dịch"), n.Ready)
	case "no stock":
		title = g.tr("No sale stock in bag", "Túi không có hàng bán")
	case "coins":
		title = fmt.Sprintf("%s: %d", g.tr("Coins short", "Thiếu xu"), n.CoinsGap)
	case "coins and materials":
		title = fmt.Sprintf("%s: %d", g.tr("Need materials and coins", "Thiếu vật liệu và xu"), n.CoinsGap)
	case "materials":
		title = g.tr("Materials missing", "Thiếu vật liệu")
	case "seed space":
		title = g.tr("Need room for an in-season seed", "Cần chỗ cho hạt đúng mùa")
	case "pens full":
		title = g.tr("Eligible enclosures full", "Chuồng đã mở đều đầy")
	case "herd full":
		title = g.tr("Farm animal cap reached", "Đã đầy chỗ nuôi")
	case "all deeds":
		title = g.tr("All land deeds owned", "Đã mở hết đất")
	case "in chest":
		title = g.tr("The special is in the farmhouse chest", "Món đặc biệt đang ở rương nhà")
	case "pouch full":
		title = g.tr("Make room in the coin pouch", "Hãy tạo chỗ trong túi xu")
	}
	switch n.Kind {
	case "buy-seed", "buy-animal":
		name := g.item(n.Item)
		if n.Kind == "buy-animal" {
			name = g.navPen(n.Beast)
		}
		detail = fmt.Sprintf("%s: %s · %d %s · %d %s", g.tr("Cheapest single", "Mua lẻ rẻ nhất"), name, n.Price, g.tr("coins", "xu"), n.Balance, g.tr("left", "xu còn"))
	case "deed material", "special material":
		detail = fmt.Sprintf("%s: %d %s · %s: %d", g.tr("Need", "Thiếu"), n.Missing, g.item(n.Item), g.tr("in chest", "có ở rương"), n.Chest)
	case "deed coins", "deed ready":
		detail = fmt.Sprintf("%s: %d %s", g.tr("Next deed", "Giá mở đất"), n.Price, g.tr("coins", "xu"))
	case "sell":
		detail = fmt.Sprintf("%s: %s · +%d %s", g.tr("Sell one spare", "Bán một món dư"), g.item(n.Item), n.Price, g.tr("coins", "xu"))
	case "courier only":
		detail = g.tr("Keep the remaining stock for today's Courier.", "Giữ số hàng còn lại cho đơn giao hôm nay.")
	case "special in bag", "special in chest":
		detail = fmt.Sprintf("%s: %s · %d %s", g.tr("Today's special", "Món đặc biệt"), g.item(n.Item), n.Price, g.tr("coins", "xu"))
		if n.CoinsGap > 0 {
			detail += fmt.Sprintf(" · %s %d", g.tr("pouch short", "túi xu thiếu chỗ"), n.CoinsGap)
		}
	case "special cook":
		detail = g.tr("Bag ingredients suffice to cook ", "Đủ nguyên liệu trong túi để nấu ") + g.item(n.Item)
	default:
		detail = g.tr("Read-only preview. No inventory or money is reserved.", "Chỉ xem trước; không giữ vật phẩm hoặc trừ tiền.")
	}
	return
}
func (g *Game) errandDraw(s *ebiten.Image) {
	r := g.navFrame()
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	d := &g.navView.errand.plan
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{31, 40, 34, 205})
	fill(s, x, y, w, float64(r.h), cream)
	border(s, x, y, w, float64(r.h), 3, deep)
	g.label(s, x+22, y+13, g.tr("Town errand notebook", "Sổ lộ trình đi chợ"), 24, deep)
	g.eButton(s, eExit, g.tr("Back to atlas", "Về bản đồ"), false)
	speed := g.tr("Walk", "Đi bộ")
	if d.Sprint {
		speed = g.tr("Sprint", "Chạy")
	}
	g.eButton(s, eSpeed, speed, d.Sprint)
	g.eButton(s, eReturn, g.tr("Return: ", "Kết thúc: ")+g.eBack(d.Back), false)
	g.eButton(s, eCompare, g.tr("Compare routes", "So sánh đường"), d.Shortest)
	clear := g.tr("Clear list", "Xóa danh sách")
	if d.CanRestore() {
		clear = g.tr("Undo clear", "Khôi phục")
	}
	g.eButton(s, eClear, clear, false)
	g.eButton(s, ePin, g.tr("Pin next stop", "Ghim quầy kế"), false)
	g.label(s, x+24, y+109, g.tr("COUNTERS   ·   ADD / REMOVE", "CÁC QUẦY   ·   THÊM / BỎ"), 14, deep)
	right := g.errandBox(eOrder)
	g.label(s, float64(right.x), y+109, g.tr("ITINERARY   ·   ARRIVAL", "LỘ TRÌNH   ·   GIỜ ĐẾN"), 14, deep)
	trip := d.Trip(&g.state)
	for j := 0; j < 5; j++ {
		stop := errands.Stop(j + 1)
		prefix := "+  "
		if idx := d.Index(stop); idx >= 0 {
			prefix = fmt.Sprintf("%d.  ", idx+1)
		}
		g.eButton(s, eList+j, prefix+g.ePlace(stop), d.Focus == stop)
		if j >= d.Count {
			if j == 0 {
				g.fitLabel(s, float64(right.x+7), y+145, float64(right.w-12), g.tr("Choose a counter to plan your first stop.", "Hãy chọn một quầy để bắt đầu."), 15, line)
			}
			continue
		}
		stop = d.Order[j]
		b := g.errandBox(eOrder + j)
		bx, by, bw, bh := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		fill(s, bx, by, bw, bh, white)
		border(s, bx, by, bw, bh, 1, line)
		if d.Focus == stop {
			fill(s, bx+2, by+2, 3, bh-4, gold)
		}
		state := g.eWhen(trip.Arrivals[j])
		done := g.tr("Done", "Đã ghé")
		if d.Done[stop] {
			state = g.tr("Completed manually", "Đã đánh dấu")
			done = g.tr("Undo", "Bỏ dấu")
		}
		g.fitLabel(s, bx+8, by+2, bw-144, fmt.Sprintf("%d · %s", j+1, g.ePlace(stop)), 14, deep)
		g.fitLabel(s, bx+8, by+18, bw-144, state, 12, ink)
		g.eButton(s, eDone+j, done, d.Done[stop])
		g.eButton(s, eEarlier+j, "<", false)
		g.eButton(s, eLater+j, ">", false)
	}
	rem, n := d.Remaining()
	line := g.tr("No stops selected", "Chưa chọn quầy")
	if n > 0 || d.Back != errands.Stay {
		line = g.tr("Trip: ", "Chuyến đi: ") + g.eWhen(trip.Total)
		if n > 0 {
			line += "     |     " + g.tr("Next: ", "Kế: ") + g.ePlace(rem[0])
		}
		if d.Back != errands.Stay {
			line += "     |     " + g.tr("Return leg: ", "Chặng về: ") + g.eReturnDuration(trip.Return)
		}
	} else if d.Count > 0 {
		line = g.tr("All stops marked done.", "Đã đánh dấu xong mọi quầy.")
	}
	if f := trip.Fault; f.Kind != "" {
		switch f.Kind {
		case "counter":
			line = g.tr("No route to ", "Không có đường tới ") + g.ePlace(f.To)
			if f.From.Valid() {
				line += g.tr(" from ", " từ ") + g.ePlace(f.From)
			}
		case "town gate":
			line = g.tr("No path to the West gate.", "Không có đường tới cổng Tây.")
		case "farm gate":
			line = g.tr("No path to the East gate.", "Không có đường tới cổng Đông.")
		case "farm bed":
			line = g.tr("No route to the farmhouse bed.", "Không có đường tới giường ở trại.")
		}
	}
	g.fitLabel(s, x+24, y+338, w-48, line, 16, deep)
	compare := g.tr("Exact walking paths; excludes service and time spent at counters.", "Tính theo đường đi thật; chưa gồm thời gian dừng mua bán.")
	if d.Shortest && n > 0 {
		c := d.Compare(&g.state)
		if c.Best.State == errands.Found {
			seq := ""
			for _, stop := range c.Order {
				if !stop.Valid() {
					break
				}
				if seq != "" {
					seq += " > "
				}
				seq += g.ePlace(stop)
			}
			g.fitLabel(s, x+24, y+395, w-48, seq, 12, deep)
		}
		switch {
		case c.Best.State == errands.Pending:
			compare = g.tr("Comparing walkable routes…", "Đang so sánh các lộ trình…")
		case c.Best.State == errands.NoPath:
			compare = g.tr("No complete route for these stops.", "Không có đường qua đủ các quầy.")
		case c.Alternate:
			compare = g.tr("Another order is reachable.", "Có thứ tự khác đi được.")
		case c.CanApply:
			ticks := int(math.Floor(c.Saving))
			if ticks == 0 {
				compare = g.tr("Alternate order is under 1s faster.", "Đổi thứ tự tiết kiệm dưới 1 giây.")
			} else {
				compare = fmt.Sprintf("%s ~%ds", g.tr("Alternate order saves", "Đổi thứ tự tiết kiệm"), ticks)
			}
			g.eButton(s, eApply, g.tr("Apply order", "Áp dụng thứ tự"), false)
		default:
			compare = g.tr("Current order is already as fast.", "Thứ tự hiện tại đã nhanh nhất.")
		}
	}
	g.fitLabel(s, x+24, y+371, w-222, compare, 14, ink)
	title, detail := g.eAdvice(d.Focus)
	g.fitLabel(s, x+24, y+414, w-48, g.ePlace(d.Focus)+"    |    "+title, 16, deep)
	g.fitLabel(s, x+24, y+440, w-48, detail, 14, ink)
	f1 := g.tr("Arrows: focus / reorder    Enter: add or remove    D: done / undo    M: pin next", "Mũi tên: chọn / đổi vị trí   Enter: thêm / bỏ   D: đánh dấu   M: ghim kế")
	f2 := g.tr("W: walk/sprint    R: return    S: compare    P: apply    Delete: clear / restore    T: back", "W: tốc độ   R: chặng về   S: so sánh   P: áp dụng   Delete: xóa / khôi phục   T: quay lại")
	if g.activePad {
		f1 = g.tr("D-pad: focus / reorder   A: toggle   LB+A: done   LB+X: pin next", "D-pad: chọn / đổi vị trí   A: thêm bỏ   LB+A: đánh dấu   LB+X: ghim")
		f2 = g.tr("LS: speed   X: return   Y: compare   LB+Y: apply   RT: clear / undo   LT: back", "LS: tốc độ   X: chặng về   Y: so sánh   LB+Y: áp dụng   RT: xóa / khôi phục   LT: quay lại")
	}
	g.fitLabel(s, x+24, y+483, w-48, f1, 13, deep)
	g.fitLabel(s, x+24, y+505, w-48, f2, 13, deep)
	g.navView.painted = true
}
