package cozykit_test

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/motion"
	"cozyfarm.local/golang/pkg/cozykit/timing"
)

func TestTimeAndMotion(t *testing.T) {
	start := time.Unix(101, 0)
	a, b := geometry.Vec2{X: -12.75, Y: 3}, geometry.Vec2{X: 6, Y: 2.3}
	for _, d := range []time.Duration{1, time.Millisecond * 100, time.Second} {
		for _, age := range []time.Duration{-1, 0, 1, d / 3, d - 1, d, d + 1} {
			now := start.Add(age)
			u := math.Max(0, math.Min(1, float64(age)/float64(d)))
			want := geometry.Vec2{X: a.X + (b.X-a.X)*u, Y: a.Y + (b.Y-a.Y)*u}
			if got := motion.Lerp(a, b, timing.Progress(start, now, d)); got != want {
				t.Fatal(age, d, got, want)
			}
			if !timing.CooldownUntil(start, now, d).Equal(start.Add(max(0, min(age, d)))) {
				t.Fatal(age)
			}
		}
	}
	if timing.Progress(start, start, 0) != 1 || timing.Progress(start, start.Add(-1), 0) != 0 {
		t.Fatal("instant")
	}
}

func BenchmarkK3Progress(b *testing.B) {
	start := time.Unix(100, 0)
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			var result float64
			for i := 0; i < b.N; i++ {
				now := start.Add(time.Duration(i%150) * time.Millisecond)
				if old {
					result += math.Max(0, math.Min(1, float64(now.Sub(start))/float64(100*time.Millisecond)))
				} else {
					result += timing.Progress(start, now, 100*time.Millisecond)
				}
			}
			if result < 0 {
				b.Fatal(result)
			}
		})
	}
}
