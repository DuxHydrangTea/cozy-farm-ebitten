package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestRiverTreeStageVisualRegistration(t *testing.T) {
	seen := make(map[string]bool)
	a := world.Vec{X: 641, Y: 481}
	for _, s := range riverTreeStageArtTable {
		v, ok := riverTreeStageVisual(s.species, s.stage)
		if !ok || v != s.visual || seen[v.key] {
			t.Fatalf("invalid visual: %+v", s)
		}
		seen[v.key] = true
		x, y := v.origin(a, 301, 250)
		if x+v.pivotX != 340 || y+v.pivotY != 231 || v.pin <= 0 || v.pin >= v.pivotY || v.pivotY >= s.source[3] || v.pivotX < 0 || v.pivotX >= s.source[2] {
			t.Fatal("bad pivot or stationary root", s)
		}
	}
	for _, s := range []string{"tree.oak-young", "tree.fruit", ""} {
		if _, ok := riverTreeStageVisual(s, 0); ok {
			t.Fatal("natural or unknown stage eligible", s)
		}
	}
	for _, stage := range []int{-1, 3} {
		if _, ok := riverTreeStageVisual("tree.oak", stage); ok {
			t.Fatal("unknown stage", stage)
		}
	}
	if specs := riverTreeStageSpriteSpecs(); len(specs) != 6 {
		t.Fatal("need exactly six new art entries", specs)
	} else {
		specs[0].ID = "external-edit"
		if riverTreeStageSpriteSpecs()[0].ID == "external-edit" {
			t.Fatal("mutable stage table")
		}
	}
}
func TestRiverTreeMatureVisualMatchesCurrentFarm(t *testing.T) {
	for _, s := range riverTreeStageArtTable {
		if s.stage != 2 {
			continue
		}
		kind := r.Oak
		if s.species == "tree.birch" {
			kind = r.Birch
		} else if s.species == "tree.spruce" {
			kind = r.Spruce
		}
		o := r.Object{Kind: kind, TypeID: s.species, Foot: r.At(30, 40)}
		got := riverTreeLegacyVisual(o, s.source[2], s.source[3])
		if got != s.visual {
			t.Fatalf("mature placement moved: %s got %+v want %+v", s.species, got, s.visual)
		}
		tr := o.TreeGround()
		a := o.Anchor()
		x, y := got.origin(a, 301, 200)
		if x != int(a.X)-301+tr.DrawDX-s.source[2]/2 || y != int(a.Y)-200+r.Tile/2+tr.DrawDY-s.source[3] {
			t.Fatal("legacy origin changed", s.species)
		}
	}
}

// Opt-in real pack proof; no paid pixels are embedded in the repository.
// An explicitly supplied root must contain each sheet, not skip failures.
func TestRiverTreeStageArtOriginalPixels(t *testing.T) {
	root := os.Getenv("COZY_TREE_ART_ROOT")
	explicit := root != ""
	if !explicit {
		root = filepath.Join("..", "..", "assets")
	}
	for _, s := range riverTreeStageArtTable {
		t.Run(s.visual.key, func(t *testing.T) {
			f, err := os.Open(filepath.Join(root, filepath.FromSlash(s.path)))
			if os.IsNotExist(err) && !explicit {
				t.Skip("optional local pack absent", s.path)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			im, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			b := s.source
			crop := image.Rect(b[0], b[1], b[0]+b[2], b[1]+b[3])
			if !crop.In(im.Bounds()) {
				t.Fatal("crop escaped sheet", crop, im.Bounds())
			}
			// Frame 1 only (first and third atlas cells are separate pieces).
			w := im.Bounds().Dx() / 3
			cell := image.Rect(w, 0, w*2, im.Bounds().Dy())
			if !crop.In(cell) {
				t.Fatal("crop outside upright cell", crop, cell)
			}
			var visible image.Rectangle
			opaqueBottom := -1
			for y := cell.Min.Y; y < cell.Max.Y; y++ {
				for x := cell.Min.X; x < cell.Max.X; x++ {
					_, _, _, a := im.At(x, y).RGBA()
					if a > 0 {
						visible = visible.Union(image.Rect(x, y, x+1, y+1))
					}
					if a == 65535 {
						opaqueBottom = max(opaqueBottom, y)
					}
				}
			}
			if visible != crop {
				t.Fatalf("crop not exact: %v want %v", crop, visible)
			}
			if opaqueBottom != crop.Min.Y+s.visual.pivotY-1 {
				t.Fatalf("opaque contact differs: got %d want %d", opaqueBottom, crop.Min.Y+s.visual.pivotY-1)
			}
			if s.visual.pin <= 0 || s.visual.pin >= s.visual.pivotY {
				t.Fatal("invalid stationary root band")
			}
		})
	}
}
