package river

import (
	"cozyfarm.local/golang/internal/world"
	"image"
	"math"
)

// CollisionRects yields physical ground-space rectangles, not construction
// reservations or sprite bounds. Max is exclusive, in native world pixels.
func (s *State) CollisionRects(index int, yield func(image.Rectangle) bool) {
	o := s.Objects[index]
	if !o.Solid() {
		return
	}
	p := o.Anchor()
	x, y := int(p.X), int(p.Y)
	box := func(l, t, rr, b int) bool { return yield(image.Rect(x+l, y+t, x+rr, y+b)) }
	switch o.Kind {
	case Barn, Coop:
		// Pen art uses centered posts. The near rail skips the central cell;
		// its adjacent posts do not extend a bar across that opening.
		half := (Catalog[o.Kind].Width / 2) * Tile
		back := -(Catalog[o.Kind].Depth - 1) * Tile
		if !box(-half-2, back-2, half+2, back+2) ||
			!box(-half-2, back+2, -half+2, 2) || !box(half-2, back+2, half+2, 2) ||
			!box(-half+2, -2, -Tile+2, 2) || !box(Tile-2, -2, half-2, 2) {
			return
		}
		// The shelter artwork is drawn 64px above the front rail. Ignore
		// the roof; use the opaque wall base (96px barn / 48px coop).
		if o.Kind == Barn {
			box(-48, -83, 48, -58)
		} else {
			box(-24, -75, 24, -61)
		}
	case Fence:
		joined := func(row, col int) bool {
			i := s.Index(o.Foot.Add(row, col))
			return i >= 0 && (s.Objects[i].Kind == Fence || s.Objects[i].Kind == Gate)
		}
		// Post / beams match the four central pixels in the fence atlas.
		l, rr, t, b := -2, 2, -2, 4
		if joined(0, -1) {
			l = -8
		}
		if joined(0, 1) {
			rr = 8
		}
		if joined(-1, 0) {
			t = -8
		}
		if joined(1, 0) {
			b = 8
		}
		if (l < -2 || rr > 2) && !box(l, -2, rr, 2) {
			return
		}
		box(-2, t, 2, b)
	case Oak:
		box(-5, 0, 4, 6)
	case Birch, Spruce:
		box(-4, 0, 3, 6)
	case Lamp:
		box(-4, 2, 5, 7)
	case Sign, Scarecrow:
		box(-2, 1, 3, 7)
	case Planter, Barrel:
		box(-5, 0, 6, 7)
	case Bench:
		box(-21, -5, 6, 2) // sprite is centered eight pixels left of Anchor
	case Rock:
		box(-6, -2, 6, 6)
	case Hay:
		box(-7, -3, 7, 7)
	default:
		sp := Catalog[o.Kind]
		c := o.Foot.Col - sp.Width/2
		r := o.Foot.Row - sp.Depth + 1
		yield(image.Rect(c*Tile, r*Tile, (c+sp.Width)*Tile, (r+sp.Depth)*Tile))
	}
}

const playerHalf = 5

// contactsFree checks the swept feet along one axis, including narrow posts
// wholly between the four debug corners. Exact contact at a max-exclusive
// shape edge is legal; the leading max edge of the player counts as a probe.
func (s *State) contactsFree(a, b world.Vec) bool {
	l, rr := min(a.X, b.X)-playerHalf, max(a.X, b.X)+playerHalf
	t, bb := min(a.Y, b.Y)-playerHalf, max(a.Y, b.Y)+playerHalf
	if !(l >= 0 && t >= 0 && rr < Cols*Tile && bb < Rows*Tile) {
		return false
	}
	c0, c1, r0, r1 := int(l)/Tile, int(rr)/Tile, int(t)/Tile, int(bb)/Tile
	// Shifted props may reach the tile to their right or below. All physical
	// shapes otherwise stay within the reserved cells (or cover a subset).
	for row := max(0, r0-1); row <= r1; row++ {
		last := -1
		for col := max(0, c0-1); col <= c1; col++ {
			p := At(row, col)
			if row >= r0 && col >= c0 {
				land := Land(p)
				if land == Water || land == Falls {
					return false
				}
			}
			i := s.grid[p.ID()] - 1
			if i < 0 || i == last {
				continue
			}
			last = i
			hit := false
			s.CollisionRects(i, func(s image.Rectangle) bool {
				hit = l < float64(s.Max.X) && rr >= float64(s.Min.X) && t < float64(s.Max.Y) && bb >= float64(s.Min.Y)
				return !hit
			})
			if hit {
				return false
			}
		}
	}
	return true
}

