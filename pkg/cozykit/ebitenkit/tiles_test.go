package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestTiles(t *testing.T) {
	g := Tiles{image.Rect(-1, -2, 2, 2), 8}
	for x := -18; x < 18; x++ {
		for w := 0; w < 19; w++ {
			area := image.Rect(x, -9, x+w, 8)
			cells := g.Region(area)
			count := 0
			g.Draw(nil, camera.Transform{Zoom: 1}, area, func(row, col int) *ebiten.Image { count++; return nil })
			if count != cells.Dx()*cells.Dy() {
				t.Fatal(count, cells)
			}
			for y := -2; y < 2; y++ {
				for col := -1; col < 2; col++ {
					want := image.Rect(col*8, y*8, col*8+8, y*8+8).Overlaps(area)
					if g.Blocked(area, func(a, b int) bool { return a == y && b == col }) != want {
						t.Fatal(area, cells, col, y)
					}
				}
			}
		}
	}
}

func BenchmarkE08(b *testing.B) {
	g := Tiles{image.Rect(0, 0, 128, 128), 16}
	view := image.Rect(256, 512, 576, 752)
	b.Run("scan", func(b *testing.B) {
		for b.Loop() {
			n := 0
			for y := range 128 {
				for x := range 128 {
					if image.Rect(x*16, y*16, x*16+16, y*16+16).Overlaps(view) {
						n++
					}
				}
			}
			if n != 300 {
				b.Fatal(n)
			}
		}
	})
	b.Run("region", func(b *testing.B) {
		for b.Loop() {
			n := 0
			g.Blocked(view, func(int, int) bool { n++; return false })
			if n != 300 {
				b.Fatal(n)
			}
		}
	})
}
