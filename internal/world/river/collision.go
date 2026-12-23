package river

import (
	"cozyfarm.local/golang/internal/world"
	"image"
	"math"
)

// CollisionRects yields physical ground-space rectangles, not construction
// reservations or sprite bounds. Max is exclusive, in native world pixels.
func (s *State) CollisionRects(index int, yield func(image.Rectangle) bool) {
	s.collisionRects(index, currentGround, yield)
}

// Grounded trees use the very same art variant and draw registration as the
// renderer. Root is relative to Anchor: only opaque lower trunk, never shadow.
type TreeGroundProfile struct {
	Key            string
	DrawDX, DrawDY int // relative to the usual bottom-center at Anchor + (0,8)
	Root           image.Rectangle
}

func (o Object) TreeGround() TreeGroundProfile {
	switch o.Kind {
	case Birch:
		return TreeGroundProfile{"birch", -1, -2, image.Rect(-5, -4, 3, 0)}
	case Spruce:
		return TreeGroundProfile{"spruce", -1, 0, image.Rect(-6, -5, 4, 0)}
	}
	h := Hash(o.Foot.ID())
	if o.Foot.Col < 80 && o.Foot.Row < 55 && h%3 != 0 {
		return TreeGroundProfile{"fruit", 0, -3, image.Rect(-2, -3, 3, 0)}
	}
	mature := o.Foot.Col > 80 && o.Foot.Col < 104 && o.Foot.Row >= 44 && o.Foot.Row <= 50
	if !mature && h%4 == 0 {
		return TreeGroundProfile{"young", 0, 10, image.Rect(-2, -1, 2, 2)}
	}
	return TreeGroundProfile{"oak", -1, 0, image.Rect(-6, -5, 5, 0)}
}

// Decode-only snapshots let us recover a formerly legal standing position
// without accidentally blessing an invalid position in a wall or water.
type groundRevision uint8

const (
	currentGround  groundRevision = iota
	preHingeGround                // 6x2 soles; grounded fences, pixel shore, empty gates
	preSoleGround                 // 10x10 feet, older trees/fences and square water cells
)

func (s *State) collisionRects(index int, rev groundRevision, yield func(image.Rectangle) bool) {
	o := s.Objects[index]
	if !o.Solid() || o.Kind == Gate && rev != currentGround {
		return
	}
	p := o.Anchor()
	x, y := int(p.X), int(p.Y)
	box := func(l, t, rr, b int) bool { return yield(image.Rect(x+l, y+t, x+rr, y+b)) }
	// Fences.png: horizontal beam is at rows 6..9, but the post is
	// grounded at rows 10..12 within its tile. Share the same projected
	// ground line across independent rails, pen corners and endpoints.
	railTop, railBottom := 2, 5
	if rev == preSoleGround {
		railTop, railBottom = -2, 2
	}
	if rev == currentGround {
		if f, ok := facadeGround[o.Kind]; ok {
			yield(f.Add(image.Pt(x, y)))
			return
		}
		if o.Kind == Gate {
			yield(s.GateGroundAt(o.Foot).Ground.Add(image.Pt(x, y)))
			return
		}
	}
	switch o.Kind {
	case Barn, Coop:
		// Pen art uses centered posts. The near rail skips the central cell;
		// its adjacent posts do not extend a bar across that opening.
		half := (Catalog[o.Kind].Width / 2) * Tile
		back := -(Catalog[o.Kind].Depth - 1) * Tile
		if !box(-half-2, back+railTop, half+2, back+railBottom) ||
			!box(-half-2, back+railBottom, -half+2, railBottom) || !box(half-2, back+railBottom, half+2, railBottom) ||
			!box(-half+2, railTop, -Tile+2, railBottom) || !box(Tile-2, railTop, half-2, railBottom) {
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
		l, rr, t, b := -2, 2, 0, railBottom // upright post includes the opaque shaft above its base
		if rev == preSoleGround {
			t, b = -2, 4
		}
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
		if (l < -2 || rr > 2) && !box(l, railTop, rr, railBottom) {
			return
		}
		box(-2, t, 2, b)
	case Oak, Birch, Spruce:
		if rev == preSoleGround {
			if o.Kind == Oak {
				box(-5, 0, 4, 6)
			} else {
				box(-4, 0, 3, 6)
			}
			return
		}
		yield(o.TreeGround().Root.Add(image.Pt(x, y)))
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

// Shoes_1_Brown in a 64x64 animation frame ends at row 38 (37 on
// alternate strides), versus the actor pivot at (32,41). Keep a stable
// 6x2 sole directly beneath the grounded shoe; never bob physics per frame.
const (
	soleLeft      = -3
	soleRight     = 3
	soleTop       = -2
	soleBottom    = 0
	oldPlayerHalf = 5
)

// contactsFree checks the swept feet along one axis, including narrow posts
// wholly between the four debug corners. Exact contact at a max-exclusive
// shape edge is legal; the leading max edge of the player counts as a probe.
func (s *State) contactsFree(a, b world.Vec) bool {
	return s.freeBounds(min(a.X, b.X)+soleLeft, max(a.X, b.X)+soleRight,
		min(a.Y, b.Y)+soleTop, max(a.Y, b.Y)+soleBottom, currentGround)
}

func (s *State) freeBounds(l, rr, t, bb float64, rev groundRevision) bool {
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
					// Preserve the pre-registration square rule solely when
					// qualifying an older standing position during decode.
					if rev == preSoleGround || shoreOverlap(p, int(l), int(t), int(rr), int(bb)) {
						return false
					}
				}
			}
			i := s.grid[p.ID()] - 1
			if i < 0 || i == last {
				continue
			}
			last = i
			hit := false
			s.collisionRects(i, rev, func(s image.Rectangle) bool {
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
	v := s.Player
	// First check the exact last release, including its larger building
	// reservations and its split bank mask, with the real 6x2 soles.
	if s.freeBounds(v.X+soleLeft, v.X+soleRight, v.Y+soleTop, v.Y+soleBottom, preHingeGround) {
		return true
	}
	// Earlier versions used 10x10 feet or four original +/-5 grid probes.
	if s.freeBounds(v.X-oldPlayerHalf, v.X+oldPlayerHalf, v.Y-oldPlayerHalf, v.Y+oldPlayerHalf, preSoleGround) {
		return true
	}
	for _, d := range [...]world.Vec{{X: -5, Y: -5}, {X: 5, Y: -5}, {X: 5, Y: 5}, {X: -5, Y: 5}} {
		q := v.Add(d)
		p := Locate(q)
		if !p.Valid() {
			return false
		}
		i := s.Index(p)
		land := Land(p)
		if land == Water || land == Falls || i >= 0 && s.Objects[i].Kind != Gate && s.Objects[i].Solid() {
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
	if s.Fits(v) || math.IsNaN(v.X) || math.IsNaN(v.Y) || v.X < 0 || v.Y < 0 || v.X >= Cols*Tile || v.Y >= Rows*Tile {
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
