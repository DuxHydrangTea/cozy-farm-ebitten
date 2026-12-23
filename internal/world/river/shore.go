// Package river's shoreline is resolved in native pixels, on the same 16x16
// grid as construction. The atlas has a convex pond and a separate island
// for concave bends. Choose its authored 16px patch at each *shared vertex*,
// between four tile centers, then take the quadrant inside this water cell.
// Sampling four inside-facing 8px quadrants per tile keeps water at narrow
// tips and joins cliffs when two consecutive contour turns share one tile.
package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"image"
	"sync"
	"sync/atomic"
)

// ShoreStamp is an immutable, precomputed native sampling plan. A view can
// cache its 16x16 result by ID; a server only consults its collision rows.
type ShoreStamp struct {
	id         uint8
	atlasWidth int
	generation *shoreData
	sources    [4]image.Rectangle
	samples    [Tile * Tile]uint16 // relative offset in the configured bank crop
	blocked    [Tile]uint16
}

func (s *ShoreStamp) ID() uint8                    { return s.id }
func (s *ShoreStamp) Source(q int) image.Rectangle { return s.sources[q] }
func (s *ShoreStamp) Pixel(x, y int) image.Point {
	i := int(s.samples[y*Tile+x])
	return image.Pt(i%s.atlasWidth, i/s.atlasWidth)
}

// A generation owns both the render sampling recipes and the physics masks.
type shoreData struct {
	terrain *rivercontent.TerrainSpec
	styles  [256]ShoreStamp
}

// A stable generation token for per-session renderer caches. It does not
// escape into a save or net message, and no identity depends on filenames.
func (s *ShoreStamp) Generation() *ShoreStamp { return &s.generation.styles[0] }

func shoreStyleFor(mask uint8, data *shoreData) (s ShoreStamp) {
	b := &data.terrain.Shore
	s.generation = data
	s.atlasWidth = b.Atlas.Width
	s.id = mask
	wet := func(x, y int) bool {
		i := (y+1)*3 + x + 1
		if i == 4 {
			return true
		}
		if i > 4 {
			i--
		}
		return mask&(1<<i) != 0
	}
	for q := range 4 {
		qx, qy := q%2, q/2
		var v uint8
		for a := range 4 {
			if wet(qx-1+a%2, qy-1+a/2) {
				v |= 1 << a
			}
		}
		within := 3 - q
		corner := v
		if (v == 6 || v == 9) && b.DiagonalSaddles == "separate_water_tips" {
			corner = 1 << within
		}
		o := b.VertexOrigins[corner]
		origin := image.Pt(o[0], o[1])
		// Recover a few pixels of dry shoulder on the wet side instead of
		// placing the first brown row directly at the logical tile edge.
		// Register each shared edge from its two end states; its neighbour
		// therefore uses the exact same offset, including at tight bends.
		// At tile centers (patch endpoints) the offset is zero, keeping
		// single-cell tips wet rather than clipping off their native core.
		bit := func(i int) int { return int(v >> i & 1) }
		lerp := func(a, b, u int) int { return (15-u)*a + u*b }
		round := func(n, d int) int {
			if n < 0 {
				return -((-n + d/2) / d)
			}
			return (n + d/2) / d
		}
		lo, hi := image.Pt(b.Atlas.Width, b.Atlas.Height), image.Pt(-1, -1)
		for yy := range 8 {
			for xx := range 8 {
				u, vv := within%2*8+xx, within/2*8+yy
				// At the vertex center shift by the configured native dry lip.
				// Fade to zero at the two opposing sample centers (u/v=0,15).
				du := round(b.LipPixels*min(u, 15-u)*lerp(bit(0)-bit(1), bit(2)-bit(3), vv), 7*15)
				dv := round(b.LipPixels*min(vv, 15-vv)*lerp(bit(0)-bit(2), bit(1)-bit(3), u), 7*15)
				at := origin.Add(image.Pt(u+du, vv+dv))
				x, y := qx*8+xx, qy*8+yy
				s.samples[y*Tile+x] = uint16(at.Y*b.Atlas.Width + at.X)
				if b.Atlas.ContactRow(at.Y)&(1<<at.X) != 0 {
					s.blocked[y] |= 1 << x
				}
				lo.X = min(lo.X, at.X)
				lo.Y = min(lo.Y, at.Y)
				hi.X = max(hi.X, at.X)
				hi.Y = max(hi.Y, at.Y)
			}
		}
		s.sources[q] = image.Rectangle{Min: lo, Max: hi.Add(image.Pt(1, 1))}
	}
	return
}

func makeShoreData(spec *rivercontent.TerrainSpec) *shoreData {
	data := &shoreData{terrain: spec}
	for i := range data.styles {
		data.styles[i] = shoreStyleFor(uint8(i), data)
	}
	return data
}

var shoreCache atomic.Pointer[shoreData]
var shoreCacheMu sync.Mutex

func currentShoreData() *shoreData {
	spec := &rivercontent.Active().Terrain
	if d := shoreCache.Load(); d != nil && d.terrain == spec {
		return d
	}
	shoreCacheMu.Lock()
	defer shoreCacheMu.Unlock()
	if d := shoreCache.Load(); d != nil && d.terrain == spec {
		return d
	}
	d := makeShoreData(spec)
	shoreCache.Store(d)
	return d
}

var historicalShoreData = sync.OnceValue(func() *shoreData { return makeShoreData(rivercontent.LegacyTerrain7846710()) })

const (
	shoreDry uint16 = 256 + iota
	shoreFalls
)

var shoreCells = sync.OnceValue(func() *[Size]uint16 {
	out := new([Size]uint16)
	for i := range out {
		p := From(i)
		switch Land(p) {
		case Falls:
			out[i] = shoreFalls
		case Water:
			var mask uint16
			bit := uint16(1)
			for y := -1; y <= 1; y++ {
				for x := -1; x <= 1; x++ {
					if x == 0 && y == 0 {
						continue
					}
					n := Land(p.Add(y, x))
					if n == Water || n == Dock || n == Falls || n == Bridge && y != 0 {
						mask |= bit
					}
					bit <<= 1
				}
			}
			out[i] = mask
		default:
			out[i] = shoreDry
		}
	}
	return out
})

func shoreMask(p Cell) uint16 {
	if !p.Valid() {
		return shoreDry
	}
	return shoreCells()[p.ID()]
}

// ShoreRows returns the actual blocked cliff/water pixels. Bit x in row y is
// set iff a foot touches an impassable native pixel. A bridge/dock is a real
// crossing and stays clear; a waterfall remains completely solid.
func ShoreRows(p Cell) [Tile]uint16 {
	m := shoreMask(p)
	if m < 256 {
		return currentShoreData().styles[m].blocked
	}
	if m == shoreFalls {
		return [Tile]uint16{0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff, 0xffff}
	}
	return [Tile]uint16{}
}

// ShoreArt returns the exact, immutable sampling recipe for a water tile.
func ShoreArt(p Cell) *ShoreStamp {
	m := shoreMask(p)
	if m < 256 {
		return &currentShoreData().styles[m]
	}
	return nil
}

func ShoreInterior(p Cell) bool { return shoreMask(p) == 255 }

// Historical rows are never renormalized against the active content set.
func historicalShoreRows(p Cell) [Tile]uint16 {
	if m := shoreMask(p); m < 256 {
		return historicalShoreData().styles[m].blocked
	}
	return ShoreRows(p) // only fixed terrain classes (falls/deck/dry)
}
