package desktop

import e "github.com/hajimehoshi/ebiten/v2"

// Mark the actual affected crop cell, not the whole one-cell buffer. Inset
// brackets remain distinct from both the red footprint and the door frame.
func drawRiverBlockedPlot(dst *e.Image, x, y float64) {
	x, y = x+3, y+3
	for _, p := range [4][2]float64{{0, 0}, {18, 0}, {0, 18}, {18, 18}} {
		left, top := x+p[0], y+p[1]
		dx, dy := 0.0, 0.0
		if p[0] != 0 {
			dx = 6
		}
		if p[1] != 0 {
			dy = 6
		}
		fill(dst, left, top+dy, 8, 2, rgb{65, 35, 28, 255})
		fill(dst, left+dx, top, 2, 8, rgb{65, 35, 28, 255})
		fill(dst, left+1, top+dy, 6, 1, maize)
		fill(dst, left+dx, top+1, 1, 6, maize)
	}
}
