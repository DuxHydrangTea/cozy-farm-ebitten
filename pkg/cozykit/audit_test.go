package cozykit_test

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/collision"
)

func standardContains(r collision.Rect, x, y int) bool {
	return image.Pt(x, y).In(image.Rectangle{Min: image.Pt(r.X, r.Y), Max: image.Pt(r.X+r.W, r.Y+r.H)})
}

func TestEdges(t *testing.T) {
	for w := -1; w < 5; w++ {
		for h := -1; h < 5; h++ {
			r := collision.Rect{X: -2, Y: -1, W: w, H: h}
			for x := -3; x < 5; x++ {
				for y := -2; y < 5; y++ {
					if r.Contains(x, y) != standardContains(r, x, y) {
						t.Fatal(r, x, y)
					}
				}
			}
		}
	}
}

func BenchmarkE01(b *testing.B) {
	r := collision.Rect{X: -2, Y: -1, W: 5, H: 4}
	b.Run("stdlib", func(b *testing.B) {
		for i := 0; b.Loop(); i++ {
			standardContains(r, i%7, i%5)
		}
	})
	b.Run("kit", func(b *testing.B) {
		for i := 0; b.Loop(); i++ {
			r.Contains(i%7, i%5)
		}
	})
}
