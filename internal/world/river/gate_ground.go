package river

import "image"

// GateGround registers the same open post for simulation, F8 and rendering.
// Tile is a 16x16 cell in Fences.png; DrawShift and Ground are in native
// pixels relative to the tile's usual center, not its grid reservation.
type GateGround struct {
	Tile      int
	DrawShift image.Point
	Ground    image.Rectangle
}

// A neighboring gate is another opening, not a support. This preserves
// existing corridors of adjacent gates and keeps an unjoined gate passable
// on both centerlines. T-junctions use the more strongly supported axis.
func (s *State) GateGroundAt(p Cell) GateGround {
	fence := func(dr, dc int) bool { i := s.Index(p.Add(dr, dc)); return i >= 0 && s.Objects[i].Kind == Fence }
	n, e, so, w := fence(-1, 0), fence(0, 1), fence(1, 0), fence(0, -1)
	return openGateGround(n, e, so, w)
}
func openGateGround(n, e, s, w bool) GateGround {
	count := func(a, b bool) int {
		k := 0
		if a {
			k++
		}
		if b {
			k++
		}
		return k
	}
	if count(n, s) > count(e, w) {
		if n {
			return GateGround{8, image.Pt(0, -7), image.Rect(-2, -8, 2, -2)}
		}
		return GateGround{0, image.Pt(0, 4), image.Rect(-2, 4, 2, 8)}
	}
	if w && !e {
		return GateGround{3, image.Pt(-6, 0), image.Rect(-8, 2, -4, 5)}
	}
	tile := 1
	if !e && !w && !n && !s {
		tile = 12
	}
	return GateGround{tile, image.Pt(6, 0), image.Rect(4, 2, 8, 5)}
}

// Only the dimensional front and sides are visible in these sprites; rear
// depth deliberately retains the existing authored foundation. Other kinds
// do not use this override. Changing a profile never changes grid ownership.
var facadeGround = map[Kind]image.Rectangle{
	House: image.Rect(-32, -40, 32, 6),
	Shed:  image.Rect(-32, -40, 32, 7),
	Stall: image.Rect(-21, -24, 21, 7),
}
