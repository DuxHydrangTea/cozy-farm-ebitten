package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/plaza"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type plazaPage uint8

const (
	fairPage plazaPage = iota
	cornersPage
	benchPage
)

type plazaView struct {
	page          plazaPage
	back          panel
	wait, painted bool
	focus         plaza.Corner
	corners       plaza.Corners
	stroll        plaza.Stroll
	visit         plaza.Visit
	benchWait     plaza.Wait
}

const (
	plClose = 610 + iota
	plPin
	plCalendar
	plNook
	plFlowers
	plRest
)

func (g *Game) plazaCancelPointer() { g.plaza.painted = false; g.pressedButton = 0 }
func (g *Game) plazaReset()         { g.plaza = plazaView{}; g.pressedButton = 0 }
func (g *Game) plazaEnter(page plazaPage, back panel) {
	v := &g.plaza
	v.page, v.back, v.wait = page, back, true
	g.enter(plazaPanel)
	g.plazaCancelPointer()
}
func (g *Game) openFestival(back panel) { g.plazaEnter(fairPage, back); g.plaza.visit.Pump(&g.state) }
func (g *Game) openCorners() {
	g.plazaEnter(cornersPage, navPanel)
	v := &g.plaza
	v.focus = plaza.Nook
	if g.navView.guide.Pin.Place == nav.SouthFlowers || !v.corners[plaza.Nook] && v.corners[plaza.Flowers] {
		v.focus = plaza.Flowers
	}
}
func (g *Game) plazaClose() {
	back := g.plaza.back
	g.enter(back)
	if back == playing {
		g.requireNeutral = true
	} else if back == navPanel {
		g.navView.wait = true
	}
	g.plazaCancelPointer()
}
func (g *Game) plazaPin(place nav.Place) {
	g.plaza.stroll.Cancel(&g.navView.guide)
	g.navView.guide.SetPin(nav.Pin{Place: place})
	g.navView.focus = place
}
func (g *Game) plazaWorldTick(old world.Vec, oldArea int) {
	live := g.menu == playing
	c, found := g.plaza.corners.Arrive(&g.state, old, oldArea, live)
	if found {
		g.note(g.tr("Discovered: ", "Đã tìm thấy: ") + c.Info().Place.Label(g.vi))
	}
	if g.plaza.stroll.Tick(&g.state, &g.navView.guide, live) {
		g.note(g.tr("Town stroll complete: all three places visited.", "Đã đi hết ba điểm ở thị trấn."))
	}
}
func (g *Game) plazaInteract(i input) bool {
	if g.state.Area != farm.Town || g.menu != playing || (!i.interact && !i.click) {
		return false
	}
	if i.interact && i.click {
		return g.nearTarget().Kind == "festival" || plaza.CanOpenBench(&g.state)
	}
	if i.interact {
		if i.townUI.padChord {
			return false
		}
		switch g.nearTarget().Kind {
		case "festival":
			g.openFestival(playing)
			return true
		case "none":
			if plaza.CanOpenBench(&g.state) {
				g.plazaEnter(benchPage, playing)
				g.plaza.benchWait = plaza.BenchWait(&g.state)
				return true
			}
		}
		return false
	}
	if i.my < 74 || i.my >= g.h-114 || g.camera.Zoom <= 0 {
		return false
	}
	p := g.camera.World(world.Vec{X: float64(i.mx), Y: float64(i.my)})
	if t, reach := g.townPointer(p); t.Kind != "none" {
		if t.Kind == "festival" && reach {
			g.openFestival(playing)
			return true
		}
		return false
	}
	b := plaza.Bench
	if plaza.CanOpenBench(&g.state) && p.X >= b.X-34 && p.X <= b.X+34 && p.Y >= b.Y-43 && p.Y <= b.Y+4 {
		g.plazaEnter(benchPage, playing)
		g.plaza.benchWait = plaza.BenchWait(&g.state)
		return true
	}
	return false
}
func (g *Game) plazaFrame() box {
	if g.plaza.page == benchPage {
		return box{(g.w - 560) / 2, 180, 560, 240}
	}
	return g.navFrame()
}
func (g *Game) plazaBox(id int) box {
	r := g.plazaFrame()
	switch id {
	case plClose:
		return box{r.x + r.w - 105, r.y + 16, 80, 33}
	case plPin:
		return box{r.x + r.w - 229, r.y + 453, 200, 34}
	case plCalendar:
		return box{r.x + 26, r.y + 453, 159, 34}
	case plNook, plFlowers:
		return box{r.x + r.w - 170, r.y + 172 + (id-plNook)*112, 136, 35}
	case plRest:
		return box{r.x + r.w - 231, r.y + 166, 194, 37}
	}
	return box{}
}
func (g *Game) plazaHit(i input) int {
	if !g.plaza.painted {
		return 0
	}
	if g.plazaBox(plClose).contains(i.mx, i.my) {
		return plClose
	}
	for _, id := range []int{plPin, plCalendar, plNook, plFlowers, plRest} {
		switch g.plaza.page {
		case fairPage:
			if id != plPin && id != plCalendar {
				continue
			}
		case cornersPage:
			if id != plNook && id != plFlowers {
				continue
			}
			if !g.plaza.corners.CanPin(plaza.Corner(id - plNook)) {
				continue
			}
		case benchPage:
			if id != plRest || g.plaza.benchWait.Seconds <= 0 {
				continue
			}
		}
		if g.plazaBox(id).contains(i.mx, i.my) {
			return id
		}
	}
	return 0
}
func (g *Game) plazaAction(id int) {
	v := &g.plaza
	switch id {
	case plClose:
		g.plazaClose()
	case plPin:
		g.plazaPin(nav.Plaza)
	case plNook, plFlowers:
		k := plaza.Corner(id - plNook)
		if v.corners.CanPin(k) {
			g.plazaPin(k.Info().Place)
			g.plazaClose()
		}
	case plCalendar:
		g.planMode(planCalendar)
		g.planning.origin, g.planning.chestDirect = plazaPanel, false
		g.enter(planning)
		g.plazaCancelPointer()
	case plRest:
		shown := v.benchWait
		if plaza.Rest(&g.state, shown) {
			g.plazaClose()
			if shown.Opens {
				g.note(g.tr("The fair has opened in the plaza.", "Hội đã mở ở quảng trường."))
			} else {
				g.note(g.tr("You took a short break on the bench.", "Bạn đã nghỉ một lát ở ghế."))
			}
		}
	}
	g.pressedButton = 0
}
func (g *Game) plazaStep(i input) error {
	v := &g.plaza
	if v.wait {
		if !i.confirm && !i.mouseHold && !i.padHeld && !i.ok && !i.click && !i.interact {
			v.wait = false
		}
		return nil
	}
	if i.back || i.pause || v.page == fairPage && i.townUI.festival || v.page == cornersPage && i.townUI.corners || v.page == benchPage && !plaza.CanOpenBench(&g.state) {
		g.plazaClose()
		return nil
	}
	if v.page == fairPage {
		defer v.visit.Pump(&g.state)
	}
	if i.click || i.release {
		if i.ok {
			g.pressedButton = 0
			return nil
		}
		hit := g.plazaHit(i)
		if g.clickButton(i, hit) {
			g.plazaAction(hit)
		}
		return nil
	}
	switch v.page {
	case fairPage:
		if i.townUI.calendar {
			g.plazaAction(plCalendar)
		} else if i.ok && !i.townUI.padChord {
			g.plazaAction(plPin)
		}
	case cornersPage:
		if i.up || i.down || i.chCycle {
			v.focus = 1 - v.focus
			g.pressedButton = 0
		} else if i.ok && !i.townUI.padChord {
			g.plazaAction(plNook + int(v.focus))
		}
	case benchPage:
		if i.ok && !i.townUI.padChord && g.pressedButton == 0 {
			g.plazaAction(plRest)
		}
	}
	return nil
}
func (g *Game) plazaSmoke(scene string) bool {
	switch scene {
	case "festival", "festival-plaza", "festival-bench", "town-corners":
	default:
		return false
	}
	g.plazaReset()
	g.state.Day = 7
	g.state.Clock = 116
	g.state.Inv[farm.Berry] = 5
	g.state.Plots[0] = farm.Plot{Crop: farm.CropBerry, Growth: .45}
	switch scene {
	case "festival":
		g.openFestival(playing)
		g.plaza.visit.Pump(&g.state)
	case "festival-plaza":
		g.state.Area = farm.Town
		g.state.Clock = 242
		g.state.Player = world.FestivalPos.Add(world.Vec{X: 24, Y: 22})
	case "festival-bench":
		g.state.Area = farm.Town
		g.state.Player = plaza.Bench
		g.plazaEnter(benchPage, playing)
		g.plaza.benchWait = plaza.BenchWait(&g.state)
	case "town-corners":
		g.plaza.corners[plaza.Nook] = true
		g.openCorners()
	}
	g.plaza.wait = false
	return true
}
func (g *Game) plazaActionHint() string {
	if g.state.Area != farm.Town {
		return ""
	}
	key := "E"
	if g.activePad {
		key = "A"
	}
	if plaza.CanOpenBench(&g.state) {
		return key + g.tr("   Rest on the bench", "   Nghỉ ở ghế")
	}
	if g.nearTarget().Kind == "festival" {
		return key + g.tr("   Read the festival board", "   Đọc bảng lễ hội")
	}
	return ""
}
func (g *Game) plazaStrollLabel() string {
	s := g.plaza.stroll
	if !s.Active(&g.navView.guide) {
		if g.activePad {
			return g.tr("R3: Town stroll", "R3: Dạo phố")
		}
		return g.tr("G: Town stroll", "G: Dạo phố")
	}
	_, p, _ := g.navView.guide.Pin.Target(&g.state)
	return fmt.Sprintf("%s %d/3 · %s", g.tr("Stroll", "Dạo phố"), s.Stop, p.Label(g.vi))
}
func (g *Game) plazaBtn(s *ebiten.Image, id int, text string, on bool) {
	b := g.plazaBox(id)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	color := mint
	if on {
		color = maize
	}
	fill(s, x, y, w, h, color)
	border(s, x, y, w, h, 2, deep)
	g.fitLabel(s, x+9, y+(h-17)/2, w-18, text, 14, deep)
}

func (g *Game) plazaKnown(p nav.Place) bool {
	switch p {
	case nav.FountainNook:
		return g.plaza.corners.CanPin(plaza.Nook)
	case nav.SouthFlowers:
		return g.plaza.corners.CanPin(plaza.Flowers)
	}
	return true
}
func (g *Game) toggleStroll() {
	if !g.plaza.stroll.Active(&g.navView.guide) && g.favor.ref.Set {
		if g.navView.guide.Pin.Exact.Kind == "favor" {
			g.navView.guide.SetPin(nav.Pin{})
		}
		g.favor.ref.Set = false
	}
	g.plaza.stroll.Toggle(&g.navView.guide)
	if g.navView.guide.Pin.Place > nav.NoPin {
		g.navView.focus = g.navView.guide.Pin.Place
	}
	g.pressedButton = 0
}
