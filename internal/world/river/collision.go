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

// Decode-only snapshots let us recover a formerly legal standing position
// without accidentally blessing an invalid position in a wall or water.
type groundRevision uint8

const (
	currentGround    groundRevision = iota
	pixelShoreGround                // 86441f8: same loaded objects/soles; shore contact was the art mask
	preConfigGround                 // exact 9d70c09 profiles, preceding editable registries
	preHingeGround                  // 6x2 soles; grounded fences, pixel shore, empty gates
	preSoleGround                   // 10x10 feet, older trees/fences and square water cells
)

func (s *State) collisionRects(index int, rev groundRevision, yield func(image.Rectangle) bool) {
	// The most recent save format used this same registry and spatial index;
	// only its shore rule changed. Older pre-registry revisions need their
	// frozen object footprints instead.
	if rev == pixelShoreGround {
		rev = currentGround
	}
	s.objectGroundRects(index, rev, yield)
}

// Earlier square-probe saves predate the content registry.
const oldPlayerHalf = 5

// contactsFree checks the swept feet along one axis, including narrow posts
// wholly between the four debug corners. Exact contact at a max-exclusive
// shape edge is legal; the leading max edge of the player counts as a probe.
func (s *State) contactsFree(a, b world.Vec) bool {
	sole := currentSole()
	return s.freeBounds(min(a.X, b.X)+float64(sole.Left), max(a.X, b.X)+float64(sole.Right),
		min(a.Y, b.Y)+float64(sole.Top), max(a.Y, b.Y)+float64(sole.Bottom), currentGround)
}

func (s *State) freeBounds(l, rr, t, bb float64, rev groundRevision) bool {
	return s.freeBoundsExceptSurface(l, rr, t, bb, rev, "")
}

func (s *State) freeBoundsExceptSurface(l, rr, t, bb float64, rev groundRevision, except string) bool {
	return s.freeBoundsExceptObjectAndSurface(l, rr, t, bb, rev, except, -1)
}
func (s *State) freeBoundsExceptObjectAndSurface(l, rr, t, bb float64, rev groundRevision, except string, exceptObject int) bool {
	if !(l >= 0 && t >= 0 && rr < Cols*Tile && bb < Rows*Tile) {
		return false
	}
	if rev == currentGround && s.surfaceCollision(l, t, rr, bb, except) {
		return false
	}
	c0, c1, r0, r1 := int(l)/Tile, int(rr)/Tile, int(t)/Tile, int(bb)/Tile
	// Shifted props may reach the tile to their right or below. All physical
	// shapes otherwise stay within the reserved cells (or cover a subset).
	for row := max(0, r0-1); row <= r1; row++ {
		last := -1
		for col := max(0, c0-1); col <= c1; col++ {
			p := At(row, col)
			if row >= r0 && col >= c0 && waterHitsBounds(p, l, t, rr, bb, rev) {
				return false
			}
			i := s.grid[p.ID()] - 1
			if i < 0 || i == last || i == exceptObject {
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

// waterHitsBounds keeps the continuous current rule separate from the old
// raster witness used only during load. Never round current swept endpoints.
func waterHitsBounds(p Cell, left, top, right, bottom float64, rev groundRevision) bool {
	if rev == currentGround {
		return shoreShapeOverlap(p, left, top, right, bottom)
	}
	land := Land(p)
	if land != Water && land != Falls {
		return false
	}
	if rev == preSoleGround {
		return true // the original whole-cell rule
	}
	var rows [Tile]uint16
	if rev == pixelShoreGround {
		rows = previousPixelShoreRows(p)
	} else {
		rows = historicalShoreRows(p)
	}
	return shoreRowsOverlap(rows, p, int(left), int(top), int(right), int(bottom))
}

// A translated prop can occupy the center of an otherwise unreserved door
// cell in a legacy save. Keep its art and placement intact and let routing
// end at a usable point within that SAME cell, still within interaction range.
func (s *State) doorApproach(p Cell) world.Vec {
	v := p.Center()
	if !p.Valid() || s.Index(p) >= 0 || s.contactsFree(v, v) {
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
			if s.contactsFree(q, q) {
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
	// For 86441f8, re-evaluate the previous algorithm with the loaded v1
	// feet, atlas registration and object geometry, not the bundled defaults.
	// This extra witness applies only to feet actually displaced by the new
	// contour; it does not broaden validation of live or already-valid feet.
	v, sole := s.Player, currentSole()
	if !s.Fits(v) && s.freeBounds(v.X+float64(sole.Left), v.X+float64(sole.Right), v.Y+float64(sole.Top), v.Y+float64(sole.Bottom), pixelShoreGround) {
		return true
	}
	baseline, ok := s.preRegistryIndex()
	if !ok {
		return false
	}
	return baseline.stoodLegallyInOldGeometry()
}

func (s *State) stoodLegallyInOldGeometry() bool {
	v := s.Player
	// Check the pre-registry release, including its original building
	// reservations and its split bank mask, with the real 6x2 soles.
	sole := historicalSole()
	// Config edits must not invalidate a genuinely legal 9d70c09 save.
	if s.freeBounds(v.X+float64(sole.Left), v.X+float64(sole.Right), v.Y+float64(sole.Top), v.Y+float64(sole.Bottom), preConfigGround) {
		return true
	}
	if s.freeBounds(v.X+float64(sole.Left), v.X+float64(sole.Right), v.Y+float64(sole.Top), v.Y+float64(sole.Bottom), preHingeGround) {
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
		if land == Water || land == Falls || i >= 0 && historicalGridBlocks(s.Objects[i].Kind) {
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
