package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"

	"math"
	"strings"
)

func (g *riverGame) drawTownNotice(dst *e.Image) {
	if g.notice <= 0 || g.msg == "" {
		return
	}
	x, y := 373., 639.
	const w = 588.
	if _, ok := r.AffinityProfile(g.affinityNoticeID); ok {
		lines := townPortraitNoticeLayout(g.ui, g.msg)
		large := g.s != nil && g.s.ResidentMet(g.affinityNoticeID) && g.residentIdleAvailable(g.affinityNoticeID)
		geom := townPortraitNoticeGeometry(len(lines), large)
		fill(dst, geom.x, geom.y, geom.w, geom.h, rgb{40, 51, 43, 246})
		fill(dst, geom.x, geom.y, 3, geom.h, townSeed)
		if large {
			g.residentIdleSprite(dst, g.affinityNoticeID, geom.x+7, geom.y+(geom.h-geom.portrait)/2, geom.portrait, false)
		} else {
			geom.textOffset = 14
		}
		textDY := (geom.h - townPortraitNoticeHeight(len(lines))) / 2
		for _, l := range lines {
			color := cream
			if l.receipt {
				color = townSeed
			}
			g.ui.fitLabel(dst, geom.x+geom.textOffset, geom.y+l.y+textDY, townPortraitNoticeWidth, l.text, l.size, color)
		}
		return
	}
	fill(dst, x, y, w, 66, rgb{40, 51, 43, 246})
	fill(dst, x, y, 3, 66, townSeed)
	offset := 14.0
	available := w - offset - 14
	txt := g.msg
	lines := []string{txt}
	if g.ui.measure(txt, 17) > available {
		words := strings.Fields(txt)
		a := ""
		for i, z := range words {
			if i > 0 && g.ui.measure(a+" "+z, 17) > available {
				lines = []string{a, strings.Join(words[i:], " ")}
				break
			}
			if a != "" {
				a += " "
			}
			a += z
		}
	}
	if len(lines) == 1 {
		g.ui.fitLabel(dst, x+offset, y+20, available, txt, 18, cream)
		return
	}
	for i, l := range lines {
		g.ui.fitLabel(dst, x+offset, y+7+float64(i*24), available, l, 17, cream)
	}
}

const townPortraitNoticeWidth = 472.0

func townPortraitNoticeHeight(lines int) float64 { return max(66., float64(lines*20+8)) }

type portraitNoticeGeometry struct {
	x, y, w, h, portrait, textOffset float64
}

func townPortraitNoticeGeometry(lines int, large bool) portraitNoticeGeometry {
	h := townPortraitNoticeHeight(lines)
	if large {
		// Keep the notice below the fishing HUD (ends at 599) and
		// between the town action and bag buttons, with text width unchanged.
		h = max(104., h)
		return portraitNoticeGeometry{362, 705 - h, 610, h, 96, 110}
	}
	return portraitNoticeGeometry{373, 705 - h, 588, h, 64, 82}
}

type townPortraitNoticeLine struct {
	text    string
	y, size float64
	receipt bool
}

