package desktop

import (
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	cropHoverFont = 17
	cropHoverH    = 39
)

type cropHover struct {
	name          string
	growth, water float64
	b             box
}

func (g *riverGame) cropHoverPlot(ox, oy int) (r.Cell, r.Plot, bool) {
	if g.help || g.build || g.inv.open || g.cropPicker || g.farmPanel.open || g.mapOpen || g.saveExit.open || g.riverWaterPreviewIsWide() {
		return r.Cell{}, r.Plot{}, false
	}
	q := g.farmInspectTarget(ox, oy)
	if !q.Valid() {
		return q, r.Plot{}, false
	}
	f := g.s.Fields[q.ID()]
	return q, f, f.Planted && !f.Bare
}

func (g *riverGame) cropInkBox(q r.Cell, f r.Plot, ox, oy int) box {
	w, h := g.crop.InspectExtent(f.Crop, f.Growth)
	cx, root := q.Col*32+16-ox, q.Row*32+24-oy
	return box{cx - w*2 - 2, root - h*2 - 2, w*4 + 4, 2*h + 6}
}

func cropOverlap(a, b box) int {
	return max(0, min(a.x+a.w, b.x+b.w)-max(a.x, b.x)) * max(0, min(a.y+a.h, b.y+b.h)-max(a.y, b.y))
}

// A card normally sits just above its own plant. At screen edges, under a HUD
// strip or above adjacent tall crops, try the closest clear position first.
func (g *riverGame) placeCropHover(q r.Cell, f r.Plot, width, ox, oy int, reserved box) box {
	guide, waypoint, notice := box{}, box{}, box{}
	if g.riverGuideVisible() {
		guide = riverGuideBox
	}
	if g.mapPin.hasPin {
		waypoint = box{1050, 250, 155, 48}
	}
	if g.riverSaveToastVisible() {
		notice = riverWorldNoticeBounds(riverStackedNoticeY)
	}
	mode := box{}
	if g.fishing.selected {
		mode = fishControlInkBounds(fishFarmModeHUD)
	}
	timing, _ := g.fishingHUDBounds()
	block := [...]box{reserved, guide, waypoint, notice, {22, 100, 260, 38}, {1050, 110, 155, 134}, fishControlInkBounds(fishFarmRodHUD), mode, timing}
	px, py := int(math.Round(g.s.Player.X*2))-ox, int(math.Round(g.s.Player.Y*2))-oy
	return g.placeCropHoverBounds(q, f, width, cropHoverH, ox, oy, 94, 596, box{px - 18, py - 45, 36, 48}, false, block[:])
}

// Shared bounded search for a presentation-only card. MMO provides its own
// reserved rectangles and last-rendered actor, instead of the offline HUD.
func (g *riverGame) placeCropHoverBounds(q r.Cell, f r.Plot, width, height, ox, oy, top, bottom int, actor box, strictActor bool, block []box) box {
	const pad = 5
	tx, ty := q.Col*32-ox, q.Row*32-oy
	ink := g.cropInkBox(q, f, ox, oy)
	if tx+32 <= 0 || tx >= 1280 || ty+32 <= top || ty >= bottom || width > 1270 || height > bottom-top {
		return box{}
	}
	plant := box{min(tx, ink.x), min(ty, ink.y), 0, 0}
	plant.w = max(tx+32, ink.x+ink.w) - plant.x
	plant.h = max(ty+32, ink.y+ink.h) - plant.y
	left := max(5, min(tx+16-width/2, 1275-width))
	above, below := plant.y-pad-height, plant.y+plant.h+pad
	best, score := box{}, int(^uint(0)>>1)
	try := func(x, y int) bool {
		b := box{max(5, min(x, 1275-width)), y, width, height}
		if y < top || y+b.h > bottom || cropOverlap(b, plant) > 0 {
			return false
		}
		for _, other := range block {
			if cropOverlap(b, other) > 0 {
				return false
			}
		}
		// Query only the few cells whose art could reach this label, not the farm.
		// Keep the farmer visible too, especially when facing the row below.
		overlap := cropOverlap(b, actor)
		if strictActor && overlap > 0 {
			return false
		}
		for row := max(0, (oy+y-34)/32); row <= min(r.Rows-1, (oy+y+b.h+100)/32); row++ {
			for col := max(0, (ox+b.x-50)/32); col <= min(r.Cols-1, (ox+b.x+b.w+50)/32); col++ {
				p := r.At(row, col)
				if p == q {
					continue
				}
				if n, ok := g.s.Fields[p.ID()]; ok && n.Planted && !n.Bare {
					// Equal growth and kind share extents within this query.
					// Translate the target ink without caching across snapshots.
					other := ink
					if n.Crop == f.Crop && n.Growth == f.Growth {
						other.x += (col - q.Col) * 32
						other.y += (row - q.Row) * 32
					} else {
						other = g.cropInkBox(p, n, ox, oy)
					}
					overlap += cropOverlap(b, other)
					// Scores only increase. Ties always keep the earlier box.
					if overlap >= score {
						return false
					}
				}
			}
		}
		if overlap < score {
			best, score = b, overlap
		}
		return overlap == 0
	}
	if try(left, above) {
		return best
	}
	// A short horizontal offset keeps the label at canopy height when the
	// farmer stands just north of this plot, rather than hiding their face.
	if try(plant.x-pad-width, above) || try(plant.x+plant.w+pad, above) || try(left, below) {
		return best
	}
	middle := max(top, min(ty+16-height/2, bottom-height))
	if try(plant.x-pad-width, middle) || try(plant.x+plant.w+pad, middle) {
		return best
	}
	for _, dist := range [...]int{32, 64, 96} {
		if try(left, above-dist) || try(left, below+dist) {
			return best
		}
	}
	return best
}

func cropBarPixels(frac float64, width int) int {
	if frac <= 0 || width <= 0 {
		return 0
	}
	if frac >= 1 {
		return width
	}
	return min(width-1, max(1, int(math.Round(frac*float64(width)))))
}

func (g *riverGame) drawCropHover(dst *e.Image, ox, oy int, reserved box) {
	q, f, ok := g.cropHoverPlot(ox, oy)
	if !ok {
		return
	}
	name, timing := f.Crop.Name(), f.Timing()
	if g.riverRealClockActive() {
		timing = g.s.CropTiming(f)
		if f.Growth < 1 {
			name += " · " + g.riverRealtimeCropETA(f)
		}
	}
	width := max(62, int(math.Ceil(g.ui.measure(name, cropHoverFont)))+10)
	h := cropHover{name, timing.Fraction, f.Moist / 100, g.placeCropHover(q, f, width, ox, oy, reserved)}
	if h.b.w == 0 {
		return
	}
	x, y := float64(h.b.x), float64(h.b.y)
	// A short name sits on its own dark backing. No modal, panel or hit box.
	fill(dst, x, y, float64(width), 23, rgb{22, 40, 32, 245})
	g.ui.center(dst, x+float64(width)/2, y, h.name, cropHoverFont, farmCream)
	bar := func(dy float64, fraction float64, tint rgb) {
		fill(dst, x, y+dy, float64(width), 7, deep)
		fill(dst, x+2, y+dy+2, float64(width-4), 3, rgb{77, 88, 78, 255})
		if n := cropBarPixels(fraction, width-4); n > 0 {
			fill(dst, x+2, y+dy+2, float64(n), 3, tint)
		}
	}
	bar(24, h.growth, rgb{134, 222, 99, 255})
	bar(32, h.water, rgb{82, 190, 241, 255})
}
