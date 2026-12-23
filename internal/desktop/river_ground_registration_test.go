package desktop

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func groundAsset(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(path)))
	if os.IsNotExist(err) {
		t.Skip("optional native asset missing:", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

// Exercise the very same deterministic variants, native crop and draw pivot the
// player sees. Shadows are translucent: a shape in shadow fails this test.
func TestRiverRootsTouchVisibleTreePixels(t *testing.T) {
	defs := map[string]struct {
		name       string
		x, y, w, h int
	}{
		"oak": {"Big_Oak_Tree", 75, 9, 41, 63}, "young": {"Medium_Oak_Tree", 32, 0, 32, 48},
		"fruit": {"Big_Fruit_Tree", 34, 7, 27, 46}, "birch": {"Big_Birch_Tree", 33, 1, 30, 69},
		"spruce": {"Big_Spruce_tree", 78, 3, 36, 69},
	}
	checked := map[string]bool{}
	for _, o := range r.New().Objects {
		if o.Kind != r.Oak && o.Kind != r.Birch && o.Kind != r.Spruce {
			continue
		}
		g := o.TreeGround()
		if checked[g.Key] {
			continue
		}
		checked[g.Key] = true
		def := defs[g.Key]
		im := groundAsset(t, "Trees/"+def.name+".png")
		at := func(x, y int) uint32 {
			_, _, _, a := im.At(def.x+def.w/2-g.DrawDX+x, def.y+def.h-8-g.DrawDY+y).RGBA()
			return a
		}
		x := (g.Root.Min.X + g.Root.Max.X) / 2
		for y := g.Root.Min.Y; y < g.Root.Max.Y; y++ {
			if at(x, y) != 65535 {
				t.Errorf("%s grounded line outside opaque trunk at %d,%d", g.Key, x, y)
			}
		}
		if at(x, g.Root.Max.Y) == 65535 {
			t.Errorf("%s base still above its opaque root", g.Key)
		}
	}
	if len(checked) != len(defs) {
		t.Fatal("uncovered tree art", checked)
	}
}

func TestRiverSoleDirectlyUnderNativeBoots(t *testing.T) {
	im := groundAsset(t, "Player/Feet/Shoes_1_Brown.png")
	p := r.At(60, 92).Center()
	feet := r.PlayerContactPoints(p)
	// DrawPlayer translates by -(32,41); west mirrors the side-facing row.
	for row := 0; row < 6; row++ {
		for col := 0; col < 6; col++ {
			for _, mirror := range []bool{false, true} {
				if mirror && row%3 != 1 {
					continue
				}
				low := -1
				for y := 24; y < 50; y++ {
					for x := 16; x < 48; x++ {
						wx := x - 32
						if mirror {
							wx = 31 - x
						}
						if float64(wx) < feet[0].X-p.X || float64(wx) >= feet[1].X-p.X {
							continue
						}
						_, _, _, a := im.At(col*64+x, row*64+y).RGBA()
						if a == 65535 && y > low {
							low = y
						}
					}
				}
				gap := int(feet[0].Y-p.Y) + 41 - (low + 1)
				if gap < 0 || gap > 1 {
					t.Fatalf("row %d col %d mirrored %v: sole not below shoes, gap %d", row, col, mirror, gap)
				}
			}
		}
	}
}

// Measure the exact 48/70px source crops used in the renderer, rather than
// assuming placement width equals the visible facade. Translucent shadow
// never extends the registered front or side.
func TestRiverBuildingFacadesRegisteredToNativeArt(t *testing.T) {
	for _, c := range []struct {
		k          r.Kind
		file       string
		x, y, w, h int
	}{
		{r.House, "Buildings/Buildings/Houses/Wood/House_1_Wood_Base_Red.png", 13, 1, 70, 114},
		{r.Shed, "Buildings/Buildings/Unique_Buildings/Shed/Shed_Base_Red.png", 13, 6, 70, 92},
		{r.Stall, "Buildings/Buildings/Unique_Buildings/Stalls/Market_Stalls.png", 0, 0, 48, 48},
	} {
		im := groundAsset(t, c.file)
		o := r.Object{Kind: c.k, Foot: r.At(55, 126)}
		s := r.New()
		s.Objects = append(s.Objects, o)
		var foot image.Rectangle
		s.CollisionRects(len(s.Objects)-1, func(q image.Rectangle) bool {
			a := o.Anchor()
			foot = q.Sub(image.Pt(int(a.X), int(a.Y)))
			return false
		})
		left, right, front := c.w, -1, -1
		for yy := c.h - 8; yy < c.h; yy++ {
			for xx := 0; xx < c.w; xx++ {
				_, _, _, alpha := im.At(c.x+xx, c.y+yy).RGBA()
				if alpha != 65535 {
					continue
				}
				if yy == c.h-8 {
					left = min(left, xx)
					right = max(right, xx)
				}
				front = max(front, yy)
			}
		}
		if foot.Min.X != left-c.w/2 || foot.Max.X != right+1-c.w/2 || foot.Max.Y != 8-c.h+front+1 {
			t.Fatalf("kind %d: rendered sides/front %d %d %d, but shape %v", c.k, left, right, front, foot)
		}
	}
}
