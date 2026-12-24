package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestCropHoverOnlyPlantedTarget(t *testing.T) {
	g := farmCheckGame()
	q := r.At(59, 94)
	g.aim = q
	g.s.Fields[q.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: .9, Moist: 28}
	p, f, ok := g.cropHoverPlot(0, 0)
	if !ok || p != q || cropBarPixels(f.Timing().Fraction, 100) != 50 || cropBarPixels(f.Moist/100, 100) != 28 {
		t.Fatal(p, f, ok)
	}
	for _, dlg := range []*bool{&g.help, &g.build, &g.mapOpen, &g.inv.open, &g.farmPanel.open, &g.cropPicker, &g.saveExit.open} {
		*dlg = true
		if _, _, shown := g.cropHoverPlot(0, 0); shown {
			t.Fatal("shown behind modal")
		}
		*dlg = false
	}
	g.inspectMouse, g.hoveredHUD = true, rhInventory
	if _, _, shown := g.cropHoverPlot(0, 0); shown {
		t.Fatal("cursor over HUD must not inspect")
	}
	g.inspectMouse = false
	g.aim = q.Add(1, 1)
	if _, _, shown := g.cropHoverPlot(0, 0); shown {
		t.Fatal("empty target opened HUD")
	}
}
func TestCropHoverCompactBarEndpoints(t *testing.T) {
	for _, n := range []int{41, 71, 101} {
		for _, c := range []struct {
			f float64
			n int
		}{{-1, 0}, {0, 0}, {.001, 1}, {.999, n - 1}, {1, n}, {2, n}} {
			if v := cropBarPixels(c.f, n); v != c.n {
				t.Fatalf("%v x %d => %d; want %d", c.f, n, v, c.n)
			}
		}
	}
}
func TestCropHoverPlacement(t *testing.T) {
	g := farmCheckGame()
	q := r.At(59, 94)
	g.s.Fields = map[int]r.Plot{}
	g.s.Player = q.Add(6, 6).Center()
	f := r.Plot{Planted: true, Growth: 1}
	const w = 78
	for _, x := range []int{-12, 0, 120, 358, 650, 985, 1150, 1265} {
		for _, y := range []int{117, 184, 224, 334, 551, 572} {
			for _, guide := range []bool{false, true} {
				g.guideOpen = guide
				grid := box{340, 116, 600, 72}
				ox, oy := q.Col*32-x, q.Row*32-y
				b := g.placeCropHover(q, f, w, ox, oy, grid)
				if b.w == 0 {
					continue
				} // A plant wholly hidden under controls need not display inspection.
				if b.w != w || b.h != 39 || b.x < 0 || b.y < 94 || b.x+b.w > 1280 || b.y+b.h > 596 || cropOverlap(b, grid) > 0 || cropOverlap(b, box{x, y, 32, 32}) > 0 || guide && cropOverlap(b, riverGuideBox) > 0 {
					t.Fatalf("label %+v at %d,%d", b, x, y)
				}
			}
		}
	}
	g.guideOpen = false
	ox, oy := q.Col*32-590, q.Row*32-350
	b := g.placeCropHover(q, f, w, ox, oy, box{})
	if b.x+b.w/2 != 606 || b.y+b.h > 350 || b.y+b.h < 342 {
		t.Fatalf("not anchored above center: %v", b)
	}
	n := q.Add(-1, 0)
	g.s.Fields[n.ID()] = f
	other := g.cropInkBox(n, f, ox, oy)
	if cropOverlap(b, other) == 0 {
		t.Fatal("fixture does not exercise an obscured neighbor")
	}
	b = g.placeCropHover(q, f, w, ox, oy, box{})
	if b.w == 0 || cropOverlap(b, other) > 0 {
		t.Fatalf("covered adjacent plant: %v, %v", b, other)
	}
}
