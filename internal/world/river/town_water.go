package river

import (
	c "cozyfarm.local/golang/content/river"
	"image"
	"sync"
	"sync/atomic"
)

type townPondMesh struct {
	reg   *c.Registry
	cells map[Cell][]ShoreFace
	edges []coastEdge
}

var cachedPond atomic.Pointer[townPondMesh]
var pondMu sync.Mutex

func activePond() *townPondMesh {
	reg := c.Active()
	if m := cachedPond.Load(); m != nil && m.reg == reg {
		return m
	}
	pondMu.Lock()
	defer pondMu.Unlock()
	if m := cachedPond.Load(); m != nil && m.reg == reg {
		return m
	}
	m := &townPondMesh{reg: reg, cells: make(map[Cell][]ShoreFace)}
	t := &reg.Town
	idx := make(edgeIndex)
	wet := func(p Cell) bool { _, ok := t.WaterMask(p.Row, p.Col); return ok }
	t.WaterBounds(func(b image.Rectangle) bool {
		for row := b.Min.Y / Tile; row < b.Max.Y/Tile; row++ {
			for col := b.Min.X / Tile; col < b.Max.X/Tile; col++ {
				p := At(row, col)
				mask, _ := t.WaterMask(row, col)
				emitBankFaces(p, mask == 255, reg.Terrain.Shore.ContactInset(), wet, func(f ShoreFace) {
					if f.N < 3 {
						return
					}
					m.cells[p] = append(m.cells[p], f)
					for i := 0; i < f.N; i++ {
						idx.add(f.Points[i], f.Points[(i+1)%f.N])
					}
				})
			}
		}
		return true
	})
	idx.finish(func(a, b image.Point) {
		m.edges = append(m.edges, coastEdge{a: a, b: b, bounds: image.Rect(min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X)+1, max(a.Y, b.Y)+1)})
	})
	cachedPond.Store(m)
	return m
}
func TownShoreArt(p Cell) (*ShoreStamp, [Tile]uint16) {
	m, ok := c.Active().Town.WaterMask(p.Row, p.Col)
	if !ok {
		return nil, [Tile]uint16{}
	}
	s := &currentShoreData().styles[m]
	return s, s.blocked
}
func TownShoreFaces(p Cell, fn func(ShoreFace) bool) {
	for _, f := range activePond().cells[p] {
		if !fn(f) {
			return
		}
	}
}
func TownShoreSegments(view image.Rectangle, fn func(image.Point, image.Point) bool) {
	for _, e := range activePond().edges {
		if e.bounds.Overlaps(view) && !fn(e.a, e.b) {
			return
		}
	}
}
func townWaterBlocks(l, t, rr, bb float64) bool {
	if len(c.Active().Town.WaterPatches) == 0 {
		return false
	}
	m := activePond()
	for row := int(t) / Tile; row <= int(bb)/Tile; row++ {
		for col := int(l) / Tile; col <= int(rr)/Tile; col++ {
			for _, f := range m.cells[At(row, col)] {
				if f.overlap(l, t, rr, bb) {
					return true
				}
			}
		}
	}
	return false
}
