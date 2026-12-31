package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/collision"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
)

func TestGridAndOverlap(t *testing.T) {
	const tile = grid.Square(16)
	for i := -2; i <= 200; i++ {
		for j := -2; j <= 128; j++ {
			p := tile.Center(j, i)
			if p.X != float64(i*16+8) || p.Y != float64(j*16+8) {
				t.Fatal(p)
			}
			for _, v := range []float64{-8.01, -8, 0, 7.999, 8} {
				q := p.Add(geometry.Vec2{X: v, Y: -v})
				r, c := tile.Locate(q)
				if r != int(math.Floor(q.Y/16)) || c != int(math.Floor(q.X/16)) {
					t.Fatal(q)
				}
			}
		}
	}
	a := collision.Rect{X: -1, Y: 1, W: 4, H: 2}
	for x := -5; x < 6; x++ {
		for y := -4; y < 6; y++ {
			b := collision.Rect{X: x, Y: y, W: 3, H: 2}
			count := 0
			for u := -1; u < 3; u++ {
				for v := 1; v < 3; v++ {
					if u >= x && u < x+3 && v >= y && v < y+2 {
						count++
					}
				}
			}
			if a.OverlapArea(b) != count || b.OverlapArea(a) != count || a.Contains(x, y) != (x >= -1 && x < 3 && y >= 1 && y < 3) {
				t.Fatal(b)
			}
		}
	}
}

func BenchmarkK4Grid(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			sum := 0
			for i := 0; i < b.N; i++ {
				x, y := float64(i%3200), float64(i%2048)
				if old {
					sum += int(math.Floor(x/16)) + int(math.Floor(y/16))
				} else {
					r, c := grid.Square(16).Locate(geometry.Vec2{X: x, Y: y})
					sum += r + c
				}
			}
			if sum < 0 {
				b.Fatal(sum)
			}
		})
	}
}
