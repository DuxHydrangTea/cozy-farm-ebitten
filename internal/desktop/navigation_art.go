package desktop

import (
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"unicode/utf8"
)

// Draw the game's actual roads, field bounds, counters and pens at their world
// coordinates. This native schematic remains available without any image pack.
func atlasTerrain(s *ebiten.Image, r box, a world.Area) {
	project := func(x, y float64) world.Vec { return miniPoint(r, world.Vec{X: x, Y: y}) }
	rect := func(x, y, w, h float64, c rgb) {
		p, q := project(x, y), project(x+w, y+h)
		fill(s, p.X, p.Y, q.X-p.X, q.Y-p.Y, c)
	}
	frame := func(x, y, w, h float64, c rgb) {
		p, q := project(x, y), project(x+w, y+h)
		border(s, p.X, p.Y, q.X-p.X, q.Y-p.Y, 1, c)
	}
	if a == world.Farm {
		rect(127, 363, 1380, 53, track)
		rect(1359, 378, 106, 231, track)
		// The field is one larger, movable-cell planting area in the owner's layout.
		fx, fy := float64(world.FieldWest*world.Tile), float64(world.FieldNorth*world.Tile)
		fw, fh := float64((world.FieldEast-world.FieldWest)*world.Tile), float64((world.FieldSouth-world.FieldNorth)*world.Tile)
		rect(fx, fy, fw, fh, trackDark)
		frame(fx, fy, fw, fh, wood)
		for i := 1; i < 6; i++ {
			rect(fx+4, fy+fh*float64(i)/6, fw-8, 3, track)
		}
		for _, q := range []world.Vec{world.BedPos, world.ProcessPos} {
			rect(q.X-40, q.Y-59, 80, 51, wood)
		}
		for i := 1; i <= 5; i++ {
			q := world.PenPos(i)
			frame(q.X-59, q.Y-34, 118, 76, wood)
		}
		q := world.PenPos(2)
		rect(q.X-52, q.Y-24, 104, 47, water)
	} else {
		rect(108, 467, 1390, 87, cream)
		for _, q := range world.Stalls {
			rect(q.X-38, q.Y-25, 76, 25, wood)
			rect(q.X-40, q.Y-34, 80, 11, clay)
		}
		q := project(world.FountainPos.X, world.FountainPos.Y)
		dot(s, q.X, q.Y, float64(r.w)*47/world.WorldW, water)
	}
}
func boxesTouch(a, b box) bool {
	return a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}
func (g *Game) atlasLabels(s *ebiten.Image, r box, a world.Area) {
	var used [40]box
	n := 0
	put := func(b box) {
		if n < len(used) {
			used[n] = b
			n++
		}
	}
	placeAt := func(p nav.Place) (world.Vec, bool) {
		if !g.plazaKnown(p) {
			return world.Vec{}, false
		}
		area, q, ok := (nav.Pin{Place: p}).Landmark(&g.state)
		return miniPoint(r, q), ok && area == a
	}
	for p := nav.Field; p <= nav.SouthFlowers; p++ {
		if q, ok := placeAt(p); ok {
			put(box{int(q.X) - 6, int(q.Y) - 6, 13, 13})
		}
	}
	if int(a) == g.state.Area {
		q := miniPoint(r, g.state.Player)
		put(box{int(q.X) - 4, int(q.Y) - 4, 9, 9})
	}
	if a == world.Farm {
		if pos, ok := g.navView.guide.Mark.Point(&g.state); ok {
			q := miniPoint(r, pos)
			put(box{int(q.X) + 6, int(q.Y) - 16, 11, 11})
		}
	}
	label := func(p nav.Place) {
		q, ok := placeAt(p)
		if !ok {
			return
		}
		name := p.Label(g.vi)
		w := max(30, utf8.RuneCountInString(name)*7+6)
		x, y := int(q.X), int(q.Y)
		for _, b := range []box{{x + 8, y - 8, w, 16}, {x - w/2, y - 23, w, 16}, {x - w/2, y + 8, w, 16}, {x - w - 8, y - 8, w, 16}, {x + 8, y + 8, w, 16}, {x - w - 8, y + 8, w, 16}} {
			if b.x < r.x+2 || b.y < r.y+2 || b.x+b.w >= r.x+r.w-2 || b.y+b.h >= r.y+r.h-2 {
				continue
			}
			busy := false
			for _, prev := range used[:n] {
				if boxesTouch(prev, b) {
					busy = true
					break
				}
			}
			if busy {
				continue
			}
			g.navView.labelBoxes[p] = b
			shade := cream
			if p == g.navView.focus {
				shade = maize
			}
			fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), shade)
			g.fitLabel(s, float64(b.x+3), float64(b.y+1), float64(b.w-5), name, 11, ink)
			put(b)
			return
		}
	}
	label(g.navView.focus)
	for p := nav.Field; p <= nav.SouthFlowers; p++ {
		if p != g.navView.focus {
			label(p)
		}
	}
}
func navFilledDiamond(s *ebiten.Image, x, y, r float64, c rgb) {
	for yy := -int(r); yy <= int(r); yy++ {
		half := r - float64(max(yy, -yy))
		fill(s, x-half, y+float64(yy), 2*half+1, 1, c)
	}
}