func townPortraitNoticeLayout(u *Game, msg string) []townPortraitNoticeLine {
	body, receipt := msg, ""
	if at := strings.LastIndex(msg, " · +"); at >= 0 {
		body, receipt = msg[:at], strings.TrimSpace(msg[at+len(" · "):])
	}
	wrap := func(text string, size float64) []string {
		var lines []string
		line := ""
		for _, word := range strings.Fields(text) {
			candidate := strings.TrimSpace(line + " " + word)
			if line != "" && u.measure(candidate, size) > townPortraitNoticeWidth {
				lines = append(lines, line)
				line = word
			} else {
				line = candidate
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
		return lines
	}
	size := 17.0
	maxLines := 3
	lines := wrap(body, size)
	if len(lines) > maxLines {
		size = 16
		lines = wrap(body, size)
	}
	if len(lines) > maxLines {
		lines = append(lines[:maxLines-1], strings.Join(lines[maxLines-1:], " "))
	}
	total := len(lines)
	if receipt != "" {
		total++
	}
	y := (townPortraitNoticeHeight(total) - float64(20*total)) / 2
	out := make([]townPortraitNoticeLine, 0, total)
	for _, line := range lines {
		out = append(out, townPortraitNoticeLine{line, y, size, false})
		y += 20
	}
	if receipt != "" {
		out = append(out, townPortraitNoticeLine{receipt, y, 17, true})
	}
	return out
}

// Pin positions are presentation only. The fishing stance is close to
// landmark 3; put its badge above-left and use a leader to the real stance.
func townMapPinBox(px, py float64, key string) (float64, float64) {
	if key == "F" {
		return px - 14, py - 24
	}
	return px + 12, py + 9
}

// For twelve rows retain the usual 18/14 logical font pair. Use the
// previously unused strip below the legend title and move its own footer.
func townLegendLayout(n int) (start, spacing, footer float64) {
	if n >= 12 {
		return 195, min(31., 341./float64(max(1, n-1))), 585
	}
	return 207, min(58., 310./float64(max(1, n-1))), 563
}

func townMapFixtureHasPin(f rc.TownFixture, hasGarden bool) bool {
	return f.Approach != nil && !(hasGarden && f.ID == rc.CommunityGardenBoardFixtureID)
}
func townMapGeometry(cols, rows int) (x, y, w, h, scale float64) {
	scale = math.Min(625/float64(cols), 472/float64(rows))
	w, h = scale*float64(cols), scale*float64(rows)
	x = 127 + (625-w)*.5
	y = 149 + (472-h)*.5
	return
}

// A local plan, not a farm minimap or a fast-travel menu. World, markers,
// roads and actual positions all come from the same validated town.
func (g *riverGame) drawTownMap(dst *e.Image) {
	g.drawTownMapWithGarden(dst, g.gardenPhaseForDraw())
}
func (g *riverGame) drawTownMapWithGarden(dst *e.Image, phase r.GardenPhase) {
	scene := g.renderState()
	t := &rc.Active().Town
	garden, gardenApproach, hasGarden := rc.CommunityGardenLandmark(t)
	g.townGround.resolve(t)
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{16, 31, 26, 172})
	bevel(dst, 96, 53, 1088, 612, paper)
	u.label(dst, 123, 73, "Toàn cảnh  /  "+t.Name, 30, bark)
	g.riverButton(dst, riverMapClose)
	x, y, w, h, scale := townMapGeometry(t.Cols, t.Rows)
	fill(dst, x-4, y-4, w+8, h+8, deep)
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Scale(scale/r.Tile, scale/r.Tile)
	op.GeoM.Translate(x, y)
	dst.DrawImage(g.townSurveyWithGarden(t, phase), &op)
	toMap := func(vx, vy float64) (float64, float64) { return x + vx/r.Tile*scale, y + vy/r.Tile*scale }
	fill(dst, 780, 149, 371, 472, deep)
	u.label(dst, 800, 166, "ĐỊA ĐIỂM", 18, townSeed)
	places := 0
	for _, f := range t.Fixtures {
		if townMapFixtureHasPin(f, hasGarden) {
			places++
		}
	}
	n := places + 2 + len(t.Landmarks)
	start, spacing, footer := townLegendLayout(n)
	row := 0
	pin := func(p r.Cell, key, name, detail string, ink rgb) {
		v := p.Center()
		px, py := toMap(v.X, v.Y)
		ax, ay := px, py
		px, py = townMapPinBox(ax, ay, key)
		if key == "F" || hasGarden && p == townPt(garden.Cell) {
			if key != "F" {
				v := townPt(gardenApproach).Center()
				ax, ay = toMap(v.X, v.Y)
			}
			// Dark outline then contrast ink, ending at the true cell.
			stroke(dst, px, py, ax, ay, 3, deep)
			stroke(dst, px, py, ax, ay, 1.5, ink)
			dot(dst, ax, ay, 2, ink)
		}
		fill(dst, px-10, py-11, 21, 22, deep)
		u.center(dst, px, py-11, key, 16, ink)
		yy := start + float64(row)*spacing
		fill(dst, 800, yy, 28, 28, ink)
		u.center(dst, 814, yy+1, key, 19, deep)
		if n == 11 {
			u.fitLabel(dst, 841, yy-2, 296, name, 17, cream)
			u.fitLabel(dst, 841, yy+15, 291, detail, 13, paper)
		} else if n >= 9 {
			u.fitLabel(dst, 841, yy-2, 296, name, 18, cream)
			u.fitLabel(dst, 841, yy+17, 291, detail, 14, paper)
		} else {
			u.fitLabel(dst, 841, yy-2, 296, name, 20, cream)
			u.fitLabel(dst, 841, yy+21, 291, detail, 15, paper)
		}
		row++
	}
	for _, f := range t.Fixtures {
		if !townMapFixtureHasPin(f, hasGarden) {
			continue
		}
		switch f.Service {
		case "seed_shop":
			pin(townPt(*f.Approach), "G", f.Name, "Mua hạt giống và thức ăn", townSeed)
		case "produce_market":
			pin(townPt(*f.Approach), "C", f.Name, "Bán hàng · giao đơn cư dân", townSale)
		case "blacksmith":
			pin(townPt(*f.Approach), "R", f.Name, "Nâng cấp rìu và cuốc", maize)
		case "talk":
			switch f.ID {
			case r.KitchenVenue:
				pin(townPt(*f.Approach), "B", "Bếp quán trọ", "Học món từ Chị Hoa", maize)
			case r.PlayerStallVenue:
				pin(townPt(*f.Approach), "Q", f.Name, "Trưng bày · 09:00–17:00", townSale)
			case r.ProduceFairVenue:
				pin(townPt(*f.Approach), "H", f.Name, fmt.Sprintf("Hội ngày %d · 09:00–17:00", r.FairNextDay(scene.Minutes)), maize)
			default:
				pin(townPt(*f.Approach), "N", f.Name, "Gặp người dân", maize)
			}
		}
	}
	pin(r.TownExit(), "V", "Lối về nông trại", "Đến cạnh biển rồi tương tác", cream)
	for i, p := range t.Landmarks {
		detail := "Đường đi bộ"
		if hasGarden && p.ID == garden.ID {
			detail = "Đến bảng dự án · E / X"
		}
		pin(townPt(p.Cell), fmt.Sprint(i+1), p.Name, detail, townSeed)
	}
	for _, spot := range r.FishingSpots() {
		if spot.ID == r.FishingTownPond {
			pin(spot.Stance, "F", "Ao câu · Chú Đức", "Bờ nam, hướng bắc · nhận cần", maize)
		}
	}
	px, py := toMap(scene.Player.X, scene.Player.Y)
	border(dst, px-7, py-7, 15, 15, 3, white)
	// Hollow marker leaves the actual player visible.
	u.label(dst, 801, footer, "□  Bạn đang ở đây", 19, white)
	u.fitLabel(dst, 130, 627, 965, fmt.Sprintf("%d × %d ô   ·   Không dịch chuyển khi xem bản đồ", t.Cols, t.Rows), 16, bark)
}
