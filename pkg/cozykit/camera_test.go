package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
)

func TestProjection(t *testing.T) {
	origin := geometry.Vec2{X: 30, Y: 15}
	for _, z := range []float64{0, -2} {
		view := camera.Transform{Target: origin, Zoom: z}
		if view.World(geometry.Vec2{}) != origin {
			t.Fatal("invalid zoom", z)
		}
	}
	c := camera.Transform{Target: geometry.Vec2{X: 4, Y: 7}, Offset: geometry.Vec2{X: 640, Y: 360}, Zoom: 2}
	for _, size := range []int{127, 1280, 6400} {
		for i := -100; i <= 14500; i++ {
			x := float64(i) * .5
			p := geometry.Vec2{X: x, Y: -x}
			if c.World(c.Screen(p)) != p {
				t.Fatal(p)
			}
			want := (size - 1280) / 2
			if size > 1280 {
				want = max(0, min(size-1280, int(math.Round(x))-640))
			}
			if got := camera.Origin(int(math.Round(x)), size, 1280); got != want {
				t.Fatal(size, x, got, want)
			}
		}
	}
}

func TestFollowRates(t *testing.T) {
	f := camera.Follow{Rate: 8, Snap: .002}
	target := geometry.Vec2{X: 10, Y: 30}
	center := geometry.Vec2{X: 10.001, Y: 29.999}
	if f.Track(center, target, target, 0) != center {
		t.Fatal("zero time moved camera")
	}
	if f.Track(center, target, target, 1e-8) != target {
		t.Fatal("stationary snap")
	}
	tiny := f.Track(geometry.Vec2{}, geometry.Vec2{}, target, 1e-8)
	k := 8. * 1e-8
	if tiny != target.Scale(k*.5-k*k/6) {
		t.Fatal("small step precision", tiny)
	}

	for _, hz := range []int{30, 60, 144} {
		var center, from geometry.Vec2
		f := camera.Follow{Rate: 8}
		for n := 1; n <= 2*hz; n++ {
			to := geometry.Vec2{X: float64(300*n) / float64(hz)}
			center = f.Track(center, from, to, 1/float64(hz))
			from = to
		}
		want := 600. - 300./8*(1-math.Exp(-16))
		if math.Abs(center.X-want) > 1e-9 {
			t.Fatal(hz, center.X, want)
		}
	}
}

func BenchmarkK6Origin(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			sum := 0
			for i := 0; i < b.N; i++ {
				x := float64(i%6400) + .5
				if old {
					sum += max(0, min(5120, int(math.Round(x))-640))
				} else {
					sum += camera.Origin(int(math.Round(x)), 6400, 1280)
				}
			}
			if sum < 0 {
				b.Fatal(sum)
			}
		})
	}
}

func TestPixelOffset(t *testing.T) {
	for _, scale := range []float64{.5, 1, 1.25, 2} {
		for _, x := range []float64{0, 319.75, 320, 320.25, 864.33, 2880, 3200} {
			last := max(0, math.Floor((3200*2-1280)*scale))
			want := x*2 - max(0, min(math.Round((x*2-640)*scale), last))/scale
			if got := camera.PixelOffset(x, 3200, 2, 1280, 1280*scale); got != want {
				t.Fatal(scale, x, got, want)
			}
		}
	}
}
