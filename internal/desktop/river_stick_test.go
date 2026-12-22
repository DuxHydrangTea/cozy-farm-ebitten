package desktop

import (
	"math"
	"testing"
)

func TestRiverStickRadialDeadzoneAndRanges(t *testing.T) {
	for _, row := range []struct{ x, y, dx, dy float64 }{
		{0, 0, 0, 0},
		{.239, 0, 0, 0},
		{.62, 0, .5, 0},
		{0, -.62, 0, -.5},
		{.6, .8, .6, .8},
		{1, 1, math.Sqrt(.5), math.Sqrt(.5)},
		{math.NaN(), 1, 0, 0},
	} {
		dx, dy := riverStickAxes(row.x, row.y)
		if math.Abs(dx-row.dx) > 1e-9 || math.Abs(dy-row.dy) > 1e-9 {
			t.Errorf("axis (%v,%v) = (%v,%v); want (%v,%v)", row.x, row.y, dx, dy, row.dx, row.dy)
		}
	}
	dx, dy := riverStickAxes(.2, .2)
	if dx <= 0 || dy <= 0 || dx != dy || math.Hypot(dx, dy) >= .1 {
		t.Fatal("diagonal just outside circular deadzone should drift slowly", dx, dy)
	}
	in := riverInput{dx: 1, dy: -1}
	in.applyRiverStick(.1, .1)
	if in.dx != 1 || in.dy != -1 {
		t.Fatal("idle stick overrode keyboard", in)
	}
	in.applyRiverStick(.62, 0)
	if math.Abs(in.dx-.5) > 1e-9 || in.dy != 0 {
		t.Fatal("active stick mixed with keyboard", in)
	}
}
