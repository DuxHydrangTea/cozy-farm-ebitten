package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"math"
	"testing"
)

func TestWindLocalCoherenceAndAnchoring(t *testing.T) {
	var w riverWind
	w.init(rc.Active())
	high := 0.
	diff := 0.
	for i := 0; i < 540; i++ {
		w.begin(i, .3)
		a := w.field(i, 100, 100)
		b := w.field(i, 115, 104)
		if a != w.field(i, 100, 100) || math.Abs(a) > 1.13 {
			t.Fatal(a)
		}
		high = max(high, math.Abs(a))
		diff += math.Abs(a - b)
	}
	if high < .7 || diff == 0 || diff/540 > .30 {
		t.Fatal(high, diff/540)
	}
	p := w.cfg.Tree
	pin := windPin(windSilhouette{top: 5, bottom: 60}, p)
	if pin > 40 || pin < 25 {
		t.Fatal("unanchored trunk", pin)
	}
	w.mute = true
	if w.strength(p, 11, 12) != 0 {
		t.Fatal("disabled")
	}
}
func TestWindFoliageRegistrationAndLeafLifetime(t *testing.T) {
	var w riverWind
	w.init(rc.Active())
	im := image.NewNRGBA(image.Rect(0, 0, 32, 40))
	for y := 3; y < 33; y++ {
		for x := 3; x < 28; x++ {
			im.Set(x, y, color.White)
		}
	}
	b := im.Bounds()
	w.remember("oak", im, b)
	s := w.shapes[brushShapeID{"oak", b}]
	if _, _, _, a := im.At(s.emit.X, s.emit.Y).RGBA(); a == 0 {
		t.Fatal("emits from transparent canopy")
	}
	live := e.NewImage(32, 40)
	defer live.Deallocate()
	x, y := 61, 39
	l := w.cfg.Leaves
	start := l.Interval - int(windSeed(x+7, y+11)%uint32(l.Interval))
	w.begin(start, 0)
	first, ok := w.leafFor("oak", live, x, y, 0, 0)
	if !ok || first.age != 0 || first.alpha != 0 {
		t.Fatal(first, ok)
	}
	w.begin(start+45, 0)
	v, ok := w.leafFor("oak", live, x, y, 0, 0)
	v2, _ := w.leafFor("oak", live, x, y, 0, 0)
	if !ok || v != v2 || v.alpha <= 0 || v.y <= first.y {
		t.Fatal("drift invalid", v)
	}
	if _, ok := w.leafFor("oak", live, x, y, 5000, 5000); ok {
		t.Fatal("offscreen leaf")
	}
	if _, ok := w.leafFor("pot", live, x, y, 0, 0); ok {
		t.Fatal("planter shedding")
	}
	for i := 0; i < 30; i++ {
		v.rank = uint32(i)
		w.offer(v)
	}
	if w.n != l.Max {
		t.Fatal("unbounded budget")
	}
	w.begin(start+l.Life, 0)
	if w.n != 0 {
		t.Fatal("alive pool survived")
	}
	if _, ok := w.leafFor("oak", live, x, y, 0, 0); ok {
		t.Fatal("expired leaf remained")
	}
}
func BenchmarkRiverWind500VisiblePlants(b *testing.B) {
	var w riverWind
	w.init(rc.Active())
	p := w.cfg.Grass
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		w.begin(n, 0)
		v := 0.
		for i := 0; i < 500; i++ {
			v += w.strength(p, i*7, i*2)
		}
		if math.IsNaN(v) {
			b.Fatal(v)
		}
	}
}

func TestWindNativeLeavesReflectSourceTreeSpecies(t *testing.T) {
	var w riverWind
	w.init(rc.Active())
	for species, want := range map[string]string{
		"tree.oak": "leaf.oak", "tree.oak-young": "leaf.oak", "tree.birch": "leaf.birch",
		"tree.fruit": "leaf.oak", "tree.spruce": "leaf.needle",
	} {
		if got := w.speciesLeaf[species]; got != want {
			t.Errorf("%s particle = %q, want registered asset %q", species, got, want)
		}
	}
	for _, key := range []string{"pot", "town.gold-blooms", "town.green-shrub"} {
		if w.reg[key].leaf != "" {
			t.Errorf("non-tree source %s unexpectedly sheds", key)
		}
	}
}
