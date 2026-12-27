package desktop

import (
	"image"
	"image/color"
	"image/draw"

	"cozyfarm.local/golang/internal/landground"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverPenRimMasks    = 6561  // Three states for each of eight neighbors.
	riverPenWideMasks   = 65536 // A fourth state marks a constrained port.
	riverPenRimVariants = 4     // Plain path and the three native path decorations.
	riverPenRimCols     = 64
)

var riverPenRimNeighbors = [...]image.Point{
	{X: -1, Y: -1}, {Y: -1}, {X: 1, Y: -1}, {X: -1},
	{X: 1}, {X: -1, Y: 1}, {Y: 1}, {X: 1, Y: 1},
}

type riverPenRimAtlas struct {
	grass, soil, edgeShade *e.Image
}

// Statically enumerate topology, independently of state/save and local art.
// Dedup all masks with identical authored pieces. The selector is immutable
// throughout play and also used during clean image export.
var riverPenRimTopology = buildRiverPenRimTopology()

type riverPenRimLookup struct {
	narrow [riverPenRimMasks]uint16
	wide   [riverPenWideMasks]uint16
	rims   [][8]penDirtRimPart
}

func buildRiverPenRimTopology() riverPenRimLookup {
	var topo riverPenRimLookup
	unique := make(map[[8]penDirtRimPart]uint16)
	for mode, lookup := range [...][]uint16{topo.narrow[:], topo.wide[:]} {
		for mask := range lookup {
			var cells [3][3]int
			m, radix := mask, 3+mode
			for _, p := range riverPenRimNeighbors {
				cells[p.Y+1][p.X+1] = m % radix
				m /= radix
			}
			cells[1][1] = 1
			joined := func(x, y int) bool { c := cells[y+1][x+1]; return c == 1 || c == 3 }
			grass := func(x, y int) bool { return cells[y+1][x+1] == 2 }
			narrow := func(x, y int) bool { return cells[y+1][x+1] == 3 }
			parts := riverPenRimParts(joined, grass, narrow, mode == 1)
			id, ok := unique[parts]
			if !ok {
				id = uint16(len(topo.rims))
				topo.rims = append(topo.rims, parts)
				unique[parts] = id
			}
			lookup[mask] = id
		}
	}
	return topo
}

func riverPenRimParts(joined, grass, narrow func(x, y int) bool, wide bool) [8]penDirtRimPart {
	if !wide {
		parts, _ := penDirtRim(joined, grass)
		return parts
	}
	// A widened path has room for the full Grass_Tiles_3 shoulders. Only
	// a genuine adjoining constrained lane uses the main-road port inset.
	// Ordinary full-soil quarters use the native core or spot texture.
	var parts [8]penDirtRimPart
	terrain := func(dx, dy int) bool { return joined(dx, dy) || !grass(dx, dy) }
	q := landground.Neighborhood(terrain)
	if narrow != nil {
		q = penRoadQuarters(terrain, narrow)
	}
	n := 0
	for i, pt := range q {
		x, y := i%2*8, i/2*8
		if pt == image.Pt(16+x, 16+y) {
			continue
		}
		parts[n] = penDirtRimPart{
			Source: image.Rect(pt.X, pt.Y, pt.X+8, pt.Y+8),
			Dest:   image.Rect(x, y, x+8, y+8),
		}
		n++
	}
	return parts
}

func riverPenRimMask(joined, grass, narrow func(x, y int) bool, wide bool) int {
	mask, trit, radix := 0, 1, 3
	if wide {
		radix = 4
	}
	for _, p := range riverPenRimNeighbors {
		if joined(p.X, p.Y) {
			if wide && narrow != nil && narrow(p.X, p.Y) {
				mask += 3 * trit
			} else {
				mask += trit
			}
		} else if grass(p.X, p.Y) {
			mask += 2 * trit
		}
		trit *= radix
	}
	return mask
}

type riverPenRimCrop struct {
	image  image.Image
	bounds image.Rectangle
}

type riverPenRimSources struct {
	edge, path, spots riverPenRimCrop
}

