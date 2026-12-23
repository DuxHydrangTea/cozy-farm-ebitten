package desktop

import (
	"bytes"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"slices"
)

// GPU oracle run from the native replay: no lost / borrowed texels on any row,
// and identical bounded trunk/planter pixels over the complete width.
func (g *riverGame) checkWindRoots() error {
	for _, key := range []string{"oak", "birch", "spruce", "fruit", "town.green-shrub", "pot"} {
		im, _ := g.townFrame(key)
		if im == nil {
			return fmt.Errorf("missing proof frame: %s", key)
		}
		key = g.townWindKey(key, im)
		b := im.Bounds()
		shape, ok := g.wind.shapes[brushShapeID{key, b}]
		if !ok {
			return fmt.Errorf("missing silhouette: %s", key)
		}
		p := g.wind.profile(g.wind.reg[key].class)
		pin := windPin(shape, p)
		const pad = 5
		w, h := b.Dx()+pad*2, b.Dy()+pad*2
		off, on := e.NewImage(w, h), e.NewImage(w, h)
		blitRiver(off, im, pad, pad, 1)
		bendBands(on, im, pad, pad, shape.top, pin, p.Tip, 1)
		a, d := make([]byte, 4*w*h), make([]byte, 4*w*h)
		off.ReadPixels(a)
		on.ReadPixels(d)
		off.Deallocate()
		on.Deallocate()
		if bytes.Equal(a, d) || !bytes.Equal(a[(pin+pad)*w*4:], d[(pin+pad)*w*4:]) {
			return fmt.Errorf("%s trunk moved or canopy did not", key)
		}
		v1, v2 := make([]uint32, w), make([]uint32, w)
		for row := 0; row < h; row++ {
			for x := 0; x < w; x++ {
				i := (row*w + x) * 4
				v1[x] = uint32(a[i])<<24 | uint32(a[i+1])<<16 | uint32(a[i+2])<<8 | uint32(a[i+3])
				v2[x] = uint32(d[i])<<24 | uint32(d[i+1])<<16 | uint32(d[i+2])<<8 | uint32(d[i+3])
			}
			slices.Sort(v1)
			slices.Sort(v2)
			if !slices.Equal(v1, v2) {
				return fmt.Errorf("%s lost/gained a source texel on row %d", key, row)
			}
		}
	}
	return nil
}
func assertWindOverlayGeometry(off, on, offF8, onF8 *e.Image) error {
	// Tests the complete native 2x terrain overlay; exclude HUD by keeping only
	// the central rectangle. Strong F8 alpha changes classify overlay pixels.
	rect := image.Rect(260, 165, 1010, 545)
	n := rect.Dx() * rect.Dy() * 4
	b := [4][]byte{}
	for i, im := range []*e.Image{off, on, offF8, onF8} {
		b[i] = make([]byte, n)
		im.SubImage(rect).(*e.Image).ReadPixels(b[i])
	}
	masks := 0
	for i := 0; i < n; i += 4 {
		diff := func(a, h []byte) int {
			d := 0
			for j := 0; j < 3; j++ {
				v := int(a[i+j]) - int(h[i+j])
				if v < 0 {
					v = -v
				}
				d = max(d, v)
			}
			return d
		}
		// Where art under the overlay is the same, the overlay must match exactly.
		if diff(b[0], b[1]) != 0 {
			continue
		}
		if diff(b[0], b[2]) > 8 {
			masks++
		}
		if diff(b[2], b[3]) != 0 {
			return fmt.Errorf("F8 edge moved at pixel %d", i/4)
		}
	}
	if masks < 20 {
		return fmt.Errorf("no real F8 lines: %d", masks)
	}
	return nil
}
