package itemart

import (
	"cozyfarm.local/golang/internal/farm"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestExactReviewedItemIconFrames(t *testing.T) {
	want := map[int][2]int{farm.Wheat: {0, 48}, farm.WheatSeed: {16, 48}, farm.Berry: {0, 176}, farm.BerrySeed: {16, 176}, farm.Melon: {96, 112}, farm.Pumpkin: {0, 96}, farm.PumpkinSeed: {16, 96}, farm.Sunflower: {0, 128}, farm.SunflowerSeed: {16, 128}, farm.Egg: {96, 16}, farm.Milk: {112, 144}, farm.Cheese: {96, 128}}
	found := 0
	for i := -1; i <= farm.NumItems; i++ {
		r, ok := Frame(i)
		p, mapped := want[i]
		if ok != mapped {
			t.Fatal(i, ok)
		}
		if !ok {
			continue
		}
		if r != image.Rect(p[0], p[1], p[0]+16, p[1]+16) || !r.In(image.Rect(0, 0, Width, Height)) {
			t.Fatal(r)
		}
		found++
	}
	if found != 12 {
		t.Fatal(found)
	}
}
func makePNG(t *testing.T, root string, w, h int) {
	t.Helper()
	p := filepath.Join(root, Sheet)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
}
func TestOptionalWrongSizeAndCorrectSyntheticIconSheet(t *testing.T) {
	dir := t.TempDir()
	a, n := Load(dir)
	a.Close()
	if n != 0 {
		t.Fatal(n)
	}
	makePNG(t, dir, 128, 193)
	a, n = Load(dir)
	a.Close()
	if n != 0 {
		t.Fatal(n)
	}
	makePNG(t, dir, 128, 192)
	a, n = Load(dir)
	defer a.Close()
	if n != 1 || a.frames[farm.WheatSeed] == nil || a.frames[farm.Cheese] == nil || a.frames[farm.MelonSeed] != nil || a.frames[farm.Hands] != nil {
		t.Fatal(n)
	}
	if a.Draw(nil, farm.Wheat, 5, 15, false) || a.Caption(nil, farm.Cheese, 0, 0, 50, 70, false) != 0 {
		t.Fatal("no false-positive draw")
	}
	a.Close()
	if a.parent != nil || a.frames[farm.WheatSeed] != nil {
		t.Fatal("cleanup")
	}
}
