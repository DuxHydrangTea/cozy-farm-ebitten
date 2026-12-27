package desktop

import (
	"image"

	r "cozyfarm.local/golang/internal/world/river"
)

// railEndCap takes the post from the verified isolated rail cell (mask 0).
// Its native alpha bounds are x=[5,11), y=[3,14). Preserve every post
// pixel inside its owning fence cell, including at a corner or map border.
func riverRailEndCap(bit uint8) (src, dst image.Rectangle) {
	post := image.Rect(5, 3, 11, 14)
	var shift image.Point
	switch bit {
	case railNorth:
		shift.Y = -3
	case railEast:
		shift.X = 5
	case railSouth:
		shift.Y = 2
	case railWest:
		shift.X = -5
	default:
		return image.Rectangle{}, image.Rectangle{}
	}
	dst = post.Add(shift)
	return dst.Sub(shift), dst
}

func (g *riverGame) drawRiverFence(p r.Cell, x, y int, alpha float32) {
	mask := riverRailMask(p, func(q r.Cell) bool {
		i := g.s.Index(q)
		return i >= 0 && r.JoinsRail(g.s.Objects[i].Kind)
	})
	ends := g.s.FenceGateEnds(p)
	// For a straight horizontal terminal, relocate the single atlas end
	// post to the last occupied pixels. Keep the native beam continuous
	// to the previous rail. This avoids a pair of cramped posts at the
	// boundary while still depicting the full collision arm.
	if mask == railEast|railWest && (ends == railEast || ends == railWest) {
		g.drawRiverHorizontalRailEnd(ends, x, y, alpha)
		return
	}
	blitRiver(g.view, g.railArt(r.FenceTile(mask)), x, y, alpha)
	if ends == 0 {
		return
	}
	post := g.railArt(r.FenceTile(0))
	for _, bit := range [...]uint8{railNorth, railEast, railSouth, railWest} {
		if ends&bit == 0 {
			continue
		}
		src, dst := riverRailEndCap(bit)
		sprite := cutRiver(post, src.Min.X, src.Min.Y, src.Dx(), src.Dy())
		blitRiver(g.view, sprite, x+dst.Min.X, y+dst.Min.Y, alpha)
	}
}

// The beam-only source is the five outer columns of the verified native
// horizontal rail at rows [6,12). The shifted cap and extension are
// disjoint and always fill only their owning cell; no pixel enters the gate.
func riverHorizontalRailEnd(bit uint8) (tile int, capSrc, capDst, beamSrc, beamDst image.Rectangle) {
	if bit == railEast {
		return r.FenceTile(railWest), image.Rect(0, 0, 11, 16), image.Rect(5, 0, 16, 16),
			image.Rect(0, 6, 5, 12), image.Rect(0, 6, 5, 12)
	}
	if bit == railWest {
		return r.FenceTile(railEast), image.Rect(5, 0, 16, 16), image.Rect(0, 0, 11, 16),
			image.Rect(11, 6, 16, 12), image.Rect(11, 6, 16, 12)
	}
	return
}

func (g *riverGame) drawRiverHorizontalRailEnd(bit uint8, x, y int, alpha float32) {
	tile, capSrc, capDst, beamSrc, beamDst := riverHorizontalRailEnd(bit)
	art := g.railArt(tile)
	for _, part := range [...]struct{ src, dst image.Rectangle }{
		{capSrc, capDst}, {beamSrc, beamDst},
	} {
		img := cutRiver(art, part.src.Min.X, part.src.Min.Y, part.src.Dx(), part.src.Dy())
		blitRiver(g.view, img, x+part.dst.Min.X, y+part.dst.Min.Y, alpha)
	}
}

// Keep the original physical hinge and clip only the joining beam, not the
// post silhouette. The native post is six pixels wide (x 5..10), so a
// horizontal shift of six would shave its outer pixel against the cell edge.
// Horizontal art sits one pixel inward from the registered physical hinge;
// vertical poses and passage/collision rules are unchanged.
func riverGateArtPlan(hinge r.GateGround) (src, dst image.Rectangle) {
	shift := hinge.DrawShift
	if shift.X != 0 {
		shift.X = min(5, max(-5, shift.X))
	}
	cell := image.Rect(0, 0, r.Tile, r.Tile)
	dst = cell.Intersect(cell.Add(shift))
	return dst.Sub(shift), dst
}
