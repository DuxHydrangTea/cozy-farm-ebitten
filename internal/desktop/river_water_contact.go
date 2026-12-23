package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
)

// Small per-game set of immutable 16px stamps; lazily built on F8 only.
// Include neighbor fringe bits so tile joins have no internal debug seam.
type shoreStamp struct {
	rows                     [r.Tile]uint16
	north, south, west, east uint16
}

func shoreStampFor(p r.Cell) (s shoreStamp) {
	get := func(q r.Cell) [r.Tile]uint16 {
		if !q.Valid() {
			return [r.Tile]uint16{}
		}
		return r.ShoreRows(q)
	}
	s.rows = get(p)
	s.north = get(p.Add(-1, 0))[r.Tile-1]
	s.south = get(p.Add(1, 0))[0]
	l, rr := get(p.Add(0, -1)), get(p.Add(0, 1))
	for i := range r.Tile {
		s.west |= (l[i] >> (r.Tile - 1)) << i
		s.east |= (rr[i] & 1) << i
	}
	return s
}

func (s shoreStamp) inks(y int) (wash, edge uint16) {
	bits := s.rows[y]
	above, below := s.north, s.south
	if y > 0 {
		above = s.rows[y-1]
	}
	if y < r.Tile-1 {
		below = s.rows[y+1]
	}
	left := bits<<1 | (s.west>>y)&1
	right := bits>>1 | ((s.east>>y)&1)<<(r.Tile-1)
	edge = bits &^ (above & below & left & right)
	return bits &^ edge, edge
}

func (g *riverGame) drawRiverShoreCollision(dst *e.Image, p r.Cell, x, y float64) {
	s := shoreStampFor(p)
	if s.rows == ([r.Tile]uint16{}) {
		return
	}
	if g.shoreDebugStamps == nil {
		g.shoreDebugStamps = make(map[shoreStamp]*e.Image)
	}
	im := g.shoreDebugStamps[s]
	if im == nil {
		pix := image.NewRGBA(image.Rect(0, 0, r.Tile, r.Tile))
		for row := range r.Tile {
			wash, edge := s.inks(row)
			for col := range r.Tile {
				bit := uint16(1) << col
				if edge&bit != 0 {
					pix.SetRGBA(col, row, color.RGBA(collisionWaterInk))
				} else if wash&bit != 0 {
					pix.SetRGBA(col, row, color.RGBA{R: 7, G: 25, B: 42, A: 48})
				}
			}
		}
		im = e.NewImageFromImage(pix)
		g.shoreDebugStamps[s] = im
	}
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Scale(2, 2)
	op.GeoM.Translate(x, y)
	dst.DrawImage(im, &op)
}
