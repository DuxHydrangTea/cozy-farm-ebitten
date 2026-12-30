package desktop

import (
	"cmp"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
)

// Crops already arrive in ascending world-foot order (row then column),
// and always precede other queued sprites on equal feet. Preserve that
// stable ordering while avoiding a closure allocation per planted tile.
type riverFarmCropLayer struct {
	cell r.Cell
	plot r.Plot // snapshot at enqueue, same as the former closure capture
}

func (c riverFarmCropLayer) foot() int { return c.cell.Row*16 + 12 }

type riverFarmDepthLayer struct {
	foot   int
	draw   func()
	object int // index + 1; zero means callback
	alpha  float32
}

// Bound retained callback/index storage; full export bypasses it.
const riverFarmDepthScratchMax = 2048

// Maximum number of examined cells for an ordinary 640x360 draw,
// including the existing horizontal and lower crop overdraw margins.
const riverFarmCropScratchMax = ((640+64)/16 + 2) * ((360+64)/16 + 2)

// Crop entry contains values only; there is no retained world/map reference.
// Export and any unusual viewport dimensions bypass this reusable scratch.
func collectRiverFarmCrops(dst []riverFarmCropLayer, fields map[int]r.Plot, ox, oy, width, height int) []riverFarmCropLayer {
	for row := max(0, oy/16); row <= min(r.Rows-1, (oy+height+64)/16); row++ {
		for col := max(0, (ox-32)/16); col <= min(r.Cols-1, (ox+width+32)/16); col++ {
			p := r.At(row, col)
			f := fields[p.ID()]
			if f.Bare || !f.Planted {
				continue
			}
			dst = append(dst, riverFarmCropLayer{p, f})
		}
	}
	return dst
}

// The other layers keep the original stable sort, including their enqueue
// order at equal feet. Crop rows are merged before equal noncrop depths,
// exactly as the single original stable sort with all crops enqueued first.
func drawRiverFarmDepth(crops []riverFarmCropLayer, layers []riverFarmDepthLayer, drawCrop func(riverFarmCropLayer)) {
	drawRiverFarmDepthObjects(crops, layers, drawCrop, nil)
}

func drawRiverFarmDepthObjects(crops []riverFarmCropLayer, layers []riverFarmDepthLayer, drawCrop func(riverFarmCropLayer), drawObject func(int, float32)) {
	slices.SortStableFunc(layers, func(a, b riverFarmDepthLayer) int { return cmp.Compare(a.foot, b.foot) })
	next := 0
	for _, z := range layers {
		for next < len(crops) && crops[next].foot() <= z.foot {
			drawCrop(crops[next])
			next++
		}
		if z.object != 0 {
			drawObject(z.object-1, z.alpha)
		} else {
			z.draw()
		}
	}
	for ; next < len(crops); next++ {
		drawCrop(crops[next])
	}
}

func (g *riverGame) drawFarmCropLayer(c riverFarmCropLayer, ox, oy int, export bool) {
	p, f := c.cell, c.plot
	row, col := p.Row, p.Col
	x, y := float64(col*16-ox+8), float64(row*16-oy+8)
	height, lean := g.cropPose(p)
	if export {
		height, lean = 1, 0
	}
	brush := g.cropBrush(p, f)
	treeTip := 0.
	treePin := 0
	if g.wind.active() {
		w := g.wind.cfg.Young
		if f.Growth >= .5 {
			w = g.wind.cfg.Mature
		}
		woody := f.Crop.Orchard() && f.Growth >= .5
		if woody {
			w = g.wind.cfg.Tree
		}
		air := g.wind.strength(w, col*16+8, row*16+12)
		if woody {
			treeTip, treePin = air, w.Still
		} else {
			brush = max(-4., min(4., brush+air))
		}
	}
	lean += g.crop.BrushLean(f.Crop, f.Growth, brush)
	if !g.crop.DrawCanopyPose(g.view, f.Crop, f.Growth, f.Growth >= 1, x, y, 1, height, lean, treeTip, treePin) {
		// If the owner's optional sheet is absent, leave a visible plant marker.
		if height <= 0 {
			return
		}
		h := (2 + 6*f.Growth) * height
		fill(g.view, x-1, y+4-h, 2, h, mint)
		if f.Growth >= 1 {
			fill(g.view, x-3, y+2-h, 6, 3, gold)
		}
	}
}
