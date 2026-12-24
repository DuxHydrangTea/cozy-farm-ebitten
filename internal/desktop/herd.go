package desktop

import (
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

func shelterAt(clock float64) float64 {
	s := max(min(1, max(0, (clock-farm.Dusk+5)/9)), min(1, max(0, 1-clock/4)))
	return s * s * (3 - 2*s)
}
func herdPlace(kind, index, rank int, shelter, elapsed float64) world.Vec {
	p := world.PenPos(kind)
	speed := .48
	if kind == farm.Bee {
		speed = 1.42
	}
	phase := elapsed*speed + float64(index)*2.39996
	x, y := math.Sin(phase), math.Cos(phase*.83)
	var ax, ay, bx, by float64
	switch kind {
	case farm.Bee:
		ax = x * (25 + float64(rank)*3)
		ay = y*12 - 25
		by = -20
	case farm.Duck:
		ax = float64(rank%3-1)*28 + x*11
		ay = float64(rank/3)*16 + y*8
		bx = 40 + float64(rank%2)*8
		by = 25 + float64(rank/2)*5
	default:
		ax = float64(rank%3-1)*32 + x*12
		ay = 23 + float64(rank/3)*25 + y*8
		bx = float64(rank%3-1) * 3
		by = -9 + float64(rank/3)*2
	}
	return world.Vec{X: p.X + ax*(1-shelter) + bx*shelter, Y: p.Y + ay*(1-shelter) + by*shelter}
}
func (g *Game) drawHerd(s *ebiten.Image) {
	var ranks [6]int
	var readyInHouse [6]bool
	sh := shelterAt(g.state.Clock)
	z := g.camera.Zoom
	t := g.state.Clock
	if g.reduced {
		t = 0
	}
	for i, a := range g.state.Animals {
		if a.Kind < farm.Chicken || a.Kind > farm.Bee {
			continue
		}
		rank := ranks[a.Kind]
		ranks[a.Kind]++
		if sh >= .94 && a.Kind != farm.Duck {
			if !g.photo.clean && a.Progress >= 1 && !readyInHouse[a.Kind] {
				p := world.PenPos(a.Kind)
				p.X += 26
				p.Y -= 40
				v := g.camera.Screen(p)
				dot(s, v.X, v.Y, 5.5*z, deep)
				dot(s, v.X, v.Y, 3.6*z, gold)
				readyInHouse[a.Kind] = true
			}
			continue
		}
		sample := func(elapsed float64) world.Vec { return herdPlace(a.Kind, i, rank, sh, elapsed) }
		p := g.camera.Screen(sample(t))
		moving := localAnimalMotion(sample, t, .02, animalart.DefaultMotion(), false)
		if g.reduced {
			moving.Moving = false
		}
		x, y := p.X, p.Y
		if x < -18*z || x > float64(g.w)+18*z || y < -20*z || y > float64(g.h)+36*z {
			continue
		}
		r := func(dx, dy, w, h float64, c rgb) { fill(s, x+dx*z, y+dy*z, w*z, h*z, c) }
		d := func(dx, dy, rad float64, c rgb) { dot(s, x+dx*z, y+dy*z, rad*z, c) }
		if a.Kind != farm.Bee {
			r(-7, 0, 14, 2, moss)
		}
		if !g.countWorld(worldAnimal, g.livestock.DrawMotion(s, a.Kind, x, y, z, t, i, moving, sh, g.highContrast)) {
			if a.Kind == farm.Bee {
				d(0, 0, 4, gold)
				r(-1, -3, 1.5, 6, ink)
				d(2, -3, 2, cream)
			} else if a.Kind == farm.Chicken || a.Kind == farm.Duck {
				r(-6, -1, 13, 2, moss)
				r(-3, -4, 2, 4, wood)
				r(2, -4, 2, 4, wood)
				body := cream
				if a.Kind == farm.Duck {
					body = leaf
				}
				d(-1, -8, 6, body)
				d(4, -12, 4, body)
				r(6, -12, 4, 2, gold)
				r(4, -13, 1, 1, ink)
				if a.Kind == farm.Chicken {
					r(2, -17, 3, 2, clay)
				} else {
					r(2, -9, 4, 2, cream)
				}
				r(-7, -10, 3, 3, body)
			} else {
				r(-9, -1, 18, 3, moss)
				r(-7, -7, 3, 7, wood)
				r(4, -7, 3, 7, wood)
				r(-10, -15, 18, 10, cream)
				r(5, -18, 9, 9, cream)
				r(12, -13, 3, 3, track)
				r(10, -16, 2, 2, ink)
				if a.Kind == farm.Cow {
					r(-7, -15, 4, 4, ink)
					r(-1, -12, 5, 4, ink)
					r(6, -21, 2, 4, gold)
					r(11, -21, 2, 4, gold)
				} else {
					d(-7, -14, 4, cream)
					d(-2, -15, 5, cream)
					d(3, -15, 4, cream)
					r(5, -16, 4, 5, wood)
				}
			}
		}
		if g.photo.clean {
			continue
		}
		if a.Progress >= 1 {
			dy := -28.
			if a.Kind == farm.Bee {
				dy = -11
			}
			d(0, dy, 4.6, deep)
			d(0, dy, 2.9, gold)
		} else if a.Feed <= 0 && a.Progress <= .999 && g.state.Clock < farm.Dusk {
			d(9, -23, 3.3, deep)
			d(9, -23, 2, clay)
		}
	}
}
