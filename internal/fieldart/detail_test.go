package fieldart

import (
	"image"
	"image/color"
	"testing"
)

func TestAuthenticDetailOnlyInsideMatteAndNeverSquareRim(t *testing.T) {
	dry, matte := synth()
	tile := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			tile.SetNRGBA(x, y, color.NRGBA{R: 120, G: 110, B: 90, A: 255})
		}
	}
	// Actual squares have a dark outer outline and a few darker interior strokes:
	// only the latter may appear and cannot extend outside the joined patch.
	for x := 0; x < 16; x++ {
		tile.SetNRGBA(x, 1, color.NRGBA{9, 9, 9, 255})
	}
	tile.SetNRGBA(8, 7, color.NRGBA{R: 96, G: 88, B: 74, A: 255})
	tile.SetNRGBA(7, 11, color.NRGBA{R: 96, G: 88, B: 74, A: 255})
	for i := range 4 {
		im, n := markAtlas(dry, matte, tile, i)
		if n < 1 || n > 94 {
			t.Fatalf("variant %d: %d", i, n)
		}
		for y := 0; y < 128; y++ {
			for x := 0; x < 112; x++ {
				p := im.NRGBAAt(x, y)
				if p.A == 0 {
					continue
				}
				raw := dry.NRGBAAt(x, y)
				if matte.NRGBAAt(x, y).A != 255 || y%16 == 1 || int(raw.R)-int(p.R) != 18 {
					t.Fatal("outside matte/outline/contrast", x, y, p)
				}
			}
		}
	}
}
