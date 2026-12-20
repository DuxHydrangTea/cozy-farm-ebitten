package meadow

import (
	"image"
	"image/color"
	"os"
	"reflect"
	"testing"
)

func TestSparseAuthoredAccentOnly(t *testing.T) {
	b := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	s := image.NewNRGBA(image.Rect(0, 0, 256, 160))
	grass := color.NRGBA{28, 81, 57, 255}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			b.SetNRGBA(x, y, grass)
			for v := 0; v < 3; v++ {
				c := grass
				if (x+y+v)%8 == 0 {
					c = color.NRGBA{97, 119, 46, 255}
				}
				s.SetNRGBA((5+v)*16+x, 144+y, c)
			}
		}
	}
	for v := 0; v < 3; v++ {
		a := accents(s, b, v)
		if a == nil {
			t.Fatal(v)
		}
		n := 0
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				if a.NRGBAAt(x, y).A != 0 {
					n++
				}
			}
		}
		if n != 32 {
			t.Fatal("unexpected backdrop opacity", v, n)
		}
	}
	if accents(s, image.NewRGBA(b.Bounds()), 0) != nil || accents(nil, b, 0) != nil {
		t.Fatal("missing or incompatible artwork should be transparent")
	}
}
func TestPlacementWorldSpaceSparseStableAndDiverse(t *testing.T) {
	each := func(area int, r image.Rectangle) []Stamp {
		var a []Stamp
		Visit(area, r, func(v Stamp) { a = append(a, v) })
		return a
	}
	all := each(0, limits)
	if len(all) < 500 || len(all) > 1700 {
		t.Fatalf("inappropriate lawn density: %d", len(all))
	}
	if !reflect.DeepEqual(all, each(0, limits)) || reflect.DeepEqual(all, each(1, limits)) {
		t.Fatal("unstable or repeating maps")
	}
	sample := image.Rect(295, 235, 403, 317)
	counts := [3]int{}
	for _, v := range all {
		counts[v.Variant]++
	}
	for _, n := range counts {
		if n < 150 {
			t.Fatal(counts)
		}
	}
	var subset []Stamp
	for _, v := range all {
		if !sample.Intersect(image.Rect(v.X, v.Y, v.X+16, v.Y+16)).Empty() {
			subset = append(subset, v)
		}
	}
	if len(subset) == 0 || !reflect.DeepEqual(subset, each(0, sample)) {
		t.Fatal("viewport changes placement or empty hero lawn", subset)
	}
	if len(each(0, image.Rect(-50, -50, 0, 0))) != 0 {
		t.Fatal("outside world")
	}
}

// Opt-in, in-place decoding only: never export or take screenshots of source tiles.
func TestInstalledSeasonAccentFootprints(t *testing.T) {
	root := os.Getenv("COZY_MEADOW_INSPECT")
	if root == "" {
		t.Skip("opt-in installed local asset check")
	}
	tiles := decode(root)
	for season, row := range tiles {
		for v, im := range row {
			if im == nil {
				t.Fatalf("missing season %d variant %d", season+1, v+1)
			}
			n := 0
			for i := 3; i < len(im.Pix); i += 4 {
				if im.Pix[i] != 0 {
					n++
				}
			}
			if n != []int{31, 47, 58}[v] {
				t.Fatalf("wrong source detail for season %d variant %d: %d", season+1, v+1, n)
			}
		}
	}
}