func (s *riverPenRimSources) remember(key string, im image.Image, crop image.Rectangle) {
	v := riverPenRimCrop{image: im, bounds: crop}
	switch key {
	case "edge":
		s.edge = v
	case "path":
		s.path = v
	case "spots":
		s.spots = v
	}
}

func (v riverPenRimCrop) hasExtent(w, h int) bool {
	return v.image != nil && v.bounds.Dx() >= w && v.bounds.Dy() >= h && v.bounds.In(v.image.Bounds())
}

func riverPenGrassShade(c color.NRGBA) bool {
	if c.A != 255 {
		return false
	}
	// Authored Grass_Tiles_3 tones, including (124,150,60) which exactly
	// matches Grass_3_Middle. Keep dirt and the brown contour unchanged.
	switch uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B) {
	case 0x7c963c, 0x637731, 0x353e1e:
		return true
	}
	return false
}

func riverPenRimOrigin(tile, variant int) image.Point {
	n := riverPenRimVariants*tile + variant
	return image.Pt(n%riverPenRimCols*r.Tile, n/riverPenRimCols*r.Tile)
}

// Compose paths once on CPU from the native art, just like baking an
// autotile. The two output layers contain disjoint native pixels. Only grass
// is tinted at presentation time, with the exact local meadow transform.
// No Path_Middle or contour is stamped on top of another live draw.
func composeRiverPenRimAtlas(s riverPenRimSources) (grass, soil *image.NRGBA) {
	if !s.edge.hasExtent(48, 80) || !s.path.hasExtent(16, 16) || !s.spots.hasExtent(48, 16) {
		return nil, nil
	}
	bounds := image.Rect(0, 0, riverPenRimCols*r.Tile, (riverPenRimOrigin(len(riverPenRimTopology.rims)-1, riverPenRimVariants-1).Y + r.Tile))
	grass, soil = image.NewNRGBA(bounds), image.NewNRGBA(bounds)
	tile := image.NewNRGBA(image.Rect(0, 0, r.Tile, r.Tile))
	haveGrass, haveSoil := false, false
	for id, parts := range riverPenRimTopology.rims {
		for varID := range riverPenRimVariants {
			base := s.path
			if varID > 0 {
				base = s.spots
				base.bounds.Min.X += (varID - 1) * r.Tile
			}
			draw.Draw(tile, tile.Bounds(), base.image, base.bounds.Min, draw.Src)
			for _, part := range parts {
				if !part.Dest.Empty() {
					draw.Draw(tile, part.Dest, s.edge.image, s.edge.bounds.Min.Add(part.Source.Min), draw.Over)
				}
			}
			at := riverPenRimOrigin(id, varID)
			for y := range r.Tile {
				for x := range r.Tile {
					c := tile.NRGBAAt(x, y)
					switch {
					case c.A == 0:
					case riverPenGrassShade(c):
						grass.SetNRGBA(at.X+x, at.Y+y, c)
						haveGrass = true
					default:
						soil.SetNRGBA(at.X+x, at.Y+y, c)
						haveSoil = true
					}
				}
			}
		}
	}
	// Slim/synthetic or incompatible custom art stays on the legacy draw.
	if !haveGrass || !haveSoil {
		return nil, nil
	}
	return grass, soil
}

func (g *riverGame) loadRiverPenRimAtlas(src riverPenRimSources) {
	if g.penRimAtlas.grass != nil {
		g.penRimAtlas.grass.Deallocate()
		g.penRimAtlas.soil.Deallocate()
		if g.penRimAtlas.edgeShade != nil {
			g.penRimAtlas.edgeShade.Deallocate()
		}
	}
	g.penRimAtlas = riverPenRimAtlas{}
	grass, soil := composeRiverPenRimAtlas(src)
	if grass != nil {
		g.penRimAtlas = riverPenRimAtlas{grass: e.NewImageFromImage(grass), soil: e.NewImageFromImage(soil), edgeShade: e.NewImageFromImage(riverPenPortShade(src.edge))}
	}
}

