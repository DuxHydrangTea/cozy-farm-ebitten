// Package river's shoreline is resolved in native pixels, on the same 16x16
// grid as construction. The atlas has a convex pond and a separate island
// for concave bends. Choose its authored 16px patch at each *shared vertex*,
// between four tile centers, then take the quadrant inside this water cell.
// Sampling four inside-facing 8px quadrants per tile keeps water at narrow
// tips and joins cliffs when two consecutive contour turns share one tile.
package river

import (
	"image"
	"sync"
)

// ShoreStamp is an immutable, precomputed native sampling plan. A view can
// cache its 16x16 result by ID; a server only consults its collision rows.
type ShoreStamp struct {
	id      uint8
	sources [4]image.Rectangle
	samples [Tile * Tile]uint16 // y*48+x in the owner's unmodified bank atlas
	blocked [Tile]uint16
}

func (s *ShoreStamp) ID() uint8                    { return s.id }
func (s *ShoreStamp) Source(q int) image.Rectangle { return s.sources[q] }
func (s *ShoreStamp) Pixel(x, y int) image.Point {
	i := int(s.samples[y*Tile+x])
	return image.Pt(i%48, i/48)
}

// One row per native row of Water_Tile_3.png. Set bits correspond to the
// original brown cliff and blue water palette (including dark rim); the
// three grass shades remain walkable. Data only: clients and headless
// servers need no renderer or owner-supplied art to resolve movement.
// TestShoreAtlasParity checks every bit against the actual optional atlas.
var shoreAtlasRows = [...]uint64{
	0x000000000000, 0x000000000000, 0x000000000000, 0x000000000000,
	0x000000000000, 0x000000000000, 0x000000000000, 0x000000000000,
	0x000098210000, 0x0000fc730000, 0x0009ffff9000, 0x001ffffff800,
	0x001ffffff800, 0x001ffffff800, 0x003ffffffc00, 0x007ffffffe00,
	0x00ffffffff00, 0x007ffffffe00, 0x003ffffffc00, 0x003ffffffc00,
	0x003ffffffc00, 0x007ffffffe00, 0x003ffffffc00, 0x003ffffffc00,
	0x003ffffffc00, 0x003ffffffc00, 0x003ffffffc00, 0x007ffffffe00,
	0x00ffffffff00, 0x007ffffffe00, 0x007ffffffe00, 0x00ffffffff00,
	0x007ffffffe00, 0x003ffffffc00, 0x001ffffff800, 0x001ffffff800,
	0x001ffffff800, 0x0009ffff9000, 0x0000fc710000, 0x000098200000,
	0x000000000000, 0x000000000000, 0x000000000000, 0x000000000000,
	0x000000000000, 0x000000000000, 0x000000000000, 0x000000000000,
	0x0000ffffffff, 0x0000ffffffff, 0x0000ffffffff, 0x0000ffffffff,
	0x0000ffffffff, 0x0000ffffffff, 0x0000fff3cfff, 0x0000ffc183ff,
	0x0000ff0000ff, 0x0000fe00007f, 0x0000fe00007f, 0x0000fe00007f,
	0x0000fe00007f, 0x0000fc00003f, 0x0000fc00003f, 0x0000fe00007f,
	0x0000fe00007f, 0x0000fc00003f, 0x0000fc00003f, 0x0000fe00007f,
	0x0000fe00007f, 0x0000fe00007f, 0x0000fe00007f, 0x0000ff0000ff,
	0x0000ffc183ff, 0x0000fff3cfff, 0x0000ffffffff, 0x0000ffffffff,
	0x0000ffffffff, 0x0000ffffffff, 0x0000ffffffff, 0x0000ffffffff,
}

// Vertex bits: NW, NE, SW, SE in ascending bit order. Values are the origin
// of the corresponding 16x16 tile within the native bank sheet. At diagonal
// saddles retain the two disconnected convex water tips, not a water bridge.
var shoreVertex = [16]image.Point{
	0: {}, 1: {X: 32, Y: 32}, 2: {X: 0, Y: 32}, 3: {X: 16, Y: 32},
	4: {X: 32, Y: 0}, 5: {X: 32, Y: 16}, 6: {}, 7: {X: 0, Y: 48},
	8: {X: 0, Y: 0}, 9: {}, 10: {X: 0, Y: 16}, 11: {X: 16, Y: 48},
	12: {X: 16, Y: 0}, 13: {X: 0, Y: 64}, 14: {X: 16, Y: 64}, 15: {X: 16, Y: 16},
}

func shoreStyleFor(mask uint8) (s ShoreStamp) {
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
		if v == 6 || v == 9 {
			corner = 1 << within
		}
		origin := shoreVertex[corner]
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
		lo, hi := image.Pt(100, 100), image.Pt(-1, -1)
		for yy := range 8 {
			for xx := range 8 {
				u, vv := within%2*8+xx, within/2*8+yy
				// At the vertex center the shift is 4px toward the dry side.
				// Fade to zero at the two opposing sample centers (u/v=0,15).
				du := round(4*min(u, 15-u)*lerp(bit(0)-bit(1), bit(2)-bit(3), vv), 7*15)
				dv := round(4*min(vv, 15-vv)*lerp(bit(0)-bit(2), bit(1)-bit(3), u), 7*15)
				at := origin.Add(image.Pt(u+du, vv+dv))
				x, y := qx*8+xx, qy*8+yy
				s.samples[y*Tile+x] = uint16(at.Y*48 + at.X)
				if shoreAtlasRows[at.Y]&(1<<at.X) != 0 {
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

var shoreStyles = func() (out [256]ShoreStamp) {
	for mask := range out {
		out[mask] = shoreStyleFor(uint8(mask))
	}
	return
}()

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
		return shoreStyles[m].blocked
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
		return &shoreStyles[m]
	}
	return nil
}

func ShoreInterior(p Cell) bool { return shoreMask(p) == 255 }
