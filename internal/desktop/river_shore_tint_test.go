package desktop

import (
	"image"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverShoreOnlyOriginalMeadowShadesReceiveTint(t *testing.T) {
	atlas := groundAsset(t, "Tiles/Water/Water_Tile_3.png")
	grass := map[uint32]bool{0x7c963c: false, 0x637731: false, 0x353e1e: false}
	done := map[uint8]bool{}
	for i := range r.Size {
		p := r.From(i)
		s := r.ShoreArt(p)
		if s == nil || r.ShoreInterior(p) || done[s.ID()] {
			continue
		}
		done[s.ID()] = true
		vs, layers := riverShoreMesh(s, r.ShoreRows(p), image.Point{})
		var seen [256]bool
		for layer, indices := range layers {
			for start := 0; start < len(indices); start += 6 {
				v := vs[indices[start]]
				x, y := int(v.DstX), int(v.DstY)
				id := y*16 + x
				if seen[id] {
					t.Fatal("layers overlap", p, id)
				}
				seen[id] = true
				src := s.Pixel(x, y)
				if float32(src.X) != v.SrcX || float32(src.Y) != v.SrcY || v.ColorR != 1 || v.ColorG != 1 || v.ColorB != 1 || v.ColorA != 1 {
					t.Fatal("source pixel or original color changed", p, id)
				}
				rr, gg, bb, aa := atlas.At(src.X, src.Y).RGBA()
				rgb := (rr>>8)<<16 | (gg>>8)<<8 | (bb >> 8)
				_, dry := grass[rgb]
				if aa != 65535 || dry != (layer == 0) {
					t.Fatalf("palette %06x in wrong rendering layer: %d", rgb, layer)
				}
				if dry {
					grass[rgb] = true
				}
			}
		}
		for _, ok := range seen {
			if !ok {
				t.Fatal("gap in terrain coverage", p)
			}
		}
	}
	if len(done) < 10 {
		t.Fatal("insufficient coast coverage", len(done))
	}
	for col, ok := range grass {
		if !ok {
			t.Fatalf("dry shade %06x was not exercised", col)
		}
	}
	// The lake tip and ordinary fields/grass both use this identical cell-
	// based transform, rather than tinting all brown/blue pixels as grass.
	for _, p := range []r.Cell{r.At(80, 162), r.At(80, 163), r.At(81, 158), r.At(86, 149)} {
		op := riverMeadowDraw(p, 0, 0)
		v := float32(patch(p, 11))
		cs := op.ColorScale
		if cs.R() != .81+.36*v || cs.G() != .93+.16*v || cs.B() != 1.12-.26*v || cs.A() != 1 {
			t.Fatal("position-dependent meadow tint diverged", p)
		}
	}
}
