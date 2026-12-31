package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/collision"
)

func TestBounds(t *testing.T) {
	for _, w := range []int{-2, 0, 5} {
		r := collision.Rect{X: 3, W: w, H: 2}
		for x := 0; x <= 8; x++ {
			if image.Pt(x, 1).In(Bounds(r)) != r.Contains(x, 1) {
				t.Fatal(w, x)
			}
		}
	}
}

func BenchmarkE02(b *testing.B) {
	for i := 0; b.Loop(); i++ {
		Bounds(collision.Rect{X: i, W: 4, H: 3})
	}
}