// A translated prop can occupy the center of an otherwise unreserved door
// cell in a legacy save. Keep its art and placement intact and let routing
// end at a usable point within that SAME cell, still within interaction range.
func (s *State) doorApproach(p Cell) world.Vec {
	v := p.Center()
	if !p.Valid() || s.Index(p) >= 0 || s.Fits(v) {
		return v
	}
	shifted := false
	for _, d := range [...]Cell{{0, -1}, {-1, 0}, {-1, -1}} {
		if i := s.Index(p.Add(d.Row, d.Col)); i >= 0 {
			o := s.Objects[i]
			shifted = shifted || o.Solid() && (o.SubRow != 0 || o.SubCol != 0)
		}
	}
	if !shifted {
		return v
	}
	for dist := 1; dist <= 7; dist++ {
		for _, d := range [...]Cell{{1, 0}, {0, 1}, {0, -1}, {-1, 0}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}} {
			q := v.Add(world.Vec{X: float64(dist * d.Col), Y: float64(dist * d.Row)})
			if s.Fits(q) {
				return q
			}
		}
	}
	return v
}

// Access to route graph edges is checked along the entire center-to-center
// segment rather than teleporting between individually usable centers.
func (s *State) routeEdge(from, to world.Vec) bool {
	if from.X == to.X || from.Y == to.Y {
		return s.contactsFree(from, to)
	}
	k := world.Vec{X: to.X, Y: from.Y}
	if s.contactsFree(from, k) && s.contactsFree(k, to) {
		return true
	}
	k = world.Vec{X: from.X, Y: to.Y}
	return s.contactsFree(from, k) && s.contactsFree(k, to)
}

// legacyPositionWasFree is used only to qualify load-time recovery.
func (s *State) legacyPositionWasFree() bool {
	for _, q := range PlayerContactPoints(s.Player) {
		p := Locate(q)
		if !p.Valid() {
			return false
		}
		i := s.Index(p)
		land := Land(p)
		if land == Water || land == Falls || i >= 0 && s.Objects[i].Solid() {
			return false
		}
	}
	return true
}

// During decode only, an old, legally standing player can overlap an offset
// prop under the new geometry. Try the nearest safe point, within 2 tiles;
// do not change the object, inventory, or source file. Never rescue invalid
// legacy positions or writes made by a running session.
func (s *State) recoverLegacyContact() {
	v := s.Player
	if s.Fits(v) || math.IsNaN(v.X) || math.IsNaN(v.Y) || v.X < playerHalf || v.Y < playerHalf || v.X >= Cols*Tile-playerHalf || v.Y >= Rows*Tile-playerHalf {
		return
	}
	if !s.legacyPositionWasFree() {
		return
	}
	best := 2*Tile*2*Tile + 1
	var chosen world.Vec
	for dy := -2 * Tile; dy <= 2*Tile; dy++ {
		for dx := -2 * Tile; dx <= 2*Tile; dx++ {
			d := dx*dx + dy*dy
			if d >= best {
				continue
			}
			q := v.Add(world.Vec{X: float64(dx), Y: float64(dy)})
			if s.Fits(q) {
				best = d
				chosen = q
			}
		}
	}
	if best <= 4*Tile*Tile {
		s.Player = chosen
	}
}
