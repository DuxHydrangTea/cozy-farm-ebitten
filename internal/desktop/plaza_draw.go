package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/plaza"
	"cozyfarm.local/golang/internal/town"
	"github.com/hajimehoshi/ebiten/v2"
)

func (g *Game) plazaDraw(s *ebiten.Image) {
	v := &g.plaza
	r := g.plazaFrame()
	x, y, w, h := float64(r.x), float64(r.y), float64(r.w), float64(r.h)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{31, 40, 34, 205})
	fill(s, x, y, w, h, cream)
	border(s, x, y, w, h, 3, deep)
	g.plazaBtn(s, plClose, g.tr("Close", "Đóng"), false)
	switch v.page {
	case fairPage:
		g.drawFestival(s, r)
	case cornersPage:
		g.drawCorners(s, r)
	case benchPage:
		g.drawTownBench(s, r)
	}
	v.painted = true
}
func festivalTime(clock float64) string {
	m := plaza.Minute(clock)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
func (g *Game) seasonField() string {
	if plaza.FieldCarry(&g.state) > 0 {
		return g.tr("Planted crops still grow after the season changes.", "Cây đã gieo vẫn lớn khi sang mùa mới.")
	}
	en := [...]string{"Spring berries; wheat can be sown year-round.", "Summer melons; level 3 unlocks sunflower.", "Fall pumpkins at level 1; moon plum at level 4.", "Snow turnip at level 2; wheat also grows in winter."}
	vi := [...]string{"Mùa xuân gieo quả mọng; lúa mì gieo quanh năm.", "Mùa hè gieo dưa; cấp 3 mở hướng dương.", "Mùa thu: bí ngô cấp 1, mận trăng cấp 4.", "Mùa đông: củ cải tuyết cấp 2, hoặc gieo lúa mì."}
	k := farm.Season(g.state.Day)
	return g.tr(en[k], vi[k])
}
func (g *Game) seasonMarket() string {
	q := plaza.Market(&g.state)
	status := g.tr("Need harvest", "Cần thu hoạch")
	switch q.Status {
	case plaza.SeedLevel:
		status = fmt.Sprintf("%s %d", g.tr("Seed needs level", "Hạt cần cấp"), q.Level)
	case plaza.PouchLimit:
		status = fmt.Sprintf("%s %d", g.tr("Coin room needed:", "Túi xu cần chỗ:"), q.Gap)
	case plaza.SellReady:
		status = g.tr("Ready to sell", "Có thể bán")
	case plaza.ChestStock:
		status = g.tr("Take from chest first", "Lấy từ rương trước")
		if q.Gap > 0 {
			status += fmt.Sprintf(" · %s %d", g.tr("coin room needed:", "túi xu cần chỗ:"), q.Gap)
		}
	}
	return fmt.Sprintf("%s %d %s · %s %d · %s %d · %s", g.item(q.Item), q.Price, g.tr("g each", "xu/món"), g.tr("Bag", "Túi"), q.Bag, g.tr("Chest", "Rương"), q.Chest, status)
}
func (g *Game) festivalETA() string {
	ph := plaza.Phase(&g.state)
	if ph != plaza.Before && ph != plaza.Open {
		return g.tr("Time pauses while you read. Return on the festival date.", "Giờ dừng khi đọc. Hãy quay lại vào ngày lễ hội.")
	}
	e := g.plaza.visit.Estimate(&g.state)
	if !e.Ready {
		return g.tr("Measuring the route to the plaza…", "Đang tính đường đến quảng trường…")
	}
	if !e.Reachable {
		return g.tr("No walkable route to the plaza.", "Không tìm được đường đi đến quảng trường.")
	}
	status := func(a plaza.Arrival) string {
		p := g.tr("before opening", "chưa mở")
		if a.Phase == plaza.Open {
			p = g.tr("open", "đang mở")
		} else if a.Phase == plaza.Closed {
			p = g.tr("too late", "quá muộn")
		}
		return festivalTime(a.Clock) + " (" + p + ")"
	}
	return g.tr("Walk arrives ", "Đi bộ đến ") + status(e.Walk) + g.tr("   |   Sprint ", "   |   Chạy đến ") + status(e.Run)
}
func (g *Game) drawFestival(s *ebiten.Image, r box) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	day := g.state.Day
	dates := plaza.Dates(&g.state)
	p := plaza.Phase(&g.state)
	lang := 0
	if g.vi {
		lang = 1
	}
	title := g.tr("Seasonal fair", "Lễ hội theo mùa")
	headline := g.tr("Festival schedule", "Lịch lễ hội")
	if d := dates[0]; d > 0 {
		title = plaza.FairLore(d).Title[lang]
		if d == day {
			headline = g.tr("TODAY'S FESTIVAL", "LỄ HỘI HÔM NAY")
		} else {
			headline = g.tr("UPCOMING FESTIVAL", "LỄ HỘI SẮP TỚI")
		}
	}
	fill(s, x+22, y+15, w-133, 83, deep)
	g.label(s, x+36, y+25, headline, 14, white)
	g.fitLabel(s, x+36, y+48, w-164, title, 29, cream)
	schedule := g.tr("Season finale · Fountain Plaza", "Ngày cuối mùa · Quảng trường đài phun nước") + " · " + festivalTime(town.FestivalOpen) + "–" + festivalTime(town.FestivalClose)
	g.fitLabel(s, x+27, y+114, w-54, schedule, 16, deep)
	status := g.tr("Schedule unavailable", "Chưa có lịch lễ hội")
	switch p {
	case plaza.OffDay, plaza.Closed:
		if dates[0] > 0 {
			status = fmt.Sprintf("%s %d", g.tr("Next fair: day", "Lễ hội tiếp theo: ngày"), dates[0])
		} else {
			status = g.tr("No later festival", "Không còn lễ hội")
		}
	case plaza.Before:
		status = fmt.Sprintf("%s %d %s", g.tr("Opens in", "Mở sau"), plaza.Countdown(&g.state), g.tr("in-game min", "phút trong game"))
	case plaza.Open:
		status = fmt.Sprintf("%s %d %s", g.tr("Now open; closes in", "Đang mở; đóng sau"), plaza.Countdown(&g.state), g.tr("in-game min", "phút trong game"))
	}
	g.label(s, x+27, y+141, status, 19, deep)
	g.fitLabel(s, x+27, y+178, w-55, g.festivalETA(), 16, ink)
	fill(s, x+24, y+216, w-48, 153, mint)
	if dates[0] > 0 {
		l := plaza.FairLore(dates[0])
		for i, n := range []string{"Mira", "Theo"} {
			g.fitLabel(s, x+37, y+231+float64(i)*26, w-74, n+": "+l.Lines[i][lang], 15, deep)
		}
	}
	g.fitLabel(s, x+37, y+291, w-74, g.tr("Farm today: ", "Nông trại hôm nay: ")+g.seasonField(), 15, deep)
	g.fitLabel(s, x+37, y+324, w-74, g.tr("Market today: ", "Chợ hôm nay: ")+g.seasonMarket(), 15, deep)
	if dates[0] > 0 {
		var days []string
		for _, d := range dates {
			if d > 0 {
				days = append(days, fmt.Sprint(d))
			}
		}
		g.fitLabel(s, x+26, y+405, w-54, g.tr("Upcoming days: ", "Các ngày lễ tới: ")+strings.Join(days, "  ·  "), 15, ink)
	}
	label := g.tr("Enter: pin plaza", "Enter: ghim quảng trường")
	if g.activePad {
		label = g.tr("A: pin plaza", "A: ghim quảng trường")
	}
	pinned := g.navView.guide.Pin.Place == nav.Plaza
	if pinned {
		label = g.tr("Plaza pinned", "Đã ghim quảng trường")
	}
	g.plazaBtn(s, plPin, label, pinned)
	g.plazaBtn(s, plCalendar, g.tr("Calendar", "Lịch mùa vụ"), false)
	g.fitLabel(s, x+26, y+510, w-54, g.tr("Free to visit. Reading doesn't spend time, buy or move anything.", "Ghé miễn phí. Đọc không tốn giờ, mua bán hay tự di chuyển."), 14, deep)
}
func (g *Game) drawCorners(s *ebiten.Image, r box) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	v := &g.plaza
	lang := 0
	if g.vi {
		lang = 1
	}
	g.label(s, x+25, y+23, g.tr("Town corners", "Góc phố"), 26, deep)
	g.label(s, x+26, y+63, fmt.Sprintf("%s %d/2", g.tr("Discovered", "Đã tìm"), v.corners.Count()), 16, ink)
	for i := 0; i < 2; i++ {
		k := plaza.Corner(i)
		a := k.Info()
		yy := y + 128 + float64(i)*112
		color := mint
		if v.focus == k {
			color = maize
		}
		fill(s, x+24, yy, w-48, 96, color)
		border(s, x+24, yy, w-48, 96, 1, deep)
		title := g.tr("Clue: ", "Gợi ý: ")
		line := a.Clue[lang]
		if v.corners.CanPin(k) {
			title = g.tr("Discovered: ", "Đã tìm: ")
			line = a.Note[lang]
			g.plazaBtn(s, plNook+i, g.tr("Pin", "Ghim"), v.focus == k)
		}
		g.fitLabel(s, x+39, yy+14, w-94, title+a.Place.Label(g.vi), 19, deep)
		g.fitLabel(s, x+39, yy+51, w-222, line, 15, ink)
	}
	g.fitLabel(s, x+26, y+410, w-54, g.tr("Walk into a corner to discover it. Reading clues does not count.", "Hãy đi bộ tới một góc phố. Đọc gợi ý không tính là đã tìm."), 15, deep)
	g.fitLabel(s, x+26, y+481, w-54, g.tr("Up/down: select. Enter/A: pin a discovered corner. Back keeps your pin.", "Lên/xuống: chọn. Enter/A: ghim góc đã tìm. Quay lại giữ nguyên ghim."), 14, deep)
}
func (g *Game) drawTownBench(s *ebiten.Image, r box) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	w0 := g.plaza.benchWait
	g.label(s, x+25, y+19, g.tr("Town bench", "Ghế nghỉ phố chợ"), 25, deep)
	explain := g.tr("No wait after dusk or on the final day.", "Không chờ sau hoàng hôn hoặc vào ngày cuối.")
	if w0.Seconds > 0 {
		explain = g.tr("Clock: ", "Giờ: ") + festivalTime(g.state.Clock) + " → " + festivalTime(g.state.Clock+w0.Seconds)
		msg := g.tr("Wait a little", "Nghỉ một lát")
		if w0.Opens {
			msg = g.tr("Wait until the fair opens", "Chờ đến khi hội mở")
		}
		g.plazaBtn(s, plRest, msg, true)
	}
	g.fitLabel(s, x+26, y+77, w-54, explain, 19, deep)
	g.fitLabel(s, x+26, y+111, w-54, g.tr("Rest only advances daylight; you stay on the same day.", "Nghỉ chỉ trôi giờ ban ngày, không sang ngày khác."), 15, ink)
	g.label(s, x+26, y+180, g.tr("Esc / B: leave", "Esc / B: rời ghế"), 14, deep)
}
