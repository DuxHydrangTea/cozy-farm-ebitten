package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/animation"
)

func TestStrideParity(t *testing.T) {
	cycle := animation.WalkCycle{Length: 63, Epsilon: .01, Speed: 105, MaxStep: 6}
	for _, l := range []float64{.1, 1, 63, 255, math.SmallestNonzeroFloat64} {
		for _, x := range []float64{-3, math.Copysign(0, -1), 0, math.Nextafter(l, 0), l, math.Nextafter(l, 2*l), 2 * l, 1234} {
			if math.Float64bits(animation.Wrap(x, l)) != math.Float64bits(math.Mod(x, l)) {
				t.Fatal(x, l)
			}
		}
	}
	for i := 0; i < 10000; i++ {
		phase := float64(i%6300) / 100
		d := float64(i%1100) / 100
		step := d
		if step <= .01 {
			step = 105 * float64(1.0/60)
		} else if step > 6 {
			step = 6
		}
		if got := cycle.Advance(phase, d, 1.0/60); got != math.Mod(phase+step, 63) {
			t.Fatal(phase, d, got)
		}
	}
}

func BenchmarkK5Stride(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			phase := 0.
			for i := 0; i < b.N; i++ {
				if old {
					phase = math.Mod(phase+1.75, 63)
				} else {
					phase = animation.Wrap(phase+1.75, 63)
				}
			}
			if phase >= 63 {
				b.Fatal(phase)
			}
		})
	}
}
