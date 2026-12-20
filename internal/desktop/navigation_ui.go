package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type navView struct {
	transplant                       nav.Transplant
	transWait                        bool
	errand                           errandView
	labelBoxes                       [nav.SouthFlowers + 1]box // last actually drawn labels; invalidated with painted
	guide                            nav.Guidance
	board                            nav.Board
	focus                            nav.Place
	chores, painted, wait, flagDrawn bool
	flagCam                          world.Camera
	flagPoint                        world.Vec
}

const (
	navClose = 1 + iota
	navSwitch
	navPrev
	navNext
	navApply
	navClear
	navLine
	navNear
	navVisit
	navField
	navErrands = 11
	navStroll  = 12
	navCorners = 13
	navFilters = 100
	navPlots   = 200
	navPens    = 300
	navPlaces  = 400
)

func (g *Game) navCancelPointer() {
	g.navView.transplant = nav.Transplant{}
	g.navView.transWait = false
	g.navView.painted = false
	g.navView.flagDrawn = false
	g.pressedButton = 0
}
func (g *Game) navReset()   { g.navView = navView{}; g.pressedButton = 0 }
func (g *Game) navRefresh() { g.navView.guide.Refresh(&g.state, 1.0/60, g.menu != playing) }
func (g *Game) navToggleLine() {
	n := &g.navView.guide
	n.ToggleLine()
	n.Refresh(&g.state, 0, g.menu != playing)
	if n.WalkLine && n.Pin.Place == nav.NoPin {
		g.note(g.tr("Walking line on. Choose a map pin.", "Đã bật đường đi. Hãy ghim một nơi."))
	}
}
func (g *Game) openNavigation(chores bool) {
	v := &g.navView
	if chores && g.state.Area != farm.Farm {
		g.note(g.tr("Return to the farm to visit chores.", "Hãy về nông trại để xem việc đồng áng."))
		return
	}
	v.errand.active = false
	v.chores, v.wait = chores, true
	v.focus = v.guide.Pin.Place
	if v.focus == nav.NoPin {
		v.focus = nav.Field
	}
	survey := nav.Inspect(&g.state)
	v.board.Normalize(&survey)
	g.enter(navPanel)
	g.navCancelPointer()
}
func (g *Game) navFrame() box { w := min(g.w-32, 1000); return box{(g.w - w) / 2, 26, w, 548} }
func (g *Game) navMini(a world.Area) box {
	r := g.navFrame()
	w := (r.w - 68) / 2
	return box{r.x + 24 + int(a)*(w+20), r.y + 116, w, 228}
}
func miniPoint(r box, p world.Vec) world.Vec {
	return world.Vec{X: float64(r.x) + p.X*float64(r.w)/world.WorldW, Y: float64(r.y) + p.Y*float64(r.h)/world.WorldH}
}
func (g *Game) navBox(id int) box {
	r := g.navFrame()
	switch {
	case id == navStroll || id == navCorners:
		if g.navView.chores {
			return box{}
		}
		xx := r.x + r.w - 396
		if id == navCorners {
			xx = r.x + r.w - 208
		}
		return box{xx, r.y + 477, 180, 29}
	case id == navErrands:
		if !g.navView.chores {
			return box{r.x + r.w - 454, r.y + 14, 151, 32}
		}
		return box{}
	case id == navClose:
		return box{r.x + r.w - 108, r.y + 14, 84, 32}
	case id == navSwitch:
		return box{r.x + r.w - 292, r.y + 14, 172, 32}
	case id >= navFilters && id < navFilters+5:
		k := id - navFilters
		w := (r.w - 56) / 5
		return box{r.x + 24 + k*(w+2), r.y + 91, w, 32}
	case id >= navPlots && id < navPlots+36:
		k := id - navPlots
		w := (r.w - 64) / 9
		return box{r.x + 24 + k%9*(w+2), r.y + 141 + (k/9)*41, w, 37}
	case id >= navPens && id < navPens+5:
		k := id - navPens
		return box{r.x + 24, r.y + 137 + k*33, r.w - 48, 30}
	}
	ids := []int{navPrev, navApply, navNext, navClear, navLine}
	if g.navView.chores {
		ids = []int{navNear, navApply, navClear, navVisit, navField}
	}
	for i, k := range ids {
		if k == id {
			w := (r.w - 64) / 5
			return box{r.x + 24 + i*(w+4), r.y + 420, w, 38}
		}
	}
	return box{}
}
func (g *Game) navHit(x, y int) int {
	v := &g.navView
	if !v.painted {
		return 0
	}
	for _, id := range []int{navClose, navSwitch, navErrands, navStroll, navCorners, navPrev, navNext, navApply, navClear, navLine, navNear, navVisit, navField} {
		if g.navBox(id).contains(x, y) {
			return id
		}
	}
	if v.chores {
		survey := nav.Inspect(&g.state)
		for i := 0; i < 5; i++ {
			if g.navBox(navFilters+i).contains(x, y) {
				return navFilters + i
			}
		}
		if v.board.Filter == nav.Pens {
			for i := 0; i < 5; i++ {
				if g.navBox(navPens+i).contains(x, y) {
					return navPens + i
				}
			}
		} else {
			for i, s := range survey.Plots {
				if v.board.Filter.Match(s) && g.navBox(navPlots+i).contains(x, y) {
					return navPlots + i
				}
			}
		}
		return 0
	}
	for p := nav.Field; p <= nav.SouthFlowers; p++ {
		if !g.plazaKnown(p) {
			continue
		}
		if v.labelBoxes[p].contains(x, y) {
			return navPlaces + int(p)
		}
	}
	at := world.Vec{X: float64(x), Y: float64(y)}
	best := 13. * 13
	hit := 0
	for p := nav.Field; p <= nav.SouthFlowers; p++ {
		if !g.plazaKnown(p) {
			continue
		}
		a, q, ok := (nav.Pin{Place: p}).Landmark(&g.state)
		if !ok {
			continue
		}
		d := world.Dist2(miniPoint(g.navMini(a), q), at)
		if d < best {
			hit = navPlaces + int(p)
			best = d
		}
	}
	return hit
}
func (g *Game) navLeave() { g.enter(playing); g.navCancelPointer(); g.requireNeutral = true }
func (g *Game) navAction(id int) {
	v := &g.navView
	s := nav.Inspect(&g.state)
	switch {
	case id == navStroll:
		g.toggleStroll()
	case id == navCorners:
		g.openCorners()
	case id == navErrands:
		g.openErrands()
	case id == navClose || id == navField:
		g.navLeave()
	case id == navSwitch:
		g.openNavigation(!v.chores)
	case id >= navPlaces && id <= navPlaces+int(nav.SouthFlowers):
		p := nav.Place(id - navPlaces)
		if !g.plazaKnown(p) {
			return
		}
		g.plaza.stroll.Cancel(&v.guide)
		v.focus = p
		if v.guide.Pin.Place == p {
			v.guide.SetPin(nav.Pin{})
		} else {
			v.guide.SetPin(nav.Pin{Place: p})
		}
	case id >= navFilters && id < navFilters+5:
		v.board.Filter = nav.Filter(id - navFilters)
		v.board.Normalize(&s)
	case id >= navPlots && id < navPlots+36:
		v.board.Plot = id - navPlots
	case id >= navPens && id < navPens+5:
		v.board.Pen = id - navPens + 1
	case id == navPrev || id == navNext:
		step := 1
		if id == navPrev {
			step = -1
		}
		count := int(nav.SouthFlowers)
		for j := 0; j < count; j++ {
			v.focus = nav.Place(1 + (int(v.focus)-1+count+step)%count)
			if g.plazaKnown(v.focus) {
				break
			}
		}
	case id == navClear:
		if v.chores {
			v.guide.Mark = nav.Marker{}
		} else {
			if g.plaza.stroll.Active(&v.guide) {
				g.plaza.stroll.Cancel(&v.guide)
				v.focus = v.guide.Pin.Place
				if v.focus == nav.NoPin {
					v.focus = nav.Field
				}
			} else {
				v.guide.SetPin(nav.Pin{})
			}
		}
	case id == navApply:
		if v.chores {
			v.guide.ToggleMark(&g.state, v.board)
		} else {
			if g.plazaKnown(v.focus) {
				g.plazaPin(v.focus)
			}
		}
	case id == navLine:
		g.navToggleLine()
	case id == navNear:
		v.board.Nearest(&g.state)
	case id == navVisit:
		if v.guide.ApplyVisit(&g.state, &v.board) {
			g.navLeave()
		} else {
			g.note(g.tr("No reachable chore fits the bag.", "Không có việc nào vừa túi và có thể đến."))
		}
	}
	g.pressedButton = 0
}
func (g *Game) navStep(i input) error {
	v := &g.navView
	if v.wait {
		if !i.confirm && !i.mouseHold && !i.padHeld && !i.ok && !i.click {
			v.wait = false
		}
		return nil
	}
	if v.chores && g.transplantStep(i) {
		return nil
	}
	if v.errand.active {
		return g.errandStep(i)
	}
	if !v.chores && i.townUI.stroll {
		g.toggleStroll()
		return nil
	}
	if !v.chores && i.townUI.corners {
		g.openCorners()
		return nil
	}
	if !v.chores && i.townUI.festival {
		g.openFestival(navPanel)
		return nil
	}
	if !v.chores && i.errand.open {
		g.openErrands()
		return nil
	}
	if i.back || i.pause {
		g.navLeave()
		return nil
	}
	hit := g.navHit(i.mx, i.my)
	if i.click || i.release {
		if g.clickButton(i, hit) {
			g.navAction(hit)
		}
		return nil
	}
	if v.chores && i.openMap || !v.chores && i.openChores {
		g.navAction(navSwitch)
		return nil
	}
	if v.chores {
		switch {
		case i.navVisit:
			g.navAction(navVisit)
		case i.navHome:
			g.navAction(navNear)
		case i.navMarkClear:
			g.navAction(navClear)
		case i.navField:
			g.navAction(navField)
		case i.chCycle:
			s := nav.Inspect(&g.state)
			v.board.Cycle(&s)
			g.pressedButton = 0
		case i.up || i.down || i.bagLeft || i.bagRight:
			s := nav.Inspect(&g.state)
			dx, dy := 0, 0
			if i.up {
				dy = -1
			} else if i.down {
				dy = 1
			} else if i.bagLeft {
				dx = -1
			} else {
				dx = 1
			}
			v.board.Move(&s, dx, dy)
			g.pressedButton = 0
		case i.ok:
			g.navAction(navApply)
		}
	} else {
		switch {
		case i.openMap:
			g.navLeave()
		case i.navLine:
			g.navAction(navLine)
		case i.navMarkClear:
			g.navAction(navClear)
		case i.navField:
			g.navAction(navSwitch)
		case i.up || i.bagLeft:
			g.navAction(navPrev)
		case i.down || i.bagRight || i.chCycle:
			g.navAction(navNext)
		case i.ok:
			g.navAction(navApply)
		}
	}
	return nil
}
func (g *Game) navButton(s *ebiten.Image, id int, txt string, active bool) {
	b := g.navBox(id)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	c := mint
	if active {
		c = maize
	}
	fill(s, x, y, w, h, c)
	border(s, x, y, w, h, 2, deep)
	if active {
		fill(s, x+3, y+3, 3, h-6, ink)
	}
	g.fitLabel(s, x+9, y+(h-18)/2, w-16, txt, 14, ink)
}
func (g *Game) navFilter(f nav.Filter) string {
	names := [...][2]string{{"All", "Tất cả"}, {"Ripe", "Chín"}, {"Growing", "Đang lớn"}, {"Bag full", "Đầy túi"}, {"Pens", "Chuồng"}}
	return g.tr(names[f][0], names[f][1])
}
func (g *Game) navPen(b int) string {
	p := [...][2]string{{"", ""}, {"Chicken", "Gà"}, {"Duck", "Vịt"}, {"Cow", "Bò"}, {"Sheep", "Cừu"}, {"Bee", "Ong"}}
	return g.tr(p[b][0], p[b][1])
}
func (g *Game) navStatus(st nav.Status) string {
	p := [...][2]string{{"locked", "chưa mở"}, {"empty", "đất trống"}, {"growing", "đang lớn"}, {"ripe", "chín"}, {"bag full", "túi đầy"}}
	return g.tr(p[st][0], p[st][1])
}
func (g *Game) navDraw(s *ebiten.Image) {
	if g.navView.errand.active {
		g.errandDraw(s)
		return
	}
	v := &g.navView
	r := g.navFrame()
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{31, 40, 34, 205})
	fill(s, x, y, w, float64(r.h), cream)
	border(s, x, y, w, float64(r.h), 3, deep)
	title := g.tr("Field atlas", "Bản đồ đồng quê")
	sub := g.tr("Choose a destination. The route never moves your farmer.", "Chọn nơi đến. Đường chỉ dẫn không tự di chuyển nhân vật.")
	if v.chores {
		title = g.tr("Farm chores", "Việc đồng áng")
		sub = g.tr("Inspect and mark a job. Harvest or collect only when you reach it.", "Xem và đánh dấu việc. Hãy đến đúng chỗ rồi tự thu hoạch.")
	}
	g.label(s, x+22, y+15, title, 26, deep)
	g.fitLabel(s, x+24, y+60, w-50, sub, 16, ink)
	label := g.tr("Farm chores", "Việc đồng áng")
	if v.chores {
		label = g.tr("Field atlas", "Bản đồ")
	}
	if !v.chores {
		title := g.tr("T: town errands", "T: lộ trình đi chợ")
		if g.activePad {
			title = g.tr("LT: town errands", "LT: lộ trình đi chợ")
		}
		if next := v.errand.plan.Next(); next.Valid() {
			title = g.tr("Next: ", "Kế: ") + g.ePlace(next)
		}
		g.navButton(s, navErrands, title, false)
	}
	g.navButton(s, navSwitch, label, false)
	g.navButton(s, navClose, g.tr("Close", "Đóng"), false)
	if v.chores {
		g.drawNavChores(s)
		g.drawTransplant(s)
	} else {
		g.drawNavMap(s)
	}
	v.painted = true
}
func (g *Game) drawNavMap(s *ebiten.Image) {
	g.navView.labelBoxes = [nav.SouthFlowers + 1]box{}
	v := &g.navView
	r := g.navFrame()
	x, y := float64(r.x), float64(r.y)
	for _, a := range []world.Area{world.Farm, world.Town} {
		b := g.navMini(a)
		left, top, bw, bh := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		name := g.tr("FARM", "NÔNG TRẠI")
		c := grass
		if a == world.Town {
			name = g.tr("SHOP TOWN", "PHỐ CHỢ")
			c = track
		}
		g.label(s, left, top-23, name, 14, deep)
		fill(s, left, top, bw, bh, c)
		border(s, left, top, bw, bh, 2, line)
		atlasTerrain(s, b, a)
		g.atlasLabels(s, b, a)
		for p := nav.Field; p <= nav.SouthFlowers; p++ {
			if !g.plazaKnown(p) {
				continue
			}
			area, q, ok := (nav.Pin{Place: p}).Landmark(&g.state)
			if !ok || area != a {
				continue
			}
			q = miniPoint(b, q)
			if a == world.Town && v.errand.plan.Next().Place() == p {
				border(s, q.X-11, q.Y-11, 22, 22, 1, deep)
				fill(s, q.X-11, q.Y-11, 6, 3, water)
			}
			if v.focus == p {
				border(s, q.X-8, q.Y-8, 16, 16, 2, white)
			}
			dot(s, q.X, q.Y, 5, dark)
			if v.guide.Pin.Place == p {
				dot(s, q.X, q.Y, 3, maize)
			}
		}
		if a == world.Farm {
			if point, ok := v.guide.Mark.Point(&g.state); ok {
				q := miniPoint(b, point)
				stroke(s, q.X+3, q.Y-3, q.X+11, q.Y-11, 2, dark)
				navDiamond(s, q.X+11, q.Y-11, 4, white)
			}
		}
		if int(a) == g.state.Area {
			q := miniPoint(b, g.state.Player)
			fill(s, q.X-3, q.Y-3, 7, 7, white)
			border(s, q.X-3, q.Y-3, 7, 7, 1, deep)
		}
	}
	g.fitLabel(s, x+24, y+361, float64(r.w)-48, fmt.Sprintf("%s: %s    |    %s: %s", g.tr("Selected", "Đã chọn"), v.focus.Label(g.vi), g.tr("Pin", "Ghim"), v.guide.Pin.Place.Label(g.vi)), 18, deep)
	g.fitLabel(s, x+24, y+390, float64(r.w)-48, g.tr("White square: you    Diamond flag: chore    Gold dot: pin", "Ô vuông trắng: bạn    Cờ hình thoi: việc    Chấm vàng: ghim"), 13, deep)
	lineLabel := g.tr("Line: off", "Đường: tắt")
	if v.guide.WalkLine {
		lineLabel = g.tr("Line: on", "Đường: bật")
	}
	g.navButton(s, navPrev, "<", false)
	g.navButton(s, navNext, ">", false)
	g.navButton(s, navApply, g.tr("Pin selection", "Ghim nơi chọn"), false)
	g.navButton(s, navClear, g.tr("Clear pin", "Bỏ ghim"), false)
	g.navButton(s, navLine, lineLabel, v.guide.WalkLine)
	footer := g.tr("Arrows: select    Enter: pin    N: walking line    Esc: close", "Mũi tên: chọn    Enter: ghim    N: đường đi    Esc: đóng")
	if g.activePad {
		footer = g.tr("D-pad: select   A: pin   LB+X: line   RT: chores   B: close", "D-pad: chọn   A: ghim   LB+X: đường   RT: xem việc   B: đóng")
	}
	g.fitLabel(s, x+24, y+517, float64(r.w)-48, footer, 14, deep)
	g.navButton(s, navStroll, g.plazaStrollLabel(), g.plaza.stroll.Active(&v.guide))
	cornerLabel := g.tr("D: Town corners", "D: Góc phố")
	if g.activePad {
		cornerLabel = g.tr("RT+L3: Corners", "RT+L3: Góc phố")
	}
	g.navButton(s, navCorners, fmt.Sprintf("%s %d/2", cornerLabel, g.plaza.corners.Count()), false)
	fairHint := g.tr("U: festival board", "U: bảng lễ hội")
	if g.activePad {
		fairHint = g.tr("LB+RB: festival board", "LB+RB: bảng lễ hội")
	}
	g.fitLabel(s, x+24, y+482, 200, fairHint, 14, deep)
}
func (g *Game) drawNavChores(s *ebiten.Image) {
	v := &g.navView
	r := g.navFrame()
	x, y := float64(r.x), float64(r.y)
	report := nav.Inspect(&g.state)
	for f := nav.All; f <= nav.Pens; f++ {
		g.navButton(s, navFilters+int(f), g.navFilter(f), v.board.Filter == f)
	}
	detail := g.tr("No matching plot.", "Không có ô phù hợp.")
	if v.board.Filter == nav.Pens {
		for b := 1; b <= farm.Bee; b++ {
			st := report.Pens[b]
			tx := fmt.Sprintf("%s    %s: %d    %s: %d", g.navPen(b), g.tr("Ready", "Sẵn sàng"), st.Ready, g.tr("Fits bag", "Vừa túi"), st.Collectible)
			if b > g.state.Level+1 {
				tx = g.navPen(b) + "    /    " + g.navStatus(nav.Locked)
			}
			g.navButton(s, navPens+b-1, tx, v.board.Pen == b)
		}
		detail = fmt.Sprintf("%s: %d    %s: %d", g.tr("Ready products", "Sản phẩm sẵn"), report.AnimalReady, g.tr("Fit together", "Vừa túi cùng lúc"), report.AnimalCollectible)
	} else {
		signs := [...]string{"-", "·", "~", "+", "!"}
		for i, st := range report.Plots {
			if !v.board.Filter.Match(st) {
				continue
			}
			g.navButton(s, navPlots+i, fmt.Sprintf("%02d  %s", i+1, signs[st]), v.board.Plot == i)
		}
		if i := v.board.Plot; i >= 0 {
			detail = fmt.Sprintf("%s %02d   |   %s", g.tr("Plot", "Ô đất"), i+1, g.navStatus(report.Plots[i]))
			if crop := g.state.Plots[i].Crop; crop > 0 {
				detail += "   |   " + g.item(farm.Rule(crop).Produce)
			}
		}
	}
	g.fitLabel(s, x+24, y+320, float64(r.w)-48, detail, 18, deep)
	mark := g.tr("No temporary mark", "Chưa có dấu tạm")
	m := v.guide.Mark
	if _, ok := m.Point(&g.state); ok {
		if m.Target.Kind == "plot" {
			mark = fmt.Sprintf("%s %02d", g.tr("Temporary mark: plot", "Dấu tạm: ô"), m.Target.Index+1)
		} else {
			mark = g.tr("Temporary mark: ", "Dấu tạm: ") + g.navPen(m.Target.Index)
		}
	}
	g.fitLabel(s, x+24, y+359, float64(r.w)-48, mark+"    |    "+g.tr("Map pin: ", "Ghim bản đồ: ")+v.guide.Pin.Place.Label(g.vi), 16, ink)
	g.navButton(s, navNear, g.tr("Nearest", "Gần nhất"), false)
	g.navButton(s, navApply, g.tr("Toggle mark", "Đặt / bỏ dấu"), false)
	g.navButton(s, navClear, g.tr("Clear mark", "Xóa dấu"), false)
	g.navButton(s, navVisit, g.tr("Visit ready job", "Đến việc sẵn"), false)
	g.navButton(s, navField, g.tr("Return to field", "Về ruộng"), false)
	footer := g.tr("Tab: filter   Arrows: choose   Enter: mark   Shift+Home: visit", "Tab: lọc   Mũi tên: chọn   Enter: đánh dấu   Shift+Home: đến việc")
	if g.activePad {
		footer = g.tr("RB: filter   D-pad: choose   A: mark   LB+Y: visit", "RB: lọc   D-pad: chọn   A: đánh dấu   LB+Y: đến việc")
	}
	g.fitLabel(s, x+24, y+483, float64(r.w)-48, footer, 14, deep)
	if g.ttl > 0 {
		g.fitLabel(s, x+24, y+510, float64(r.w)-48, g.notice, 13, ink)
	}
}
func navDiamond(s *ebiten.Image, x, y, r float64, c rgb) {
	for _, p := range [...][4]float64{{x, y - r, x + r, y}, {x + r, y, x, y + r}, {x, y + r, x - r, y}, {x - r, y, x, y - r}} {
		stroke(s, p[0], p[1], p[2], p[3], 2, c)
	}
}
func (g *Game) navWorldDraw(s *ebiten.Image) {
	v := &g.navView
	v.flagDrawn = false
	if g.menu != playing || g.camera.Zoom <= 0 {
		return
	}
	n := &v.guide
	// Draw only verified links from the current position to an actual waypoint.
	if n.WalkLine && n.Path.Found {
		from := g.state.Player
		for i, to := range n.Path.Points {
			if i == 0 && !nav.Clear(world.Area(g.state.Area), from, to) {
				break
			}
			a, b := g.camera.Screen(from), g.camera.Screen(to)
			stroke(s, a.X, a.Y, b.X, b.Y, 4, deep)
			stroke(s, a.X, a.Y, b.X, b.Y, 2, maize)
			from = to
		}
	}
	if point, place, ok := n.Pin.Target(&g.state); ok {
		p := g.camera.Screen(point)
		navDiamond(s, p.X, p.Y, 9, deep)
		navDiamond(s, p.X, p.Y, 6, maize)
		msg := g.tr("Pin: ", "Ghim: ") + place.Label(g.vi)
		if n.WalkLine {
			sec, at, planned := n.Path.Estimate(world.Area(g.state.Area), g.state.Player)
			switch {
			case !planned:
				msg += g.tr("  ·  no route", "  ·  chưa có đường")
			case at:
				msg += g.tr("  ·  here", "  ·  đã đến")
			default:
				msg += fmt.Sprintf("  ·  ~%ds", sec)
			}
		}
		g.fitLabel(s, 18, 67, 225, msg, 14, deep)
	}
	point, ok := n.Mark.Point(&g.state)
	if !ok {
		return
	}
	v.flagCam, v.flagPoint, v.flagDrawn = g.camera, point, true
	a := g.camera.Screen(point.Add(world.Vec{Y: -18}))
	b := g.camera.Screen(point.Add(world.Vec{X: 24, Y: -39}))
	r := 12 * g.camera.Zoom
	stroke(s, a.X, a.Y, b.X, b.Y, 4, deep)
	navFilledDiamond(s, b.X, b.Y, r, deep)
	navFilledDiamond(s, b.X, b.Y, max(2., r-2), white)
	if b.X-r < 0 || b.X+r > float64(g.w) || b.Y-r < 60 || b.Y+r > float64(g.h-110) {
		d := point.Sub(g.state.Player)
		dist := math.Hypot(d.X, d.Y)
		if dist >= 1 {
			d = d.Scale(1 / dist)
			x, y := 26., float64(g.h-137)
			fill(s, 12, y-14, 170, 30, deep)
			stroke(s, x-d.X*6, y-d.Y*6, x+d.X*7, y+d.Y*7, 2, white)
			dot(s, x+d.X*7, y+d.Y*7, 3, maize)
			g.fitLabel(s, 43, y-9, 132, g.tr("Temporary mark", "Dấu việc đồng áng"), 13, white)
		}
	}
}
func (g *Game) navWorldHit(mx, my int) bool {
	v := &g.navView
	if !v.flagDrawn || g.menu != playing {
		return false
	}
	point, ok := v.guide.Mark.Point(&g.state)
	return ok && point == v.flagPoint && nav.FlagHit(point, v.flagCam.World(world.Vec{X: float64(mx), Y: float64(my)}))
}

// Geometry-only fixtures for local executable QA. Never read/write a profile.
func (g *Game) navSmoke(scene string) bool {
	if g.setupErrandsSmoke(scene) {
		return true
	}
	switch scene {
	case "map", "chores", "choreflag", "walk-route":
	default:
		return false
	}
	g.navReset()
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.state.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .48}
	g.state.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	n := &g.navView.guide
	n.SetPin(nav.Pin{Place: nav.Seeds})
	n.ToggleLine()
	g.navView.board = nav.Board{Filter: nav.All, Plot: 1}
	n.ToggleMark(&g.state, g.navView.board)
	switch scene {
	case "map", "chores":
		g.openNavigation(scene == "chores")
		g.navView.wait = false
	case "choreflag":
		g.state.Player = g.state.PlotPos(0).Add(world.Vec{Y: 100})
	case "walk-route":
		g.state.Area = farm.Town
		g.state.Player = world.FountainPos.Add(world.Vec{Y: 115})
	}
	n.Refresh(&g.state, 0, false)
	return true
}
