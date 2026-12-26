package desktop

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPenDecorUsesExistingAtlasAndLeavesGateClear(t *testing.T) {
	atlas := image.Rect(0, 0, 48, 80)
	for _, k := range []r.Kind{r.Barn, r.Coop} {
		o := r.Object{Kind: k, Foot: r.At(60, 110)}
		if !r.GateCell(o, o.Foot) || r.PenRailPresent(o, o.Foot) || !riverPenDirt(k, 0, 0) || !riverPenDirt(k, 1, 0) {
			t.Fatalf("%v: no continuous path through the existing gate", k)
		}
		for _, p := range riverPenProps(k) {
			if p.x > -16 && p.x < 16 && p.y >= -32 {
				t.Fatalf("%v: prop in entry corridor: %+v", k, p)
			}
		}
		for dr := -3; dr <= 1; dr++ {
			for dc := -2; dc <= 2; dc++ {
				if !riverPenDirt(k, dr, dc) {
					continue
				}
				parts := landground.Neighborhood(func(x, y int) bool { return riverPenDirt(k, dr+y, dc+x) })
				for _, p := range parts {
					if !image.Rect(p.X, p.Y, p.X+8, p.Y+8).In(atlas) {
						t.Fatalf("%v: source outside atlas at %v", k, p)
					}
				}
			}
		}
	}
}

func TestRiverPenEggNestsReflectOnlyCurrentEggGoods(t *testing.T) {
	coop := r.Object{Kind: r.Coop, LegacyGoods: 2, Feed: 3, Herd: []r.Animal{{Goods: 0}, {Goods: 0}}}
	if n := riverPenEggNests(coop); n != 0 {
		t.Fatal("feed or old goods showed eggs", n)
	}
	coop.Herd[0].Goods = 2
	before := append([]r.Animal(nil), coop.Herd...)
	if n := riverPenEggNests(coop); n != 2 {
		t.Fatal("available eggs did not show", n)
	}
	if !reflect.DeepEqual(before, coop.Herd) {
		t.Fatal("render count mutated the herd")
	}
	coop.Herd[1].Goods = 4
	if n := riverPenEggNests(coop); n != 3 {
		t.Fatal("more nests than the three anchor points", n)
	}
	coop.Kind = r.Barn
	if n := riverPenEggNests(coop); n != 0 {
		t.Fatal("barn milk showed as eggs", n)
	}
}

func TestRiverPenDecorRespectsAdjacentObjectsAndSoil(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	owner := -1
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			owner = i
			break
		}
	}
	if owner < 0 {
		t.Fatal("starter coop missing")
	}
	o := s.Objects[owner]
	if !g.penVisualCell(o.Foot, owner) || g.penVisualCell(o.Foot, owner+1) {
		t.Fatal("pen should not draw over a neighboring object's reserved cell")
	}
	s.Fields[o.Foot.ID()] = r.Plot{}
	if g.penVisualCell(o.Foot, owner) {
		t.Fatal("pen decor covers a field")
	}
}

// Synthetic sheets verify exact dimensions/crops and optional-art fallback.
// This is not a visual review of the owner's licensed PNGs.
func TestRiverPenDecorOptionalSheets(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Outdoor decoration"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, w, h int) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, "Outdoor decoration", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	g := &riverGame{art: map[string]*e.Image{}, artSourcePaths: map[string]string{}}
	g.loadRiverPenDecor(root)
	if len(g.art) != 0 {
		t.Fatal("missing optional sheets created fake art")
	}
	write("Water_Troughs.png", 96, 32)
	write("Nests.png", 48, 63) // rejected, not silently cropped from bad sheet
	g.loadRiverPenDecor(root)
	im := g.art[riverPenTrough]
	if im == nil || im.Bounds().Dx() != 32 || im.Bounds().Dy() != 16 || g.art[riverPenEggNest] != nil {
		t.Fatal("invalid optional frame contract")
	}
	write("Nests.png", 48, 64)
	g.loadRiverPenDecor(root)
	nest := g.art[riverPenEggNest]
	if nest == nil || nest.Bounds().Dx() != 16 || nest.Bounds().Dy() != 16 ||
		g.artSourcePaths[riverPenEggNest] != "Outdoor decoration/Nests.png" {
		t.Fatal("verified nest frame not loaded")
	}
}
