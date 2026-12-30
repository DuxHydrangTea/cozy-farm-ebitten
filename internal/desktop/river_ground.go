package desktop

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"image"
	"strconv"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The road atlas is unchanged. Water is resolved by the authoritative
// shore sampler: drawing and movement cannot choose different corners.
func terrainQuarters(p r.Cell, t r.Terrain, penJoins ...map[r.Cell]bool) [4]image.Point {
	terrain := func(dc, dr int) bool {
		n := r.Land(p.Add(dr, dc))
		if n == r.Bridge {
			return t == r.Road && dc != 0
		}
		return n == t || n == r.Dock && t == r.Road
	}
	if t == r.Road && len(penJoins) != 0 && len(penJoins[0]) != 0 {
		return penRoadQuarters(terrain, func(dc, dr int) bool { return penJoins[0][p.Add(dr, dc)] })
	}
	return landground.Neighborhood(terrain)
}

// Use the same 3x5 atlas and neighbor topology as any other road. At narrow
// pen exits only, the authored concave chip can occupy the entire 8px half of
// a one-cell outlet. Crop its shoulder perpendicular to the actual connected
// lane so each concave edge still reads. Leave wider, parallel lane entrances
// on the original atlas so a rim cannot get stamped into their shared throat.
func penRoadQuarters(road, pen func(dc, dr int) bool) [4]image.Point {
	joined := func(dc, dr int) bool { return road(dc, dr) || pen(dc, dr) }
	src := landground.Neighborhood(joined)
	for i, pt := range src {
		dx, dy := i%2*2-1, i/2*2-1
		if pt.Y < 3*r.Tile || joined(dx, dy) {
			continue
		}
		if pen(0, dy) && !pen(-1, dy) && !pen(1, dy) {
			src[i].X -= dx * penRimInset
		}
		if pen(dx, 0) && !pen(dx, -1) && !pen(dx, 1) {
			src[i].Y -= dy * penRimInset
		}
	}
	return src
}

func (g *riverGame) ground(p r.Cell, x, y int, trace *riverTileSourceTrace, penJoins ...map[r.Cell]bool) {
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
		op := riverMeadowDraw(p, x, y)
		g.view.DrawImage(a["grass"], &op)
		trace.record("grass", a["grass"], false)
	case r.Water:
		if r.ShoreInterior(p) {
			draw("water", a["water"], 0, 0, false)
		} else {
			stamp := r.ShoreArt(p)
			dry, wet := g.shoreSprites(stamp, r.ShoreRows(p))
			op := riverMeadowDraw(p, x, y)
			g.view.DrawImage(dry, &op)
			blitRiver(g.view, wet, x, y, 1)
			if trace != nil {
				for q := range 4 {
					trace.note(riverTilePart{key: "bank", bounds: stamp.Source(q).Add(a["bank"].Bounds().Min)}, false)
				}
			}
		}
	case r.Road:
		src := terrainQuarters(p, t, penJoins...)
		if src == [4]image.Point{image.Pt(16, 16), image.Pt(24, 16), image.Pt(16, 24), image.Pt(24, 24)} {
			if n%9 == 0 {
				draw("spots", cutRiver(a["spots"], n/9%3*16, 0, 16, 16), 0, 0, false)
			} else {
				draw("path", a["path"], 0, 0, false)
			}
		} else {
			for i, pt := range src {
				draw("edge", cutRiver(a["edge"], pt.X, pt.Y, 8, 8), i%2*8, i/2*8, false)
			}
		}
	case r.Dock:
		q := rivercontent.Active().Terrain.Dock.DeckRows[p.Row-r.DockBounds().Min.Y/r.Tile]
		draw("dock", cutRiver(a["dock"], q[0], q[1], q[2], q[3]), 0, 0, false)
	case r.Bridge:
		draw("water", a["water"], 0, 0, false)
		draw("bridge", cutRiver(a["bridge"], 16, (p.Row-55)*16, 16, 16), 0, 0, true)
	case r.Falls:
		draw("water", a["water"], 0, 0, false)
		draw("falls", cutRiver(a["falls"], (g.frame/8%6)*48+(p.Col-173)*16, p.Row*16, 16, 16), 0, 0, true)
	}
	paved := g.drawRiverPorch(p, t, x, y, trace)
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

// Match the ordinary meadow at this exact world coordinate, even for a
// dry shoulder inside a logical water cell. Do not tint the actual water
// or brown cliff: each layer contains exclusively its original atlas texels.
func riverMeadowDraw(p r.Cell, x, y int) e.DrawImageOptions {
	shade := float32(patch(p, 11))
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.Scale(.81+.36*shade, .93+.16*shade, 1.12-.26*shade, 1)
	return op
}

