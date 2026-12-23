package desktop

import (
	"image"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Pick all four quadrants through the same 8-neighbour autotiler as classic
// roads. Endpoints under bridges are continuous along the appropriate axis.
func terrainQuarters(p r.Cell, t r.Terrain) [4]image.Point {
	return landground.Neighborhood(func(dc, dr int) bool {
		n := r.Land(p.Add(dr, dc))
		if n == r.Bridge {
			return t == r.Road && dc != 0 || t == r.Water && dr != 0
		}
		return n == r.Dock && t == r.Road || n == t || t == r.Water && (n == r.Dock || n == r.Falls)
	})
}
func (g *riverGame) ground(p r.Cell, x, y int, trace *riverTileSourceTrace) {
	a := g.art
	n := int(r.Hash(p.ID()))
	draw := func(key string, src *e.Image, dx, dy int, overlay bool) {
		blitRiver(g.view, src, x+dx, y+dy, 1)
		trace.record(key, src, overlay)
	}
	t := r.Land(p)
	switch t {
	case r.Grass:
		// Large areas of cool shade alternate with warm clearings. Sample the
		// same value noise at every zoom, with no changes to the underlying PNG.
		shade := float32(patch(p, 11))
		var op e.DrawImageOptions
		op.Filter = e.FilterNearest
		op.GeoM.Translate(float64(x), float64(y))
		op.ColorScale.Scale(.81+.36*shade, .93+.16*shade, 1.12-.26*shade, 1)
		g.view.DrawImage(a["grass"], &op)
		trace.record("grass", a["grass"], false)
	case r.Road, r.Water:
		key := "edge"
		if t == r.Water {
			key = "bank"
		}
		src := terrainQuarters(p, t)
		if src[0] == image.Pt(16, 16) && src[1] == image.Pt(24, 16) && src[2] == image.Pt(16, 24) && src[3] == image.Pt(24, 24) {
			if t == r.Water {
				draw("water", a["water"], 0, 0, false)
			} else if n%9 == 0 {
				draw("spots", cutRiver(a["spots"], n/9%3*16, 0, 16, 16), 0, 0, false)
			} else {
				draw("path", a["path"], 0, 0, false)
			}
		} else {
			for i, pt := range src {
				draw(key, cutRiver(a[key], pt.X, pt.Y, 8, 8), i%2*8, i/2*8, false)
			}
		}
	case r.Dock:
		draw("dock", cutRiver(a["dock"], 48, (p.Row-94)*16, 16, 16), 0, 0, false)
	case r.Bridge:
		draw("water", a["water"], 0, 0, false)
		draw("bridge", cutRiver(a["bridge"], 16, (p.Row-55)*16, 16, 16), 0, 0, true)
	case r.Falls:
		draw("water", a["water"], 0, 0, false)
		draw("falls", cutRiver(a["falls"], (g.frame/8%6)*48+(p.Col-173)*16, p.Row*16, 16, 16), 0, 0, true)
	}
	// Paving forms a short doorstep, with the width driven by the building.
	paved := false
	for _, o := range g.s.Objects[:2] {
		if p.Row == o.Door().Row && absRiver(p.Col-o.Foot.Col) <= 1 && g.s.Index(p) < 0 && t <= r.Road {
			paved = true
			draw("paving", cutRiver(a["paving"], p.Col%2*16, p.Row%2*16, 16, 16), 0, 0, true)
		}
	}
	if _, ok := g.s.Fields[p.ID()]; ok {
		return
	}
	if t == r.Water {
		g.waterDetail(p, x, y, n, trace)
		return
	}
	if paved || t != r.Grass || g.s.Index(p) >= 0 {
		return
	}
	g.meadowDetail(p, x, y, n)
}

// Value noise is stable across camera movement and save/reopen.
func patch(p r.Cell, span int) float64 {
	c, row := p.Col/span, p.Row/span
	v := func(x, y int) float64 { return float64(r.Hash((row+y)*r.Cols+c+x+71411)%1024) / 1024 }
	u, w := float64(p.Col%span)/float64(span), float64(p.Row%span)/float64(span)
	return (v(0, 0)*(1-u)+v(1, 0)*u)*(1-w) + (v(0, 1)*(1-u)+v(1, 1)*u)*w
}
func (g *riverGame) wave(key string, x, y, phase int) (*e.Image, int) {
	frame := (g.frame/13 + phase) % 8
	src := cutRiver(g.art[key], frame*16, 0, 16, 16)
	blitRiver(g.view, src, x, y, 1)
	return src, frame
}
func (g *riverGame) waterDetail(p r.Cell, x, y, n int, trace *riverTileSourceTrace) {
	// Keep the boat, waterfall and bridge landing clear.
	if p.Row >= 92 && p.Row <= 97 && p.Col >= 142 && p.Col <= 151 || p.Row < 6 || p.Row >= 54 && p.Row <= 58 {
		return
	}
	edge := false
	shallow := false
	for _, d := range [...]r.Cell{r.At(0, -1), r.At(0, 1), r.At(-1, 0), r.At(1, 0)} {
		if r.Land(p.Add(d.Row, d.Col)) != r.Water {
			edge = true
		}
		if r.Land(p.Add(d.Row*2, d.Col*2)) != r.Water {
			shallow = true
		}
	}
	if edge {
		return
	}
	switch {
	case shallow && n%7 == 0:
		g.wave("reed", x, y, n)
	case shallow && n%17 == 0:
		const key = "shoal"
		src, frame := g.wave(key, x, y, n)
		if trace != nil {
			trace.rock = riverTileRockTrace{
				part:  riverTilePart{key: key, bounds: src.Bounds()},
				water: true, frame: frame,
			}
		}
	case p.Row > 80 && patch(p, 4) > .57 && n%9 == 0:
		key := "lily"
		if n%27 == 0 {
			key = "lotus"
		}
		g.wave(key, x, y, n)
	case n%12 == 1:
		g.wave("ripples", x, y, n)
	case n%15 == 3:
		blitRiver(g.view, cutRiver(g.art["pebbles"], n/15%3*16, 0, 16, 16), x, y, 1)
	}
}
func (g *riverGame) meadowDetail(p r.Cell, x, y, n int) {
	// Flower borders follow the buildings, not the old address after a move.
	home := g.s.Objects[0].Foot
	dr, dc := p.Row-home.Row, absRiver(p.Col-home.Col)
	if dr >= 1 && dr <= 2 && dc <= 3 && dc >= 2 {
		blitRiver(g.view, cutRiver(g.art["flowers"], (n%3)*16, 16*(3+n/3%2), 16, 16), x, y, 1)
		return
	}
	field := patch(p, 6)*.65 + patch(p, 3)*.35
	offset := n/57%3*4 - 4
	y += n/17%3*4 - 4
	switch {
	case field > .64 && n%5 < 3:
		if n%3 == 0 {
			col := int(r.Hash((p.Row/7)*67+p.Col/7) % 5)
			blitRiver(g.view, cutRiver(g.art["flowers"], col*16, n/7%5*16, 16, 16), x+offset, y, 1)
		} else {
			g.wave("daisy", x+offset, y, n)
		}
	case field > .47 && n%2 == 0:
		g.wave("tuft", x+offset, y, p.Col/3)
	case n%4 == 0:
		g.wave("blades", x+offset, y, n)
	case n%83 == 0:
		blitRiver(g.view, cutRiver(g.art["details"], n/83%3*16, 16, 16, 16), x, y, 1)
	}
}

func (g *riverGame) plotLayer(p r.Cell, x, y int, key string, trace *riverTileSoilLayer) {
	joined := func(dc, dr int) bool {
		q := p.Add(dr, dc)
		if !q.Valid() {
			return false
		}
		f, ok := g.s.Fields[q.ID()]
		return ok && !f.Bare && (key == "dry" || f.Moist > 0)
	}
	for i, pt := range landground.Farmland(joined) {
		src := cutRiver(g.art[key], pt.X, pt.Y, 8, 8)
		blitRiver(g.view, src, x+i%2*8, y+i/2*8, 1)
		if trace != nil {
			trace.key = key
			trace.parts[i] = src.Bounds()
		}
	}
}

func (g *riverGame) fields(ox, oy int, trace *riverTileSoilTrace) {
	for row := oy / 16; row <= (oy+360+8)/16; row++ {
		for col := ox / 16; col <= (ox+640+8)/16; col++ {
			mask := 0
			for i := 0; i < 4; i++ {
				p := r.At(row-1+i/2, col-1+i%2)
				if p.Valid() {
					if _, ok := g.s.Fields[p.ID()]; ok {
						mask |= 1 << i
					}
				}
			}
			if mask == 0 {
				continue
			}
			for i, pt := range landground.SoilVertex(mask) {
				blitRiver(g.view, cutRiver(g.art["dirt"], pt.X, pt.Y, 8, 8), col*16-ox-8+i%2*8, row*16-oy-8+i/2*8, 1)
			}
		}
	}
	for row := oy / 16; row <= min(r.Rows-1, (oy+360)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+640)/16); col++ {
			p := r.At(row, col)
			f, ok := g.s.Fields[p.ID()]
			if !ok || f.Bare {
				continue
			}
			x, y := col*16-ox, row*16-oy
			var dry, wet *riverTileSoilLayer
			if trace != nil && p == g.aim {
				dry, wet = &trace.dry, &trace.wet
			}
			g.plotLayer(p, x, y, "dry", dry)
			if f.Moist > 0 {
				g.plotLayer(p, x, y, "wet", wet)
			}

		}
	}
}
