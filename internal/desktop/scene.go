package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/penart"
	"cozyfarm.local/golang/internal/structureart"
	"cozyfarm.local/golang/internal/townart"
	"cozyfarm.local/golang/internal/treeart"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"image/color"
	"math"
)

type rgb color.RGBA

func (c rgb) RGBA() (r, g, b, a uint32) { return color.RGBA(c).RGBA() }

var (
	deep      = rgb{43, 58, 46, 255}
	ink       = rgb{59, 47, 42, 255}
	cream     = rgb{244, 235, 211, 255}
	white     = rgb{255, 250, 230, 255}
	gold      = rgb{232, 163, 61, 255}
	maize     = rgb{249, 204, 92, 255}
	clay      = rgb{196, 87, 75, 255}
	leaf      = rgb{123, 160, 91, 255}
	grass     = rgb{159, 180, 111, 255}
	track     = rgb{205, 173, 123, 255}
	trackDark = rgb{177, 146, 100, 255}
	wood      = rgb{126, 91, 64, 255}
	water     = rgb{94, 153, 156, 255}
	moss      = rgb{108, 142, 93, 255}
	mint      = rgb{189, 210, 159, 255}
	line      = rgb{85, 104, 77, 255}
	dark      = rgb{33, 53, 45, 255}
)

