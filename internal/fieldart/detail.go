package fieldart

import (
	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"os"
)

const dryDetails = "Tiles/FarmLand/FarmLand_Tile_Squared_01.png"
const darkDetails = "Tiles/FarmLand/FarmLand_Tile_Squared_02.png"

// All marks are extracted from the interior of the corresponding original
// 16px soil square, not its top line or outside footprint. The optional
// pigments are relative to the source fill, so the original light/dark
// contrast survives on the different connected-atlas soil base.
func markAtlas(base, matte, square image.Image, variant int) (*image.NRGBA, int) {
	if base == nil || matte == nil || square == nil || square.Bounds() != image.Rect(0, 0, 16, 16) {
		return nil, 0
	}
	var tone color.NRGBA
	counts := map[color.NRGBA]int{}
	largest := 0
	for y := 2; y < 14; y++ {
		for x := 2; x < 14; x++ {
			c := color.NRGBAModel.Convert(square.At(x, y)).(color.NRGBA)
			if c.A != 255 {
				continue
			}
			counts[c]++
			if counts[c] > largest {
				largest = counts[c]
				tone = c
			}
		}
	}
	if largest == 0 {
		return nil, 0
	}
	dst := image.NewNRGBA(base.Bounds())
	n := 0
	adjust := func(v, u, t byte) byte {
		delta := (int(u) - int(t)) * 3 / 4
		return uint8(max(0, min(255, int(v)+delta)))
	}
	for _, id := range frames {
		x0, y0 := id%7*16, id/7*16
		for y := 3; y < 13; y++ {
			for x := 2; x < 14; x++ {
				c := color.NRGBAModel.Convert(square.At(x, y)).(color.NRGBA)
				if c.A != 255 || c == tone {
					continue
				}
				if variant == 0 && y > 8 || variant == 1 && y < 8 || variant == 3 && x < 6 {
					continue
				}
				xx, yy := x, y
				switch variant {
				case 0:
					xx = 15 - x
					yy = y + 1
				case 1:
					xx = x - 1
					yy = y - 2
				case 2:
					xx = 16 - x
				case 3:
					xx = x - 2
					yy = y + 1
				}
				sx, sy := x0+xx, y0+yy
				_, _, _, a := matte.At(sx, sy).RGBA()
				if a < 65535 {
					continue
				}
				b := color.NRGBAModel.Convert(base.At(sx, sy)).(color.NRGBA)
				if b.A != 255 {
					continue
				}
				o := color.NRGBA{R: adjust(b.R, c.R, tone.R), G: adjust(b.G, c.G, tone.G), B: adjust(b.B, c.B, tone.B), A: 255}
				if o != b {
					dst.SetNRGBA(sx, sy, o)
					n++
				}
			}
		}
	}
	return dst, n
}
func (a *Art) prepareDetails(root string, d, w image.Image) {
	if !a.Available() || root == "" {
		return
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return
	}
	defer r.Close()
	for mode, name := range [2]string{dryDetails, darkDetails} {
		tile := localart.ReadPNG(r, name, 16, 16)
		base := d
		if mode == 1 {
			base = w
		}
		for v := 0; v < 4; v++ {
			out, n := markAtlas(base, w, tile, v)
			if n > 0 {
				a.accents[mode][v] = ebiten.NewImageFromImage(out)
			}
		}
	}
}
func (a *Art) stamp(mode, cell int, mask uint8) *ebiten.Image {
	k := uint32(cell+23) * 0x45d9f3b
	k ^= k >> 16
	// About a fifth of assigned cells remain quiet, giving long connected beds
	// pauses. Cell identity, not frame time, fixes the pattern.
	v := int(k % 5)
	if v == 4 {
		return nil
	}
	atlas := a.accents[mode][v]
	if atlas == nil {
		return nil
	}
	id := frames[mask]
	x, y := id%7*16, id/7*16
	return atlas.SubImage(image.Rect(x, y, x+16, y+16)).(*ebiten.Image)
}
