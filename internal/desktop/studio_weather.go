package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

// RGBA colors passed to Ebitengine primitives must be premultiplied.
func photoColor(c rgb, opacity float64) rgb {
	a := math.Max(0, math.Min(1, opacity))
	return rgb{uint8(math.Round(float64(c.R) * a)), uint8(math.Round(float64(c.G) * a)), uint8(math.Round(float64(c.B) * a)), uint8(math.Round(255 * a))}
}
func studioEase(k float64) float64 { k = math.Max(0, math.Min(1, k)); return k * k * (3 - 2*k) }
func studioNoise(v int) float64 {
	u := uint32(v)*747796405 + 2891336453
	m := ((u >> ((u >> 28) + 4)) ^ u) * 277803737
	return float64(((m>>22)^m)&4095) / 4095
}
func studioSky(day, mode int) int {
	if mode >= 1 && mode <= 4 {
		return mode
	}
	d := (max(day, 1) - 1) % 7
	s := farm.Season(day)
	switch d {
	case 1, 5:
		return 2
	case 2, 4:
		if s == 3 {
			return 4
		}
		if s != 1 || d != 4 {
			return 3
		}
	}
	return 1
}
func photoGradient(s *ebiten.Image, w, h float64, c rgb, a, b float64, vertical bool) {
	// Each band is a distinct alpha step of the smooth daylight falloff; no allocation.
	const steps = 96
	for j := 0; j < steps; j++ {
		a0 := float64(j) / steps
		a1 := float64(j+1) / steps
		col := photoColor(c, a+(b-a)*(a0+a1)*.5)
		if vertical {
			y, ey := math.Round(a0*h), math.Round(a1*h)
			fill(s, 0, y, w, ey-y, col)
		} else {
			x, ex := math.Round(a0*w), math.Round(a1*w)
			fill(s, x, 0, ex-x, h, col)
		}
	}
}
func (g *Game) studioGrade(s *ebiten.Image) {
	v := &g.photo
	light := v.view.LightClock(g.state.Clock)
	w, h := float64(g.w), float64(g.h)
	daylight := func() {
		morning := 1 - studioEase(light/64)
		twilight := studioEase((light - 405) / (farm.Dusk - 405))
		if morning > 0 {
			photoGradient(s, w, h, rgb{245, 194, 115, 255}, .29*morning, .03*morning, false)
		}
		if twilight > 0 {
			d := .51
			if g.highContrast {
				d = .32
			}
			photoGradient(s, w, h, rgb{51, 64, 86, 255}, (d+.06)*twilight, (d-.025)*twilight, true)
		}
		if light > 405 && light < farm.Dusk+35 {
			glow := twilight * (1 - studioEase((light-(farm.Dusk-22))/57))
			photoGradient(s, w, h, rgb{226, 121, 89, 255}, .01*glow, .23*glow, false)
		}
	}
	if g.highContrast {
		daylight()
	}
	sky := studioSky(g.state.Day, v.view.Sky)
	if sky != 1 {
		clrs := [5]rgb{{}, {}, {76, 92, 87, 255}, {72, 96, 101, 255}, {199, 213, 207, 255}}
		alpha := [5]float64{0, 0, 18. / 255, 35. / 255, 31. / 255}
		fill(s, 0, 0, w, h, photoColor(clrs[sky], alpha[sky]))
		phase := v.phase
		if g.reduced {
			phase = 0
		}
		for i := 0; sky >= 3 && i < 18; i++ {
			x, y, rate := studioNoise(i+1270), studioNoise(i+1420), studioNoise(i+1600)
			if sky == 3 {
				x += phase * .063
				y += phase * (.28 + rate*.19)
			} else {
				x += math.Sin(phase*.55+float64(i)) * .025
				y += phase * (.045 + rate*.05)
			}
			x = (x - math.Floor(x)) * w
			y = (y - math.Floor(y)) * h
			if sky == 3 {
				if g.highContrast {
					stroke(s, x, y, x+4, y+13+rate*7, 3.8, deep)
					stroke(s, x, y, x+4, y+13+rate*7, 1.65, white)
				} else {
					stroke(s, x, y, x+3.7, y+10.5+rate*7, 1.1, photoColor(rgb{205, 228, 218, 255}, 171./255))
				}
			} else {
				r := 1.3 + rate*1.4
				if g.highContrast {
					dot(s, x, y, r+1.9, deep)
					dot(s, x, y, r+.2, white)
				} else {
					dot(s, x, y, r, photoColor(cream, .77))
				}
				if i%4 == 0 {
					stroke(s, x-r-1, y, x+r+1, y, 1, photoColor(cream, .74))
					stroke(s, x, y-r-1, x, y+r+1, 1, photoColor(cream, .74))
				}
			}
		}
	}
	if !g.highContrast {
		daylight()
	}
}
