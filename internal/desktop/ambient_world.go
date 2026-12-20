package desktop

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type ambientVisuals struct{ cloud, lantern, white *ebiten.Image }

func loadAmbient(root string) (a ambientVisuals) {
	if root == "" {
		return
	}
	dir, e := os.OpenRoot(root)
	if e != nil {
		return
	}
	defer dir.Close()
	if im := localart.ReadPNG(dir, "Weather effects/Clouds.png", 128, 128); im != nil {
		a.cloud = ebiten.NewImageFromImage(im)
	}
	if im := localart.ReadPNG(dir, "Outdoor decoration/Lantern.png", 16, 16); im != nil {
		a.lantern = ebiten.NewImageFromImage(im)
	}
	return
}
func (a *ambientVisuals) close() {
	if a == nil {
		return
	}
	for _, tex := range []*ebiten.Image{a.cloud, a.lantern, a.white} {
		if tex != nil {
			tex.Deallocate()
		}
	}
	*a = ambientVisuals{}
}
func (g *Game) weatherNow() (sky int, light, phase float64) {
	sky = studioSky(g.state.Day, 0)
	light, phase = g.state.Clock, g.visualAge
	if g.photo.clean {
		sky = studioSky(g.state.Day, g.photo.view.Sky)
		light = g.photo.view.LightClock(g.state.Clock)
		phase = g.photo.phase
	}
	if g.reduced {
		phase = 0
	}
	return
}

type cloudSample struct {
	x, y, w, h float64
	source     image.Rectangle
}

