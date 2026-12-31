package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/effects"
	"cozyfarm.local/golang/pkg/cozykit/render"
)

func TestMarginsAndEffects(t *testing.T) {
	bounds := render.Margins{Left: 100, Top: 20, Right: 100, Bottom: 210}.Bounds(640, 360)
	for x := -110; x < 750; x++ {
		for y := -24; y < 574; y++ {
			if bounds.Contains(x, y) != (x >= -100 && x <= 740 && y >= -20 && y <= 570) {
				t.Fatal(x, y)
			}
		}
	}
	for i := -1; i <= 1025; i++ {
		t0 := float64(i) / 1024
		a := math.Max(0, math.Min(1, t0))
		u := a * a * (3 - 2*a)
		if effects.Slide(1067, 1001, t0) != 1067+(1001-1067)*u {
			t.Fatal(i)
		}
		for c := 0; c <= 255; c++ {
			rgb := effects.FadeRGB(uint8(c), uint8(c), uint8(c), t0)
			if rgb.R != uint8(math.Round(float64(c)*a)) || rgb.G != rgb.R || rgb.B != rgb.R || rgb.A != uint8(math.Round(255*a)) {
				t.Fatal(i, c)
			}
		}
	}
}

func BenchmarkK8Slide(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			sum := 0.
			for i := 0; i < b.N; i++ {
				p := float64(i%120) / 100
				if old {
					u := math.Max(0, math.Min(1, p))
					f := u * u * (3 - 2*u)
					sum += 1067 + (1001-1067)*f
				} else {
					sum += effects.Slide(1067, 1001, p)
				}
			}
			if sum < 0 {
				b.Fatal(sum)
			}
		})
	}
}
