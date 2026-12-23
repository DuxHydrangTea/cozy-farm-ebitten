package desktop

import (
	"image"
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *riverGame) toggleRiverCollision() { g.debugCollision = !g.debugCollision }

func (g *riverGame) riverCollisionVisible() bool {
	return g.debugCollision && !g.help && !g.mapOpen && !g.inv.open && !g.cropPicker && !g.farmPanel.open && !g.saveExit.open
}

const (
	collisionOutside = -3
	collisionTerrain = -2
	collisionGate    = -1
	collisionClear   = 0
)

// Only terrain and the non-blocking gate markers are tile-sized. Objects are
// drawn from the exact same native rectangles used by movement.
func riverCollisionCell(s *r.State, p r.Cell) int {
	if !p.Valid() {
		return collisionOutside
	}
	land := r.Land(p)
	if land == r.Water || land == r.Falls {
		return collisionTerrain
	}
	if i := s.Index(p); i >= 0 {
		o := s.Objects[i]
		if (o.Kind == r.Gate || o.Kind.Pen() && o.Foot == p) && s.Walkable(p) {
			return collisionGate
		}
	}
	return collisionClear
}

var (
	collisionObjectInk = rgb{251, 148, 83, 255}
	collisionWaterInk  = rgb{103, 211, 255, 255}
	collisionGateInk   = rgb{131, 252, 170, 255}
	collisionFeetInk   = rgb{255, 238, 115, 255}
)

func (g *riverGame) drawRiverCollision(dst *e.Image, cam riverCamera) {
	if !g.riverCollisionVisible() {
		return
	}
	const step = 2 * r.Tile
	// Camera is clamped to the world, in logical display pixels. Include a halo
	// to keep the true outlines stable even when partly off-screen.
	left, top := cam.x/step, cam.y/step
	nx, ny := (cam.x+1279)/step-left+1, (cam.y+719)/step-top+1
	var grid [26][43]int
	for row := -1; row <= ny; row++ {
		for col := -1; col <= nx; col++ {
			grid[row+1][col+1] = riverCollisionCell(g.s, r.At(top+row, left+col))
		}
	}
	for row := range ny {
		for col := range nx {
			id := grid[row+1][col+1]
			if id == collisionClear || id == collisionOutside {
				continue
			}
			x, y := float64((left+col)*step-cam.x), float64((top+row)*step-cam.y)
			if id == collisionGate {
				for _, dx := range []float64{2, step - 9} {
					for _, dy := range []float64{2, step - 4} {
						fill(dst, x+dx, y+dy, 7, 2, collisionGateInk)
						xx, yy := dx, dy
						if dx > 2 {
							xx += 5
						}
						if dy > 2 {
							yy -= 5
						}
						fill(dst, x+xx, y+yy, 2, 7, collisionGateInk)
					}
				}
				continue
			}
			ink, wash := collisionWaterInk, rgb{7, 25, 42, 48}
			fill(dst, x, y, step, step, wash)
			if grid[row][col+1] != id {
				fill(dst, x, y, step, 2, ink)
			}
			if grid[row+2][col+1] != id {
				fill(dst, x, y+step-2, step, 2, ink)
			}
			if grid[row+1][col] != id {
				fill(dst, x, y, 2, step, ink)
			}
			if grid[row+1][col+2] != id {
				fill(dst, x+step-2, y, 2, step, ink)
			}
		}
	}
	view := image.Rect(cam.x/2, cam.y/2, (cam.x+1280)/2+1, (cam.y+720)/2+1)
	for i := range g.s.Objects {
		g.s.CollisionRects(i, func(q image.Rectangle) bool {
			if q.Overlaps(view) {
				x, y := float64(2*q.Min.X-cam.x), float64(2*q.Min.Y-cam.y)
				w, h := float64(2*q.Dx()), float64(2*q.Dy())
				fill(dst, x, y, w, h, rgb{38, 18, 9, 48})
				border(dst, x, y, w, h, 2, collisionObjectInk)
			}
			return true
		})
	}
	probes := r.PlayerContactPoints(g.s.Player)
	project := func(v float64, offset int) float64 { return math.Round(2*v) - float64(offset) }
	x, y := project(probes[0].X, cam.x), project(probes[0].Y, cam.y)
	w, h := project(probes[2].X, cam.x)-x, project(probes[2].Y, cam.y)-y
	border(dst, x-1, y-1, w+3, h+3, 3, dark)
	border(dst, x, y, w+1, h+1, 1, collisionFeetInk)
	for _, p := range probes {
		px, py := project(p.X, cam.x), project(p.Y, cam.y)
		fill(dst, px-2, py-2, 5, 5, dark)
		fill(dst, px-1, py-1, 3, 3, collisionFeetInk)
	}
	// A compact, passive key beside the map controls; hidden in modal screens.
	fill(dst, 1019, 312, 238, 103, rgb{22, 37, 35, 242})
	g.ui.fitLabel(dst, 1030, 317, 216, "F8   /   VA CHẠM", 16, cream)
	for i, q := range []struct {
		label string
		ink   rgb
	}{
		{"Vật cản", collisionObjectInk}, {"Nước / thác chặn", collisionWaterInk},
		{"Cổng đi được", collisionGateInk}, {"Vùng chân 10 × 10", collisionFeetInk},
	} {
		yy := 340 + float64(i)*17
		fill(dst, 1031, yy+4, 10, 7, q.ink)
		g.ui.fitLabel(dst, 1049, yy, 195, q.label, 14, cream)
	}
}
