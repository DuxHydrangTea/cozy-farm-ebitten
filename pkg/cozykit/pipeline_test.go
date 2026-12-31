package cozykit_test

import (
	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
	"cozyfarm.local/golang/pkg/cozykit/motion"
	"cozyfarm.local/golang/pkg/cozykit/timing"
	"testing"
	"time"
)

func cursorCell(start, now time.Time) (int, int) {
	a, b := geometry.Vec2{X: 12, Y: 18}, geometry.Vec2{X: 124, Y: 26}
	view := camera.Transform{Target: motion.Lerp(a, b, timing.Progress(start, now, 100*time.Millisecond)), Zoom: 2}
	return grid.Square(16).Locate(view.World(geometry.Vec2{X: 64, Y: 32}))
}

func TestPointerPipeline(t *testing.T) {
	start := time.Unix(100, 0)
	now := start.Add(50 * time.Millisecond)
	var row, col int
	n := testing.AllocsPerRun(500, func() { row, col = cursorCell(start, now) })
	if n != 0 || row != 2 || col != 6 {
		t.Fatal(n, row, col)
	}
}

func BenchmarkK9PointerPipeline(b *testing.B) {
	start := time.Unix(100, 0)
	var r, c int
	for i := 0; i < b.N; i++ {
		r, c = cursorCell(start, start.Add(time.Duration(i%101)*time.Millisecond))
	}
	if r < 0 || c < 0 {
		b.Fatal(r, c)
	}
}
