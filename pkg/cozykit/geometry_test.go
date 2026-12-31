package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/mathx"
)

func TestVectorRange(t *testing.T) {
	a, b := geometry.Vec2{X: 3, Y: 4}, geometry.Vec2{}
	if geometry.DistanceSquared(a, b) != 25 || !geometry.InRange(a, b, 5) || geometry.InRange(a, b, math.Nextafter(5, 0)) || geometry.InRange(a, b, -5) || a.Add(b).Scale(2).Sub(a) != a {
		t.Fatal("range")
	}
	for _, x := range []float64{-1, 0, .3, 1, 2, math.Inf(1)} {
		u := math.Max(0, math.Min(1, x))
		if mathx.Clamp(x, 0, 1) != u || mathx.SmoothStep(x) != u*u*(3-2*u) {
			t.Fatal(x)
		}
	}
	if !math.IsNaN(mathx.Unit(math.NaN())) {
		t.Fatal("NaN")
	}
}

func BenchmarkK2Range(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			hits := 0
			q := geometry.Vec2{}
			for i := 0; i < b.N; i++ {
				p := geometry.Vec2{X: float64(i % 9), Y: 4}
				var ok bool
				if old {
					dx, dy := p.X-q.X, p.Y-q.Y
					ok = dx*dx+dy*dy <= 25
				} else {
					ok = geometry.InRange(p, q, 5)
				}
				if ok {
					hits++
				}
			}
			if hits == 0 {
				b.Fatal("missing hits")
			}
		})
	}
}