func fill(s *ebiten.Image, x, y, w, h float64, c rgb) {
	if w > 0 && h > 0 {
		vector.FillRect(s, float32(x), float32(y), float32(w), float32(h), c, false)
	}
}
func border(s *ebiten.Image, x, y, w, h, t float64, c rgb) {
	fill(s, x, y, w, t, c)
	fill(s, x, y+h-t, w, t, c)
	fill(s, x, y, t, h, c)
	fill(s, x+w-t, y, t, h, c)
}
func dot(s *ebiten.Image, x, y, r float64, c rgb) {
	vector.FillCircle(s, float32(x), float32(y), float32(r), c, false)
}
func stroke(s *ebiten.Image, x, y, X, Y, w float64, c rgb) {
	vector.StrokeLine(s, float32(x), float32(y), float32(X), float32(Y), float32(w), c, false)
}
func (g *Game) label(s *ebiten.Image, x, y float64, str string, size float64, c rgb) {
	o := &text.DrawOptions{}
	o.GeoM.Translate(math.Round(x), math.Round(y))
	o.ColorScale.ScaleWithColor(c)
	text.Draw(s, str, g.labelFace(size), o)
}
func (g *Game) measure(str string, size float64) float64 {
	if g.riverMetrics != nil {
		return g.riverMetrics.width(g.font, str, size)
	}
	w, _ := text.Measure(str, &text.GoTextFace{Source: g.font, Size: size}, 0)
	return w
}
func (g *Game) center(s *ebiten.Image, x, y float64, str string, size float64, c rgb) {
	g.label(s, x-g.measure(str, size)/2, y, str, size, c)
}
func (g *Game) fitLabel(s *ebiten.Image, x, y, width float64, str string, size float64, c rgb) {
	if w := g.measure(str, size); w > width && w > 0 {
		size = size * width / w
	}
	g.label(s, x, y, str, size, c)
}
func groundNoise(i int) int {
	v := uint32(i + 193)
	v ^= v >> 16
	v *= 0x45d9f3b
	v ^= v >> 16
	return int(v & 65535)
}
func path(s *ebiten.Image, x, y, w, h float64) {
	fill(s, x, y, w, h, trackDark)
	fill(s, x+2, y+2, w-4, h-4, track)
	for i := 0; i < int(w*h/480); i++ {
		a, b := groundNoise(i+int(x*5)), groundNoise(i*9+int(y))
		fill(s, x+float64(a%max(1, int(w-6)))+2, y+float64(b%max(1, int(h-4)))+2, float64(1+a%3), 1, trackDark)
	}
}
func cottage(s *ebiten.Image, x, y float64, roof rgb, small bool) {
	w, h := 80., 54.
	if small {
		w, h = 56, 34
	}
	fill(s, x-w/2-3, y-8, w+7, 8, moss)
	fill(s, x-w/2, y-h-9, w, h, wood)
	fill(s, x-w/2+3, y-h-7, w-6, h-3, rgb{218, 177, 120, 255})
	for n := 0; n < 4; n++ {
		fill(s, x-w/2+3, y-h+float64(n)*9, w-6, 1, trackDark)
	}
	fill(s, x+16, y-h-36, 9, 19, wood)
	fill(s, x+14, y-h-37, 13, 4, ink)
	for i := 0; i < 16; i++ {
		edge := float64(i) * 1.7
		fill(s, x-w/2+edge-5, y-h-10-float64(i)*1.5, w+10-edge*2, 2, roof)
	}
	fill(s, x-w/2-4, y-h-10, w+8, 4, ink)
	for _, a := range []float64{-w * .31, w * .31} {
		fill(s, x+a-6, y-h+7, 12, 13, wood)
		fill(s, x+a-5, y-h+8, 10, 11, water)
		fill(s, x+a, y-h+8, 1, 11, cream)
		fill(s, x+a-5, y-h+13, 10, 1, cream)
		fill(s, x+a-7, y-h+20, 14, 2, clay)
	}
	fill(s, x-7, y-29, 14, 20, wood)
	fill(s, x-5, y-27, 10, 17, deep)
	fill(s, x+2, y-18, 2, 2, gold)
	fill(s, x-11, y-9, 22, 4, trackDark)
	fill(s, x-13, y-5, 26, 3, track)
}
func tree(s *ebiten.Image, x, y float64, n int) {
	fill(s, x-3, y-15, 6, 16, wood)
	dot(s, x-9, y-23, 12, deep)
	dot(s, x+7, y-24, 14, moss)
	dot(s, x, y-33, 15, leaf)
	dot(s, x-5, y-37, 7, mint)
	if n%3 == 0 {
		dot(s, x+6, y-28, 2, clay)
		dot(s, x-10, y-24, 2, clay)
	}
}
func (g *Game) sign(s *ebiten.Image, x, y float64, title string) {
	size := 9.
	w := math.Ceil(g.measure(title, size)) + 10
	fill(s, x-2, y, 4, 9, wood)
	fill(s, x-w/2, y-12, w, 14, wood)
	fill(s, x-w/2+1, y-11, w-2, 12, cream)
	g.center(s, x, y-11, title, size, deep)
}
func (g *Game) backdrop(area int) *ebiten.Image {
	s := ebiten.NewImage(world.WorldW, world.WorldH)
	s.Fill(grass)
	// Optional art is read only from the chosen local install and never embedded.
	grassReady := !g.highContrast && g.terrain != nil && g.terrain.Grass(s, farm.Season(g.state.Day), s.Bounds())
	if grassReady {
		g.terrainRoles.Grass++
		g.landscape.MeadowStamps = g.meadow.Draw(s, area, farm.Season(g.state.Day), s.Bounds(), g.highContrast)
	} else {
		for i := 0; i < 2450; i++ {
			a, b := groundNoise(i*2), groundNoise(i*2+1)
			x, y := float64(a%world.WorldW), float64(b%world.WorldH)
			fill(s, x, y, 2, 2, leaf)
			if i%4 == 0 {
				fill(s, x+3, y-2, 1, 4, leaf)
			}
			if i%15 == 0 {
				dot(s, x, y-3, 1.5, cream)
				fill(s, x+2, y-2, 1, 2, maize)
			}
		}
	}
	// Cloud shadows cross grass, never roofs, stalls, roads or characters.
	if g.ground != nil {
		g.ground.Deallocate()
	}
	g.ground = s
	s = ebiten.NewImage(world.WorldW, world.WorldH)
	nativeRoad := g.m11Roads(s, area)
	for _, t := range treeart.Perimeter(area == farm.Town) {
		if !g.countWorld(worldTree, g.treeImages.Draw(s, t, farm.Season(g.state.Day), g.highContrast)) {
			tree(s, t.X, t.Y+14*t.Scale, t.Sample)
		}
	}
	if area == 0 {
		if !nativeRoad {
			for _, a := range [][4]float64{{127, 363, 1380, 53}, {211, 296, 78, 107}, {1359, 378, 106, 231}, {267, 394, 52, 420}, {289, 744, 1090, 59}, {930, 409, 48, 346}, {1369, 478, 139, 65}} {
				g.terrainPath(s, a[0], a[1], a[2], a[3])
			}
			for k := 1; k <= 4; k++ {
				p := world.PenPos(k)
				g.terrainPath(s, p.X-16, p.Y+28, 32, 202)
			}
		}
		if g.highContrast || !grassReady || !g.fieldArt.DrawFallow(s) {
			undisturbedField(s, g.highContrast)
		}
		for r := world.FieldNorth; r <= world.FieldSouth; r++ {
			for c := world.FieldWest; c <= world.FieldEast; c++ {
				if !world.RailCell(c, r) {
					continue
				}
				x, y := float64(c*16+8), float64(r*16+8)
				mask := world.RailMask(c, r)
				if !g.highContrast && g.terrain != nil && g.terrain.Fence(s, c*16, r*16, mask) {
					g.terrainRoles.Fences++
					continue
				}
				if mask&1 != 0 {
					fill(s, x-1, y-9, 3, 9, wood)
				}
				if mask&2 != 0 {
					fill(s, x, y-1, 8, 3, wood)
				}
				if mask&4 != 0 {
					fill(s, x-1, y, 3, 8, wood)
				}
				if mask&8 != 0 {
					fill(s, x-8, y-1, 8, 3, wood)
				}
				fill(s, x-2, y-4, 4, 9, wood)
				fill(s, x-2, y-4, 4, 2, gold)
			}
		}
		for k := 1; k <= 4; k++ {
			p := world.PenPos(k)
			x, y := p.X, p.Y
			paintedYard := penart.EnclosureOverGrass(s, k, x, y, g.state.Level >= k-1, g.highContrast, grassReady)
			if paintedYard && grassReady {
				g.landscape.TexturedPens++
			}
			if !paintedYard {
				fill(s, x-80, y-25, 160, 99, rgb{169, 178, 112, 255})
				for n := 0; n < 2; n++ {
					h := y + 65 + float64(n)*7
					fill(s, x-80, h, 49, 3, wood)
					fill(s, x+31, h, 49, 3, wood)
				}
				for j := -80; j <= 80; j += 16 {
					if j > -30 && j < 30 {
						continue
					}
					fill(s, x+float64(j), y+61, 4, 18, wood)
				}
			}
			if k == 2 {
				g.pens.DrawDeck(s, x, y, 1, g.highContrast)
				if !g.pens.HasWater(g.highContrast) {
					for l := 0; l < 5; l++ {
						yy := y - 19 + float64(l)*8
						edge := float64(abs(l-2)) * 4
						fill(s, x-52+edge, yy, 104-2*edge, 9, water)
					}
					fill(s, x-26, y-4, 18, 1, mint)
					fill(s, x+10, y+9, 13, 1, mint)
				}
			} else if !g.countWorld(worldHouse0+k, g.pens.DrawHouse(s, k, x, y, 1, g.highContrast)) {
				cottage(s, x, y, []rgb{clay, clay, clay, wood, leaf}[k], true)
			}
		}
		pHive := world.PenPos(farm.Bee)
		if !g.countWorld(worldHouse0+farm.Bee, g.pens.DrawHouse(s, farm.Bee, pHive.X, pHive.Y, 1, g.highContrast)) {
			fill(s, pHive.X-17, pHive.Y-15, 34, 16, wood)
			for row := 0; row < 3; row++ {
				fill(s, pHive.X-14, pHive.Y-22-float64(row*6), 28, 5, gold)
			}
			dot(s, pHive.X, pHive.Y-17, 3, ink)
		}
		g.sign(s, pHive.X, pHive.Y+5, g.tr("APIARY", "TRẠI ONG"))
		if !g.buildings.Draw(s, structureart.House, world.BedPos.X, world.BedPos.Y, 1, g.highContrast) {
			cottage(s, world.BedPos.X, world.BedPos.Y, clay, false)
		}
		g.sign(s, world.BedPos.X, world.BedPos.Y+5, g.tr("FARMHOUSE", "NHÀ NÔNG"))
		nativeWorkshop := g.buildings.Draw(s, structureart.Workshop, world.ProcessPos.X, world.ProcessPos.Y, 1, g.highContrast)
		if !nativeWorkshop {
			cottage(s, world.ProcessPos.X, world.ProcessPos.Y, wood, false)
		}
		workSignY := world.ProcessPos.Y + 8
		if nativeWorkshop {
			workSignY = world.ProcessPos.Y - 146
		}
		g.sign(s, world.ProcessPos.X, workSignY, g.tr("WORKSHOP", "XƯỞNG"))
		x, y := world.ChestPos.X, world.ChestPos.Y
		if !g.buildings.Draw(s, structureart.Chest, x, y, 1, g.highContrast) {
			fill(s, x-9, y-8, 18, 10, wood)
			fill(s, x-8, y-10, 16, 4, gold)
			fill(s, x-2, y-5, 4, 3, cream)
		}
		g.sign(s, world.GateFarm.X, world.GateFarm.Y, g.tr("TOWN  >", "PHỐ  >"))
	} else {
		if !nativeRoad {
			for _, p := range world.Stalls {
				g.terrainPath(s, p.X-28, min(503, p.Y-17), 56, math.Abs(p.Y-493)+25)
			}
			g.terrainPath(s, 106, 463, 1394, 95)
			for j := 0; j < 4; j++ {
				for i := 0; i < 36; i++ {
					fill(s, 119+float64(i*37+j%2*12), 477+float64(j*19), 31, 14, rgb{222, 196, 148, 255})
				}
			}
		}
		if !g.countWorld(worldFountain, g.m11Basin(s)) && !g.countWorld(worldFountain, g.townObjects.Fountain(s, world.FountainPos.X, world.FountainPos.Y, g.highContrast)) {
			dot(s, world.FountainPos.X, world.FountainPos.Y, 41, trackDark)
			dot(s, world.FountainPos.X, world.FountainPos.Y, 32, water)
			dot(s, world.FountainPos.X, world.FountainPos.Y, 12, cream)
		}
		g.townObjects.Planters(s, g.highContrast)
		g.plazaBenchArt(s)
		if !g.townObjects.Bulletin(s, world.FestivalPos.X, world.FestivalPos.Y, g.highContrast) {
			p := world.FestivalPos
			fill(s, p.X-5, p.Y-16, 10, 17, wood)
			fill(s, p.X-13, p.Y-28, 26, 16, trackDark)
		}
		for j, p := range world.Stalls {
			x, y := p.X, p.Y
			labelY := y - float64(townart.StallLabelLift)
			if !g.countWorld(worldStall0+j, g.townObjects.Stall(s, x, y, j, g.highContrast)) {
				labelY = y + 7
				fill(s, x-37, y-29, 74, 27, wood)
				fill(s, x-40, y-38, 80, 12, cream)
				for c := 0; c < 8; c += 2 {
					fill(s, x-40+float64(10*c), y-38, 10, 12, []rgb{leaf, gold, clay, water, wood}[j])
				}
			}
			g.sign(s, x, labelY, []string{g.tr("SEEDS", "HẠT GIỐNG"), g.tr("LIVESTOCK", "VẬT NUÔI"), g.tr("TOOLS", "DỤNG CỤ"), g.tr("MARKET", "CHỢ"), g.tr("RECIPES", "CÔNG THỨC")}[j])
		}
		g.drawWaypost(s)
		g.sign(s, world.GateTown.X, world.GateTown.Y, g.tr("<  FARM", "<  TRẠI"))
	}
	return s
}
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func (g *Game) render(s *ebiten.Image) {
	// Locale-dependent sign art is part of the cache key.
	bk := g.terrainBackdropKey()
	if g.bg == nil || g.bgArea != bk {
		if g.bg != nil {
			g.bg.Deallocate()
		}
		g.bg = g.backdrop(g.state.Area)
		g.bgArea = bk
	}
	s.Fill(deep)
	o := &ebiten.DrawImageOptions{}
	o.GeoM.Scale(g.camera.Zoom, g.camera.Zoom)
	p := g.camera.Screen(world.Vec{})
	o.GeoM.Translate(p.X, p.Y)
	if g.ground != nil {
		s.DrawImage(g.ground, o)
	}
	g.drawClouds(s)
	s.DrawImage(g.bg, o)
	g.m11Jet(s)
	g.plazaFestivalArt(s)
	z := g.camera.Zoom
	if g.state.Area == 0 {
		duck := g.camera.Screen(world.PenPos(farm.Duck))
		g.countWorld(worldPond, g.pens.DrawWater(s, duck.X, duck.Y, z, g.state.Clock, g.reduced, g.highContrast))
		for _, k := range []int{farm.Cow, farm.Sheep} {
			if penart.TroughNeeded(&g.state, k) {
				p := g.camera.Screen(world.PenPos(k))
				g.pens.DrawTrough(s, k, p.X, p.Y, z, g.highContrast)
			}
		}
		g.cultivatedField(s)
		rows, rowCount := fieldRenderOrder(&g.state)
		for _, i := range rows[:rowCount] {
			pp := g.state.PlotPos(i)
			p := g.camera.Screen(world.Vec{X: pp.X, Y: pp.Y})
			x, y := p.X, p.Y
			if x < -25 || x > float64(g.w)+25 || y < -20 || y > float64(g.h)+35 {
				continue
			}
			a := g.state.Plots[i]
			if a.Crop == 0 {
				if !g.photo.clean {
					plotCues(s, a, x, y, z)
				}
				continue
			}
			if !g.highContrast && g.plants.Draw(s, a.Crop, a.Growth, a.Growth >= 1, x, y, z) {
				if !g.photo.clean {
					plotCues(s, a, x, y, z)
				}
				continue
			}
			c := leaf
			if a.Growth >= 1 {
				colors := []rgb{leaf, maize, clay, leaf, gold, cream, maize, clay}
				if a.Crop >= 0 && a.Crop < len(colors) {
					c = colors[a.Crop]
				}
			}
			for n := 0; n < 3; n++ {
				dx := float64(n*4-4) * z
				h := (3 + math.Min(1, a.Growth)*8) * z
				stroke(s, x+dx, y+3*z, x+dx, y+3*z-h, z, deep)
				fill(s, x+dx-2*z, y+z-h, 4*z, 3*z, c)
			}
			if !g.photo.clean {
				plotCues(s, a, x, y, z)
			}
		}
	}
	q := g.state.Target()
	if !g.photo.clean && g.menu != focusPanel && g.state.Area == 0 && q.Kind == "plot" {
		pp := g.state.PlotPos(q.Index)
		v := g.camera.Screen(world.Vec{X: pp.X, Y: pp.Y})
		border(s, v.X-8*z, v.Y-8*z, 16*z, 16*z, 1.2*z, white)
	}
	if g.state.Area == farm.Town {
		g.drawNPCs(s)
	} else {
		g.lastNPCValid = false
		g.drawHerd(s)
	}
	pl := g.camera.Screen(world.Vec{X: g.state.Player.X, Y: g.state.Player.Y})
	x, y := pl.X, pl.Y
	// Drawable actor uses a foot anchor: collision and camera positions remain independent.
	draw := func(dx, dy, w, h float64, c rgb) { fill(s, x+dx*z, y+dy*z, w*z, h*z, c) }
	bob := 0.
	if !g.reduced && g.state.Walking && g.ticks/7%2 == 1 {
		bob = 1
	}
	draw(-7, -1, 14, 3, moss)
	at := float64(g.ticks) / 60
	if g.reduced {
		at = 0
	}
	g.playerArtDrawn = !g.highContrast && g.sprites.DrawPlayer(s, x, y, z, g.state.Facing, g.state.Walking && !g.reduced, at)
	if !g.playerArtDrawn {
		draw(-5, -7+bob, 4, 7-bob, ink)
		draw(1, -7, 4, 7-bob, ink)
		draw(-6, -14+bob, 12, 9, deep)
		draw(-5, -13+bob, 10, 6, leaf)
		draw(-3, -10+bob, 6, 5, water)
		draw(-4, -20+bob, 8, 7, track)
		draw(-5, -21+bob, 10, 4, wood)
		if g.state.Facing != 1 {
			draw(-3, -17+bob, 1, 1, ink)
			draw(2, -17+bob, 1, 1, ink)
		}
		draw(-8, -22+bob, 16, 3, wood)
		draw(-5, -26+bob, 10, 4, gold)
		draw(-4, -25+bob, 8, 2, maize)
	}
	g.drawWeatherGrade(s)
	g.drawLanterns(s)
	if g.photo.clean {
		return
	}
	g.plazaBoardCue(s)
	if g.menu != focusPanel {
		g.navWorldDraw(s)
	}
	g.contrastCues(s)
	g.hud(s)
	g.diagnosticsDraw(s)
	switch g.menu {
	case playing:
	case help:
		g.referenceDraw(s)
	case focusPanel:
		g.focusDraw(s)
	case sleep:
		g.restDraw(s)
	case profilePanel:
		g.profileDraw(s)
	case practicePanel:
		g.practiceDraw(s)
	case journalPanel:
		g.journalDraw(s)
	case plazaPanel:
		g.plazaDraw(s)
	case insightPanel:
		g.insightDraw(s)
	case artisanPanel:
		g.pantryDraw(s)
	case navPanel:
		g.navDraw(s)
	case paused:
		g.pauseDraw(s)
	case preferences:
		g.prefsDraw(s)
	case healthPanel:
		g.healthDraw(s)
	case rehomePanel:
		g.rehomeDraw(s)
	case planning:
		g.planDraw(s)
	case bagPanel:
		g.bagDraw(s)
	case pairBench, courier:
		g.commerceDraw(s)
	case chest, care:
		g.drawActivity(s)
	case merchant:
		g.drawShop(s)
	case neighbor:
		g.questDraw(s)
	default:
		g.modal(s)
	}
}
func plotCues(s *ebiten.Image, a farm.Plot, x, y, z float64) {
	if a.Fertilized {
		fill(s, x-5*z, y+5*z, 2*z, 2*z, maize)
		fill(s, x+2*z, y+5*z, 2*z, 2*z, maize)
	}
	if a.Crop != 0 && a.Growth >= 1 {
		fill(s, x-7*z, y-8*z, 3*z, 2*z, gold)
	}
}
func timeText(clock float64) string {
	m := 360 + int(clock*1.75)
	if clock >= 480 {
		m = 1200 + int((clock-480)*2)
	}
	m = max(360, min(1439, m))
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
