package fieldart

import "image"

func signature(w image.Image, id int) (uint8, bool) {
	if w == nil || w.Bounds() != image.Rect(0, 0, 112, 128) || id < 0 || id >= 56 {
		return 0, false
	}
	x0, y0 := id%7*16, id/7*16
	solid := func(x, y int) bool { _, _, _, a := w.At(x0+x, y0+y).RGBA(); return a != 0 }
	if !solid(8, 8) {
		return 0, false
	}
	var m uint8
	for j := 0; j < 16; j++ {
		if solid(j, 0) {
			m |= 1
		}
		if solid(15, j) {
			m |= 2
		}
		if solid(j, 15) {
			m |= 4
		}
		if solid(0, j) {
			m |= 8
		}
	}
	for i, p := range [4][2]int{{15, 0}, {15, 15}, {0, 15}, {0, 0}} {
		if solid(p[0], p[1]) {
			m |= 16 << i
		}
	}
	return m, true
}

// VerifiedMasks reports matched authored topologies without saving/showing private pixels.
func VerifiedMasks(w image.Image) (n int) {
	for m, id := range frames {
		if got, ok := signature(w, id); ok && got == m {
			n++
		}
	}
	return
}
func Inspect(root string) int {
	d, w := sheets(root)
	if d == nil {
		return 0
	}
	return VerifiedMasks(w)
}
