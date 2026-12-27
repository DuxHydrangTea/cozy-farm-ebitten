package desktop

import (
	"image"
	"testing"
)

func TestRiverRailEndCapCropsWithinOwningCell(t *testing.T) {
	cell := image.Rect(0, 0, 16, 16)
	post := image.Rect(5, 3, 11, 14)
	for _, bit := range []uint8{railNorth, railEast, railSouth, railWest} {
		src, dst := riverRailEndCap(bit)
		if src.Empty() || dst.Empty() || !src.In(post) || !dst.In(cell) || src.Size() != dst.Size() {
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
			!cs.In(cell) || !cd.In(cell) || !bs.In(cell) || !bd.In(cell) || cd.Overlaps(bd) {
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
