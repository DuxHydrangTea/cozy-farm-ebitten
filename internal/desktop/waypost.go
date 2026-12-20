package desktop

import (
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

// The original Town post is a grid corner, not a collision or interaction target.
func (g *Game) drawWaypost(s *ebiten.Image) {
	const x, y = 17 * 16., 29 * 16.
	fill(s, x-4, y-101, 8, 102, wood)
	names := [...]string{g.tr("To farm", "Về trại"), g.tr("Plaza", "Quảng trường"), g.tr("Stalls", "Dãy quầy")}
	for i, goal := range [...]world.Vec{world.GateTown, world.FestivalPos, world.Stalls[0]} {
		yy := y - 101 + float64(i*29)
		fill(s, x-76, yy, 152, 25, deep)
		g.townObjects.Waypost(s, x-76, yy, 152, 25, g.highContrast)
		c := cream
		if g.highContrast {
			fill(s, x-74, yy+2, 148, 21, white)
			c = ink
		}
		dx, dy := goal.X-x, goal.Y-y
		if math.Abs(dx) >= math.Abs(dy) {
			dx = math.Copysign(1, dx)
			dy = 0
		} else {
			dx = 0
			dy = math.Copysign(1, dy)
		}
		ax, ay := x-59., yy+12
		stroke(s, ax-dx*7, ay-dy*7, ax+dx*7, ay+dy*7, 2, c)
		for _, side := range []float64{-1, 1} {
			stroke(s, ax+dx*7, ay+dy*7, ax+dx-dy*side*5, ay+dy+dx*side*5, 2, c)
		}
		g.fitLabel(s, x-46, yy+5, 115, names[i], 13, c)
	}
}
