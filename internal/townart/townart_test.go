package townart

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestStallsUseReviewedBoundsAndOriginalFootPivot(t *testing.T) {
	for i, sx := range []int{49, 145, 97, 1, 49} {
		f, ok := StallFrame(i)
		if !ok || f.Source != image.Rect(sx, 10, sx+46, 48) {
			t.Fatal(i, f)
		}
		x, y, w, h := f.Placement(456, 320)
		if x != 415.75 || y != 253.5 || w != 80.5 || h != 66.5 || x+w/2 != 456 || y+h != 320 {
			t.Fatal(x, y, w, h)
		}
	}
	if _, ok := StallFrame(-1); ok {
		t.Fatal("bad negative")
	}
	if _, ok := StallFrame(5); ok {
		t.Fatal("bad index 5")
	}
}
func TestFountainBulletinPlanterBenchBounds(t *testing.T) {
	f := BasinFrame()
	x, y, w, h := f.Placement(809, 420)
	if f.Source != image.Rect(0, 0, 48, 48) || x != 776 || y != 387 || w != 66 || h != 66 {
		t.Fatal(f, x, y, w, h)
	}
	f = BulletinFrame()
	x, y, _, _ = f.Placement(809, 473)
	if f.Source != image.Rect(2, 152, 29, 192) || abs(x-799.8) > .0001 || abs(y-437.12) > .0001 {
		t.Fatal(f, x, y)
	}
	b := BenchFrame()
	if b.Source != image.Rect(33, 6, 64, 27) || b.Scale != 2 {
		t.Fatal(b)
	}
	for i, y := range []int{12, 44} {
		p, ok := PlanterFrame(i)
		if !ok || p.Source != image.Rect(88, y, 121, y+19) || p.PivotY != 19 || planterFeet[i][1] != 424 {
			t.Fatal(i, p)
		}
	}
	if _, ok := PlanterFrame(2); ok {
		t.Fatal("should not map unknown planter")
	}
}
func abs(x float64) float64 { return math.Abs(x) }
func TestExactChromaKeyPreservesOrdinaryGreenAndAlpha(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	im.SetNRGBA(0, 0, greenKey)
	adjacent := color.NRGBA{62, 137, 73, 255}
	translucent := color.NRGBA{62, 137, 72, 254}
	im.SetNRGBA(1, 0, adjacent)
	im.SetNRGBA(2, 0, translucent)
	out := fountainMasked(im).(*image.NRGBA)
	if out.NRGBAAt(0, 0) != (color.NRGBA{}) || out.NRGBAAt(1, 0) != adjacent || out.NRGBAAt(2, 0) != translucent || im.NRGBAAt(0, 0) != greenKey {
		t.Fatal(out.Pix)
	}
}
func synthetic(t *testing.T, root, name string, w, h int) {
	t.Helper()
	p := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	im.SetNRGBA(0, 0, color.NRGBA{251, 13, 91, 255})
	if e = png.Encode(f, im); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
}
func TestBespokeSheetsOptionalAndIndependent(t *testing.T) {
	root := t.TempDir()
	synthetic(t, root, sheets[stalls].path, 192, 48)
	synthetic(t, root, sheets[signs].path, 96, 527) // all other sheets missing, sign mismatched
	a, n := Load(root)
	defer a.Close()
	if n != 1 || a.stalls[0] == nil || a.stalls[4] == nil || a.bulletin != nil || a.basin != nil || a.planters[0] != nil || a.bench != nil {
		t.Fatal(n)
	}
	for _, s := range sheets {
		synthetic(t, root, s.path, s.w, s.h)
	}
	all, n := Load(root)
	defer all.Close()
	if n != int(nSheets) || all.bulletin == nil || all.basin == nil || all.planters[1] == nil || all.wood[2] == nil {
		t.Fatal(n)
	}
	var none *Art
	if none.Stall(nil, 1, 1, 0, false) || all.Stall(nil, 1, 1, 0, true) || all.Stall(nil, 1, 1, 99, false) || a.Bulletin(nil, 1, 1, false) {
		t.Fatal("missing/high contrast has geometric fallback")
	}
	a.Close()
	if a.parent[stalls] != nil || a.stalls[0] != nil {
		t.Fatal("closed handles")
	}
}
