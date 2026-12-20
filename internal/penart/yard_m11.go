package penart

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"image/color"
)

// A translucent sward preserves the normal seasonal detail under the enclosure
// instead of hiding the meadow under an opaque monochrome rectangle. The
// historic fence endpoints, sightlines and walk-up gaps are unchanged.
func naturalYard(dst *ebiten.Image, kind int, x, y float64, unlocked bool) {
	x0, y0, w, h := float32(x-85), float32(y-37), float32(170), float32(129)
	r := float32(13)
	var p vector.Path
	p.MoveTo(x0+r, y0)
	p.LineTo(x0+w-r, y0)
	p.QuadTo(x0+w, y0, x0+w, y0+r)
	p.LineTo(x0+w, y0+h-r)
	p.QuadTo(x0+w, y0+h, x0+w-r, y0+h)
	p.LineTo(x0+r, y0+h)
	p.QuadTo(x0, y0+h, x0, y0+h-r)
	p.LineTo(x0, y0+r)
	p.QuadTo(x0, y0, x0+r, y0)
	p.Close()
	c := color.NRGBA{R: 177, G: 164, B: 100, A: 42}
	if !unlocked {
		c = color.NRGBA{R: 121, G: 119, B: 86, A: 43}
	}
	op := &vector.DrawPathOptions{}
	op.ColorScale.ScaleWithColor(c)
	vector.FillPath(dst, &p, nil, op)
	// Dispersed shallow hoof/scuff marks, not new collision shapes or feed cues.
	for j := 0; j < 24; j++ {
		a := uint32(kind*163 + j*2147 + 23)
		a ^= a << 13
		a ^= a >> 17
		a ^= a << 5
		dx := float32(int(a%145) - 72)
		dy := float32(int((a>>10)%95) - 16)
		n := float32(2 + (a>>20)%4)
		vector.FillRect(dst, float32(x)+dx, float32(y)+dy, n, 1, color.NRGBA{R: 109, G: 94, B: 65, A: 75}, false)
	}
}