func cloudAt(area, sky int, light, phase float64, hc bool, id int) (cloudSample, bool) {
	if sky != 2 || hc || !(light >= 0 && light < farm.Dusk) || id < 0 || id >= 2 {
		return cloudSample{}, false
	}
	if math.IsNaN(phase) || math.IsInf(phase, 0) || phase < 0 {
		phase = 0
	}
	phase = math.Min(phase, 1e6)
	width := [2]float64{420, 320}[id]
	height := width * .49
	raw := [2]float64{500, 1160}[id] + phase*float64(8+id*3)
	const cycle = float64(world.WorldW) + 480
	x := raw - math.Floor(raw/cycle)*cycle - 240
	y := [2]float64{245, 615}[id]
	if area == farm.Town {
		y += 50
	}
	return cloudSample{x - width/2, y - height/2, width, height, image.Rect(id*64, id*64, id*64+64, id*64+64)}, true
}
func (g *Game) drawClouds(s *ebiten.Image) {
	sky, light, phase := g.weatherNow()
	if sky != 2 || g.highContrast || light >= farm.Dusk {
		return
	}
	z := g.camera.Zoom
	for j := range 2 {
		a, ok := cloudAt(g.state.Area, sky, light, phase, g.highContrast, j)
		if !ok {
			continue
		}
		pt := g.camera.Screen(world.Vec{X: a.x, Y: a.y})
		w, h := a.w*z, a.h*z
		if pt.X+w < 0 || pt.X >= float64(g.w) || pt.Y+h < 0 || pt.Y >= float64(g.h) {
			continue
		}
		if g.air.cloud != nil {
			im := g.air.cloud.SubImage(a.source).(*ebiten.Image)
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Scale(w/64, h/64)
			op.GeoM.Translate(pt.X, pt.Y)
			op.ColorScale.ScaleAlpha(.21)
			s.DrawImage(im, op)
			continue
		}
		// Source fallback uses two broad dim ellipses, under every building and actor.
		cx, cy := pt.X+w*.5, pt.Y+h*.52
		c := photoColor(rgb{30, 46, 36, 255}, 15./255)
		g.ellipse(s, cx, cy, w*.35, h*.25, c)
		g.ellipse(s, cx-w*.15, cy-h*.12, w*.19, h*.20, c)
	}
}
func (g *Game) whiteTex() *ebiten.Image {
	if g.air.white == nil {
		g.air.white = ebiten.NewImage(3, 3)
		g.air.white.Fill(color.White)
	}
	return g.air.white
}
func coloredVertex(x, y float64, c rgb, alpha float64) ebiten.Vertex {
	return ebiten.Vertex{DstX: float32(x), DstY: float32(y), SrcX: 1.5, SrcY: 1.5, ColorR: float32(c.R) / 255, ColorG: float32(c.G) / 255, ColorB: float32(c.B) / 255, ColorA: float32(alpha)}
}
func (g *Game) gradient(s *ebiten.Image, w, h float64, c rgb, a, b float64, vertical bool) {
	aa, bb := a, b
	if vertical {
		aa, bb = b, a
	}
	v := [4]ebiten.Vertex{coloredVertex(0, 0, c, a), coloredVertex(w, 0, c, bb), coloredVertex(0, h, c, aa), coloredVertex(w, h, c, b)}
	s.DrawTriangles(v[:], []uint16{0, 1, 2, 1, 3, 2}, g.whiteTex(), nil)
}
func (g *Game) ellipse(s *ebiten.Image, x, y, rx, ry float64, c rgb) {
	if rx <= 0 || ry <= 0 || c.A == 0 {
		return
	}
	un := rgb{uint8(min(255, uint32(c.R)*255/uint32(c.A))), uint8(min(255, uint32(c.G)*255/uint32(c.A))), uint8(min(255, uint32(c.B)*255/uint32(c.A))), 255}
	g.radial(s, x, y, rx, ry, un, float64(c.A)/255, float64(c.A)/255)
}
func (g *Game) radial(s *ebiten.Image, x, y, rx, ry float64, c rgb, center, edge float64) {
	const n = 32
	var v [n + 2]ebiten.Vertex
	var idx [n * 3]uint16
	v[0] = coloredVertex(x, y, c, center)
	for j := 0; j <= n; j++ {
		sn, cs := math.Sincos(2 * math.Pi * float64(j) / n)
		v[j+1] = coloredVertex(x+cs*rx, y+sn*ry, c, edge)
		if j < n {
			idx[j*3+1] = uint16(j + 1)
			idx[j*3+2] = uint16(j + 2)
		}
	}
	s.DrawTriangles(v[:], idx[:], g.whiteTex(), nil)
}
func eachLamp(area int, visit func(world.Vec)) {
	if area == farm.Town {
		for _, p := range world.Stalls {
			visit(world.Vec{X: p.X - 32, Y: p.Y - 43})
		}
		visit(world.Vec{X: world.GateTown.X + 27, Y: world.GateTown.Y - 37})
		visit(world.Vec{X: 735, Y: 421})
		visit(world.Vec{X: 882, Y: 421})
		return
	}
	for _, p := range []world.Vec{world.BedPos, world.ProcessPos} {
		for _, x := range []float64{-24, 24} {
			visit(world.Vec{X: p.X + x, Y: p.Y - 37})
		}
	}
	visit(world.Vec{X: world.GateFarm.X - 27, Y: world.GateFarm.Y - 37})
}
func lampStrength(clock float64) float64 { return math.Max(0, math.Min(1, (clock-435)/45)) }
func (g *Game) drawLanterns(s *ebiten.Image) {
	_, clock, t := g.weatherNow()
	strength := lampStrength(clock)
	if strength <= 0 {
		return
	}
	z := g.camera.Zoom
	eachLamp(g.state.Area, func(p world.Vec) {
		v := g.camera.Screen(p)
		r := (21 + 1.6*math.Sin(t*2.6+p.X*.2)) * z
		if v.X+r < 0 || v.X-r > float64(g.w) || v.Y+r < 0 || v.Y-r > float64(g.h) {
			return
		}
		g.radial(s, v.X, v.Y, r, r, gold, .52*strength, 0)
		if g.state.Area == farm.Town && g.air.lantern != nil && !g.highContrast {
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Scale(z, z)
			op.GeoM.Translate(v.X-8*z, v.Y-7*z)
			op.ColorScale.ScaleAlpha(float32(strength))
			s.DrawImage(g.air.lantern, op)
			return
		}
		dot(s, v.X, v.Y, math.Max(2, 4*z), photoColor(gold, .93*strength))
		dot(s, v.X, v.Y, math.Max(1, 2*z), photoColor(cream, strength))
	})
}
func (g *Game) weatherName(sky int) string {
	if sky < 1 || sky > 4 {
		return ""
	}
	return g.tr([5]string{"", "Clear", "Cloudy", "Rain", "Flurries"}[sky], [5]string{"", "Trời quang", "Nhiều mây", "Mưa", "Tuyết"}[sky])
}
func (g *Game) clockGlyph(s *ebiten.Image, x, y, clock float64) {
	switch {
	case clock >= farm.Dusk:
		dot(s, x, y, 7, cream)
		dot(s, x+3, y-3, 5, deep)
	case clock >= 60 && clock < 405:
		dot(s, x, y, 4.8, gold)
		for j := 0; j < 6; j++ {
			a := float64(j) * math.Pi / 3
			sn, cs := math.Sincos(a)
			stroke(s, x+cs*7, y+sn*7, x+cs*9, y+sn*9, 1.1, gold)
		}
	default:
		c := gold
		if clock >= 405 {
			c = rgb{238, 160, 121, 255}
		}
		cy := y + 1
		if clock >= 405 {
			cy = y + 4
		}
		dot(s, x, cy, 5.4, c)
		fill(s, x-8, y+4, 16, 3, deep)
		stroke(s, x-7, y+4, x+7, y+4, 1.3, c)
		if clock < 60 {
			stroke(s, x, y-8, x, y-6, 1.2, c)
		}
	}
}
func (g *Game) setupWeather(scene string) error {
	g.state.Area = farm.Farm
	g.state.Player = world.Vec{X: world.BedPos.X + 65, Y: world.BedPos.Y + 35}
	g.state.Day = 1
	g.state.Clock = 180
	g.visualAge = 0
	g.menu = playing
	switch scene {
	case "weather-clear":
	case "weather-cloudy":
		g.state.Day = 2
	case "weather-rain":
		g.state.Day = 3
	case "weather-winter-clear":
		g.state.Day = 22
	case "weather-snow":
		g.state.Day = 24
	case "weather-dawn":
		g.state.Clock = 16
	case "weather-dusk":
		g.state.Clock = 463
	case "weather-night":
		g.state.Clock = 550
	case "weather-lanterns", "weather-town-clear":
		g.state.Area = farm.Town
		if scene == "weather-lanterns" {
			g.state.Clock = 550
		}
		g.state.Player = world.FountainPos
	default:
		return fmt.Errorf("unknown world weather scene: %s", scene)
	}
	return nil
}