func (g *riverGame) drawComposedPenDirtCell(p r.Cell, x, y, mask, variant int, wide bool) {
	a := g.penRimAtlas
	var id int
	if wide {
		id = int(riverPenRimTopology.wide[mask])
	} else {
		id = int(riverPenRimTopology.narrow[mask])
	}
	at := riverPenRimOrigin(id, variant)
	if id != 0 {
		// id 0 is the full soil tile: no grass pass is needed.
		op := riverMeadowDraw(p, x, y)
		g.view.DrawImage(cutRiver(a.grass, at.X, at.Y, r.Tile, r.Tile), &op)
	}
	blitRiver(g.view, cutRiver(a.soil, at.X, at.Y, r.Tile, r.Tile), x, y, 1)
}

// The full authored shade extends six pixels beyond the shifted narrow port.
// Preserve its dark grass pixels only, never brown contour or road fill.
func riverPenPortShade(src riverPenRimCrop) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, 48, 80))
	for y := range 80 {
		for x := range 48 {
			c := color.NRGBAModel.Convert(src.image.At(src.bounds.Min.X+x, src.bounds.Min.Y+y)).(color.NRGBA)
			if riverPenGrassShade(c) && c != (color.NRGBA{R: 124, G: 150, B: 60, A: 255}) {
				out.SetNRGBA(x, y, c)
			}
		}
	}
	return out
}

type riverPenPortShadePart struct {
	Source, Dest image.Rectangle
	Neighbor     image.Point
}

// Translate the uncut original quarter to the same coordinates as the
// inset core, then retain only its exterior pieces. All output source
// rectangles remain within the licensed atlas and no soil escapes a lane.
func riverPenPortShadeParts(joined, grass func(dc, dr int) bool) ([16]riverPenPortShadePart, int) {
	exposed := func(dc, dr int) bool { return !joined(dc, dr) && grass(dc, dr) }
	quarters := landground.Neighborhood(func(dc, dr int) bool { return !exposed(dc, dr) })
	var out [16]riverPenPortShadePart
	count := 0
	for i, src := range quarters {
		dx, dy := i%2*2-1, i/2*2-1
		ix, iy := 0, 0
		if exposed(dx, 0) {
			ix = -dx * penRimInset
		}
		if exposed(0, dy) {
			iy = -dy * penRimInset
		}
		if ix == 0 && iy == 0 {
			continue
		}
		dest := image.Rect(i%2*8-ix, i/2*8-iy, i%2*8-ix+8, i/2*8-iy+8)
		for _, n := range riverPenRimNeighbors {
			if !exposed(n.X, n.Y) {
				continue
			}
			b := image.Rect(n.X*r.Tile, n.Y*r.Tile, (n.X+1)*r.Tile, (n.Y+1)*r.Tile)
			if q := dest.Intersect(b); !q.Empty() {
				out[count] = riverPenPortShadePart{Source: q.Sub(dest.Min).Add(src), Dest: q, Neighbor: n}
				count++
			}
		}
	}
	return out, count
}

func (g *riverGame) drawRiverPenPortShade(p r.Cell, x, y int, joined, grass func(dc, dr int) bool) {
	a := g.penRimAtlas.edgeShade
	if a == nil {
		return
	}
	parts, n := riverPenPortShadeParts(joined, grass)
	for _, part := range parts[:n] {
		q := p.Add(part.Neighbor.Y, part.Neighbor.X)
		// Preserve field, water, road and object occupancy. The only operation
		// on eligible grass is an authored dark grass pixel below world sprites.
		if !q.Valid() || r.Land(q) != r.Grass {
			continue
		}
		if _, ok := g.s.Fields[q.ID()]; ok {
			continue
		}
		op := riverMeadowDraw(q, x+part.Dest.Min.X, y+part.Dest.Min.Y)
		g.view.DrawImage(cutRiver(a, part.Source.Min.X, part.Source.Min.Y, part.Source.Dx(), part.Source.Dy()), &op)
	}
}
