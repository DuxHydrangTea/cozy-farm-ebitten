package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

func siloDistance(a, b r.Cell) int {
	dr, dc := a.Row-b.Row, a.Col-b.Col
	if dr < 0 {
		dr = -dr
	}
	if dc < 0 {
		dc = -dc
	}
	return dr + dc
}

func (g *riverGame) siloPreviewSummary() string {
	if !g.build || g.preview.Kind != r.Silo || !g.preview.Foot.Valid() {
		return ""
	}
	door := g.preview.Door()
	pens, herd := 0, 0
	for _, o := range g.s.Objects {
		if o.Kind.Pen() && siloDistance(o.Door(), door) <= r.SiloRange {
			pens++
			herd += len(o.Herd)
		}
	}
	return fmt.Sprintf("Vùng %d ô · %d chuồng · %d con", r.SiloRange, pens, herd)
}

// Draw only boundary tiles of the Manhattan diamond, clipped to the current
// world viewport, with each visible pen door marked once. Call during a silo
// placement/move preview before props/HUD; never paint the whole map.
func (g *riverGame) drawSiloBuildCoverage(dst *e.Image, ox, oy int) {
	if !g.build || g.preview.Kind != r.Silo || !g.preview.Foot.Valid() {
		return
	}
	door := g.preview.Door()
	marker := func(c r.Cell, col rgb) {
		if !c.Valid() {
			return
		}
		x, y := float64(c.Col*32-ox), float64(c.Row*32-oy)
		if x < -32 || x >= 1280 || y < -32 || y >= 720 {
			return
		}
		fill(dst, x, y, 32, 32, rgb{col.R, col.G, col.B, 45})
		border(dst, x, y, 32, 32, 2, col)
	}
	for dy := -r.SiloRange; dy <= r.SiloRange; dy++ {
		abs := dy
		if abs < 0 {
			abs = -abs
		}
		dx := r.SiloRange - abs
		marker(door.Add(dy, dx), mint)
		if dx != 0 {
			marker(door.Add(dy, -dx), mint)
		}
	}
	marker(door, gold)
	for _, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		d := o.Door()
		col := mint
		label := "Trong vùng"
		if siloDistance(d, door) > r.SiloRange {
			col = clay
			label = "Ngoài vùng"
		}
		marker(d, col)
		x, y := float64(d.Col*32-ox), float64(d.Row*32-oy)
		if x >= 0 && x+100 <= 1280 && y >= 16 && y+32 < 720 && g.ui != nil {
			fill(dst, x, y-16, 100, 16, rgb{43, 58, 44, 216})
			g.ui.fitLabel(dst, x+4, y-15, 92, label, 13, farmCream)
		}
	}
}
