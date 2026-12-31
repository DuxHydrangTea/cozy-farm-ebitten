package cozykit_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/collision"
	"cozyfarm.local/golang/pkg/cozykit/input"
	"cozyfarm.local/golang/pkg/cozykit/state"
	"cozyfarm.local/golang/pkg/cozykit/ui"
)

func originalHit(w, h, x, y int) int {
	var slots [9]collision.Rect
	start := (w - 9*51 - 8*5) / 2
	for i := range slots {
		slots[i] = collision.Rect{X: start + i*56, Y: h - 60, W: 51, H: 47}
	}
	for i, c := range slots {
		if c.Contains(x, y) {
			return i
		}
	}
	return -1
}

func TestInputAndSlots(t *testing.T) {
	for n := 0; n < 1000; n++ {
		if input.Repeat(n, 28, 4) != (n == 1 || n > 24 && (n-24)%4 == 0) || input.Repeat(n, 17, 4) != (n == 1 || n >= 17 && (n-17)%4 == 0) {
			t.Fatal(n)
		}
	}
	for _, w := range []int{320, 960, 1280, 1281} {
		row := ui.CenteredRow(w, 660, 9, 51, 47, 5)
		for i := -1; i <= 9; i++ {
			want := collision.Rect{}
			if i >= 0 && i < 9 {
				want = collision.Rect{X: (w-499)/2 + i*56, Y: 660, W: 51, H: 47}
			}
			if got := row.Cell(i); got != want {
				t.Fatal(w, i, got, want)
			}
		}
		for x := -200; x <= w+200; x++ {
			for _, y := range []int{659, 660, 677, 706, 707} {
				if row.Hit(x, y) != originalHit(w, 720, x, y) {
					t.Fatal(x, y)
				}
			}
		}
	}
	for _, v := range []float64{.2, math.Nextafter(.2, 1)} {
		u, d, l, r := input.Octants(v, 0, .2)
		if u || d || l || r != (v > .2) {
			t.Fatal(v)
		}
	}
	var h state.History[int]
	if !h.Transition(4, 1) || h.Transition(5, 1) || h.EnteredTick != 4 || h.UpdatedTick != 5 || !h.Transition(6, 2) || h.Previous != 1 {
		t.Fatal(h)
	}
}

func BenchmarkK7Hit(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "kit"
		if old {
			name = "old"
		}
		b.Run(name, func(b *testing.B) {
			sum := 0
			for i := 0; i < b.N; i++ {
				x := i%600 + 340
				if old {
					sum += originalHit(1280, 720, x, 680)
				} else {
					sum += ui.CenteredRow(1280, 660, 9, 51, 47, 5).Hit(x, 680)
				}
			}
			if sum < -b.N {
				b.Fatal(sum)
			}
		})
	}
}

func TestStickDirections(t *testing.T) {
	for i := -50; i <= 50; i++ {
		for j := -50; j <= 50; j++ {
			x, y := float64(i)/50, float64(j)/50
			var want [4]bool
			if math.Hypot(x, y) > .2 {
				vertical := math.Abs(y) >= math.Abs(x)*(math.Sqrt2-1)
				horizontal := math.Abs(x) >= math.Abs(y)*(math.Sqrt2-1)
				want = [4]bool{y < 0 && vertical, y > 0 && vertical, x < 0 && horizontal, x > 0 && horizontal}
			}
			u, d, l, r := input.Octants(x, y, .2)
			if [4]bool{u, d, l, r} != want {
				t.Fatal(x, y)
			}
		}
	}
}
