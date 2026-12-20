package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/plaza"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Bench belongs to the Town backdrop and shares the exact interaction point.
func (g *Game) plazaBenchArt(dst *ebiten.Image) {
	b := plaza.Bench
	if g.townObjects.Bench(dst, b.X, b.Y, g.highContrast) {
		return
	}
	edge, face := ink, wood
	if g.highContrast {
		edge, face = deep, white
	}
	fill(dst, b.X-21, b.Y-5, 4, 6, edge)
	fill(dst, b.X+17, b.Y-5, 4, 6, edge)
	fill(dst, b.X-23, b.Y-14, 46, 11, edge)
	fill(dst, b.X-23, b.Y-24, 46, 10, edge)
	fill(dst, b.X-20, b.Y-22, 40, 6, face)
	fill(dst, b.X-20, b.Y-12, 40, 6, face)
}

// Festival trim is dynamic: no stale celebratory layer after the clock closes
// the fair. It is rendered before actors so it cannot obscure a talk target.
func (g *Game) plazaFestivalArt(dst *ebiten.Image) {
	if g.state.Area != farm.Town || plaza.Phase(&g.state) != plaza.Open {
		return
	}
	p := world.FountainPos
	cam := g.camera
	edge, accent, light := ink, []rgb{water, leaf, gold, clay}[farm.Season(g.state.Day)], maize
	flag := []rgb{{196, 95, 104, 255}, {213, 150, 55, 255}, {177, 81, 62, 255}, {101, 132, 145, 255}}[farm.Season(g.state.Day)]
	if g.highContrast {
		edge, accent, light, flag = deep, white, white, maize
	}
	yl := func(x float64) float64 { return p.Y - 73 + 11*(1-(x/105)*(x/105)) }
	for j := 0; j < 14; j++ {
		x := -105 + 15*float64(j)
		u, v := cam.Screen(world.Vec{X: p.X + x, Y: yl(x)}), cam.Screen(world.Vec{X: p.X + x + 15, Y: yl(x + 15)})
		stroke(dst, u.X, u.Y, v.X, v.Y, 1.4*cam.Zoom, edge)
	}
	for j := 1; j <= 11; j++ {
		x := -105 + 17.5*float64(j)
		q := cam.Screen(world.Vec{X: p.X + x, Y: yl(x)})
		r := cam.Zoom
		c := flag
		if j%2 == 0 {
			c = accent
		}
		if j%2 == 1 {
			for i := 0; i < 10; i++ {
				d := (10. - float64(i)) * .55 * r
				fill(dst, q.X-d, q.Y+float64(i)*r, d*2, r, c)
			}
		} else {
			fill(dst, q.X-5*r, q.Y, 10*r, 10*r, edge)
			fill(dst, q.X-4*r, q.Y+r, 8*r, 8*r, c)
		}
		dot(dst, q.X, q.Y+2*r, 1.15*r, light)
	}
	for _, side := range []float64{-1, 1} {
		for i := 0; i < 2; i++ {
			q := cam.Screen(world.Vec{X: p.X + side*(66+11*float64(i)), Y: p.Y - 9 + 9*float64(i)})
			r := cam.Zoom
			dot(dst, q.X, q.Y, 9*r, rgb{253, 227, 172, 45})
			fill(dst, q.X-3.6*r, q.Y-4*r, 7.2*r, 8*r, edge)
			fill(dst, q.X-2.2*r, q.Y-2.6*r, 4.4*r, 5.2*r, light)
		}
	}
}
func (g *Game) plazaBoardCue(dst *ebiten.Image) {
	if g.state.Area != farm.Town || g.menu != playing || g.camera.Zoom <= 0 {
		return
	}
	if g.plazaActionHint() == "" {
		return
	}
	p := world.FestivalPos
	if plaza.CanOpenBench(&g.state) {
		p = plaza.Bench
	}
	q := g.camera.Screen(p.Add(world.Vec{Y: -31}))
	r := math.Max(1, g.camera.Zoom)
	vector.FillRect(dst, float32(q.X-8), float32(q.Y-4), 16, 8, deep, false)
	dot(dst, q.X, q.Y, 2.5*r, maize)
}
