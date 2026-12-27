package desktop

import (
	"image"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverRailEndCapCropsWithinOwningCell(t *testing.T) {
	cell := image.Rect(0, 0, 16, 16)
	post := image.Rect(5, 3, 11, 14)
	for _, bit := range []uint8{railNorth, railEast, railSouth, railWest} {
		src, dst := riverRailEndCap(bit)
		if src.Empty() || dst.Empty() || src != post || !dst.In(cell) || src.Size() != dst.Size() {
			t.Fatal(bit, src, dst)
		}
		if bit == railNorth && dst.Min.Y != 0 || bit == railEast && dst.Max.X != 16 ||
			bit == railSouth && dst.Max.Y != 16 || bit == railWest && dst.Min.X != 0 {
			t.Fatal("cap does not reach boundary", bit, dst)
		}
	}
}

func TestRiverHorizontalRailEndExtendsOnlyInsideTile(t *testing.T) {
	cell := image.Rect(0, 0, 16, 16)
	for _, bit := range []uint8{railEast, railWest} {
		tile, cs, cd, bs, bd := riverHorizontalRailEnd(bit)
		if tile < 0 || tile > 15 || cs.Size() != cd.Size() || bs.Size() != bd.Size() ||
			!cs.In(cell) || !cd.In(cell) || !bs.In(cell) || !bd.In(cell) || cd.Overlaps(bd) || !image.Rect(5, 3, 11, 14).In(cs) {
			t.Fatal(bit, tile, cs, cd, bs, bd)
		}
		for x := 0; x < 16; x++ {
			p := image.Pt(x, 8)
			if !p.In(cd) && !p.In(bd) {
				t.Fatal("gap in horizontal beam", bit, x)
			}
		}
	}
}

func TestRiverGateArtPreservesFullHorizontalPost(t *testing.T) {
	cell := image.Rect(0, 0, 16, 16)
	post := image.Rect(5, 3, 11, 14)
	for _, h := range []r.GateGround{
		{Tile: 12, DrawShift: image.Pt(6, 0)}, {Tile: 1, DrawShift: image.Pt(6, 0)}, {Tile: 3, DrawShift: image.Pt(-6, 0)},
		{Tile: 0, DrawShift: image.Pt(0, 4)}, {Tile: 8, DrawShift: image.Pt(0, -7)},
	} {
		src, dst := riverGateArtPlan(h)
		if !src.In(cell) || !dst.In(cell) || src.Size() != dst.Size() {
			t.Fatal(h, src, dst)
		}
		if h.DrawShift.X != 0 && !post.In(src) {
			t.Fatal("post clipped", h, src)
		}
		if h.DrawShift.X == 0 && dst != cell.Intersect(cell.Add(h.DrawShift)) {
			t.Fatal("vertical pose changed", h, src, dst)
		}
	}
}