// Each distinct bank is composed once per art set. Keep grass shades in
// a transparent layer so the usual coordinate-dependent tint preserves
// their native texture; the water/cliff layer receives no meadow shading.
var shoreKeys = func() (keys [256][2]string) {
	for i := range keys {
		keys[i] = [2]string{"shore:grass:" + strconv.Itoa(i), "shore:water:" + strconv.Itoa(i)}
	}
	return
}()

func (g *riverGame) shoreSprites(stamp *r.ShoreStamp, rows [r.Tile]uint16) (*e.Image, *e.Image) {
	gen := stamp.Generation()
	if g.shoreArtGeneration != gen {
		if g.shoreArtGeneration != nil {
			for _, pair := range shoreKeys {
				for _, k := range pair {
					if im := g.art[k]; im != nil {
						im.Deallocate()
						delete(g.art, k)
					}
				}
			}
		}
		g.shoreArtGeneration = gen
	}
	keys := shoreKeys[stamp.ID()]
	if dry := g.art[keys[0]]; dry != nil {
		return dry, g.art[keys[1]]
	}
	atlas := g.art["bank"]
	vertices, indices := riverShoreMesh(stamp, rows, atlas.Bounds().Min)
	for i, key := range keys {
		im := e.NewImage(r.Tile, r.Tile)
		if len(indices[i]) > 0 {
			im.DrawTriangles(vertices, indices[i], atlas, &e.DrawTrianglesOptions{Filter: e.FilterNearest})
		}
		g.art[key] = im
	}
	return g.art[keys[0]], g.art[keys[1]]
}

func riverShoreMesh(stamp *r.ShoreStamp, rows [r.Tile]uint16, origin image.Point) ([]e.Vertex, [2][]uint16) {
	vertices := make([]e.Vertex, 0, 4*r.Tile*r.Tile)
	var indices [2][]uint16
	for y := range r.Tile {
		for x := range r.Tile {
			src := stamp.Pixel(x, y).Add(origin)
			base := uint16(len(vertices))
			for j := range 4 {
				dx, dy := j%2, j/2
				vertices = append(vertices, e.Vertex{DstX: float32(x + dx), DstY: float32(y + dy), SrcX: float32(src.X + dx), SrcY: float32(src.Y + dy), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1})
			}
			layer := (rows[y] >> x) & 1
			indices[layer] = append(indices[layer], base, base+1, base+2, base+1, base+3, base+2)
		}
	}
	return vertices, indices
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
	// Decorations include an opaque blue background. A missing diagonal
	// neighbour still owns a cliff even with all four cardinal sides wet.
	if !r.ShoreInterior(p) {
		return
	}
	shallow := false
	for _, d := range [...]r.Cell{r.At(0, -1), r.At(0, 1), r.At(-1, 0), r.At(1, 0)} {
		if r.Land(p.Add(d.Row*2, d.Col*2)) != r.Water {
			shallow = true
		}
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
	home := g.s.Objects[0].Foot
	dr, dc := p.Row-home.Row, absRiver(p.Col-home.Col)
	if dr >= 1 && dr <= 2 && dc <= 3 && dc >= 2 {
		g.meadowBrush(p, "flowers", (n%3)*16, 16*(3+n/3%2), x, y, 0, 0, true)
		return
	}
	field := patch(p, 6)*.65 + patch(p, 3)*.35
	dx, dy := n/57%3*4-4, n/17%3*4-4
	wave := func(key string, phase int, flower bool) {
		g.meadowBrush(p, key, ((g.frame/13+phase)%8)*16, 0, x, y, dx, dy, flower)
	}
	switch {
	case field > .64 && n%5 < 3:
		if n%3 == 0 {
			col := int(r.Hash((p.Row/7)*67+p.Col/7) % 5)
			g.meadowBrush(p, "flowers", col*16, n/7%5*16, x, y, dx, dy, true)
		} else {
			wave("daisy", n, true)
		}
	case field > .47 && n%2 == 0:
		wave("tuft", p.Col/3, false)
	case n%4 == 0:
		wave("blades", n, false)
	case n%83 == 0:
		blitRiver(g.view, cutRiver(g.art["details"], n/83%3*16, 16, 16, 16), x, y+dy, 1)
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
	g.fieldsInView(ox, oy, 640, 360, trace)
}
func (g *riverGame) fieldsInView(ox, oy, width, height int, trace *riverTileSoilTrace) {
	if trace == nil && g.drawSoilChunks(ox, oy, width, height) {
		return
	}
	for row := max(0, oy/16); row <= min(r.Rows, (oy+height+8)/16); row++ {
		for col := max(0, ox/16); col <= min(r.Cols, (ox+width+8)/16); col++ {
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
	for row := max(0, oy/16); row <= min(r.Rows-1, (oy+height)/16); row++ {
		for col := max(0, ox/16); col <= min(r.Cols-1, (ox+width)/16); col++ {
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
