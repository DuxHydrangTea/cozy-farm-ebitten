package bag

import (
	"math"
	"testing"
)

func TestScrollReferenceGestures(t *testing.T) {
	var s Scroll
	check := func(slot, direct int, wheel float32, prev, next bool, want int, claimed bool) {
		t.Helper()
		got, ok := s.Pick(slot, direct, wheel, prev, next)
		if got != want || ok != claimed {
			t.Fatalf("slot=%d direct=%d wheel=%v prev=%v next=%v: got (%d,%v), want (%d,%v)", slot, direct, wheel, prev, next, got, ok, want, claimed)
		}
	}
	check(0, -1, 3, false, false, 6, true)
	check(8, -1, -1, false, false, 0, true)
	for i := 0; i < 9; i++ {
		check(4, -1, 0.1, false, false, 4, false)
	}
	check(4, -1, 0.1, false, false, 3, true)
	check(4, -1, 0.3, false, false, 4, false)
	check(4, -1, -0.3, false, false, 4, false)
	check(0, -1, 0.8, false, false, 0, false)
	check(0, 7, 3, true, true, 7, true)
	check(0, -1, 0.3, false, false, 0, false)
	check(0, -1, -7, true, true, 0, false)
	check(0, -1, 0, true, false, 8, true)
	check(8, -1, 0, false, true, 0, true)
	for _, bad := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 1001, -1001} {
		check(4, -1, 0.9, false, false, 4, false)
		check(4, -1, bad, false, false, 4, false)
		check(4, -1, 0.2, false, false, 4, false)
		s.Clear()
	}
	for slot := 0; slot < 9; slot++ {
		for wheel := -27; wheel <= 27; wheel++ {
			got, active := s.Pick(slot, -1, float32(wheel), false, false)
			if got != (slot-wheel%9+9)%9 || active != (wheel != 0) {
				t.Fatalf("odd wrap: %d %d => %d %v", slot, wheel, got, active)
			}
		}
	}
}
