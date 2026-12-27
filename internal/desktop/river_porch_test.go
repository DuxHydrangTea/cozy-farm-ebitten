package desktop

import (
	"image"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPorchNativeQuarterMasks(t *testing.T) {
	for i := range 4 {
		west, east := i&1 != 0, i&2 != 0
		mask := riverPorchMask(west, east)
		if !mask.has(0, -1) || mask.has(-1, 0) != west || mask.has(-1, -1) != west ||
			mask.has(1, 0) != east || mask.has(1, -1) != east || mask.has(-1, 1) || mask.has(0, 1) || mask.has(1, 1) {
			t.Fatalf("doorstep contacts for west=%v east=%v: %08b", west, east, mask)
		}
		for q := range 4 {
			src, pt := brickQuarter(mask, q)
			x := q % 2
			joined := x == 0 && west || x == 1 && east
			switch {
			case q < 2 && joined:
				if src != rimNone {
					t.Fatal("brick interior should meet the building without a top lip", q, src, pt)
				}
			case q < 2:
				if src != rimOuter || pt != image.Pt(24*x, 8) {
					t.Fatal("unfinished side at the facade", q, src, pt)
				}
			case joined:
				if src != rimOuter || pt != image.Pt(8+8*x, 24) {
					t.Fatal("missing bottom band", q, src, pt)
				}
			default:
				if src != rimOuter || pt != image.Pt(24*x, 24) {
					t.Fatal("missing bottom cap", q, src, pt)
				}
			}
		}
	}
}

func TestRiverPorchKeepsDoorWidthAndTerrainEligibility(t *testing.T) {
	s := r.New()
	for i, o := range s.Objects[:2] {
		p := o.Door()
		for dc := -2; dc <= 2; dc++ {
			q := p.Add(0, dc)
			want := -1 <= dc && dc <= 1 && r.Land(q) <= r.Road && s.Index(q) < 0
			if got := riverPorchCell(s, o, q, r.Land(q)); got != want {
				t.Fatalf("building %d cell %+v porch=%v want=%v", i, q, got, want)
			}
		}
		if riverPorchCell(s, o, p, r.Water) || riverPorchCell(s, o, p.Add(1, 0), r.Grass) {
			t.Fatal("porch leaked onto water or the next row", o.Kind)
		}
	}
	// A fixture whose door row contains the occupied well may not paint over it.
	well := s.Objects[2].Foot
	house := r.Object{Kind: r.House, Foot: well.Add(-1, 0)}
	if s.Index(well) < 0 || riverPorchCell(s, house, well, r.Grass) {
		t.Fatal("occupied cell does not stop the tile")
	}
}

func TestRiverPorchReusesOnlyRegisteredNativeRim(t *testing.T) {
	var paint rc.TownFloorMaterial
	for _, p := range rc.Active().Town.FloorMaterials {
		if p.ID == riverPorchMaterial {
			paint = p
		}
	}
	if !supportsRiverPorch(paint) {
		t.Fatal("built-in town material no longer supplies the authored porch rim")
	}
	crop := [4]int{0, 0, 32, 32}
	paint.Outer = &crop
	if supportsRiverPorch(paint) {
		t.Fatal("unrelated source must not claim the native porch rim")
	}
}
