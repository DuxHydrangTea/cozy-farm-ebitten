package desktop

import (
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestNativeGrassOverlapKeepsAllFourEdgesAndInterior(t *testing.T) {
	dir := filepath.Join("..", "..", "assets")
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		t.Skip("licensed native art not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	q := &c.TownGrassOverlap{Asset: "Tiles/Grass/Grass_Tiles_3.png", Source: [4]int{0, 0, 48, 80}}
	donor, err := townGrassOverlapSource(root, q)
	if err != nil {
		t.Fatal(err)
	}
	opaquePath := *q
	opaquePath.Source[1] = 80
	if _, err = townGrassOverlapSource(root, &opaquePath); err == nil {
		t.Fatal("opaque dirt-backed atlas must not cover paving")
	}
	p := &townFloorPaint{grass: donor}
	layout := []string{"###", "###", "###"}
	composite := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for y := range 3 {
		for x := range 3 {
			dst := image.Rect(x*16, y*16, (x+1)*16, (y+1)*16)
			tile := p.nativeGrassTile(nativeGroundMask(layout, x, y))
			draw.Draw(composite, dst, tile, image.Point{}, draw.Src)
		}
	}
	// Complete native 3x3 road must reproduce the actual whole donor (not a
	// rectangular green stroke or a vaguely similar random grass sprite).
	for y := range 48 {
		for x := range 48 {
			if have, want := composite.NRGBAAt(x, y), donor.NRGBAAt(x, y); have != want {
				t.Fatalf("native 3x3 edge mismatch at (%d,%d): %v vs %v", x, y, have, want)
			}
		}
	}
	for b := range 256 {
		mask := townFloorMask(b)
		for _, inset := range []int{0, 4} {
			for q, src := range grassQuarterSources(mask, inset) {
				// The narrow correction must never bleed a neighbouring
				// atlas row, transparent unused gutter or different source.
				bounds := image.Rect(0, 0, 48, 48)
				if cobbleQuarters(mask)[q].Y >= 48 {
					bounds = image.Rect(0, 48, 32, 80)
				}
				if !image.Rect(src.X, src.Y, src.X+8, src.Y+8).In(bounds) {
					t.Fatalf("grass donor bleeds template %d %d %v inset %d", b, q, src, inset)
				}
			}
		}

		im := p.nativeGrassTile(mask)
		visible, clear, someStone := 0, 0, 0
		for y := range 16 {
			for x := range 16 {
				if im.NRGBAAt(x, y).A < 255 {
					someStone++
				}
				switch im.NRGBAAt(x, y).A {
				case 0:
					clear++
				default:
					visible++
				}
			}
		}
		if b == 255 && visible != 0 {
			t.Fatal("grass speckles in filled stones")
		}
		if b != 255 && (visible == 0 || someStone == 0) {
			t.Fatalf("grass edge invisible or blanket on mask %08b: %d visible %d clear %d stone", b, visible, clear, someStone)
		}
		for i := 0; i < 4; i++ {
			dx, dy := 2*(i%2)-1, 2*(i/2)-1
			if mask.has(dx, 0) && mask.has(0, dy) && !mask.has(dx, dy) {
				src := image.Pt(16-8*(i%2), 64-8*(i/2))
				dst := image.Pt(8*(i%2), 8*(i/2))
				for y := range 8 {
					for x := range 8 {
						if im.NRGBAAt(dst.X+x, dst.Y+y) != donor.NRGBAAt(src.X+x, src.Y+y) && im.NRGBAAt(dst.X+x, dst.Y+y) != donor.NRGBAAt(src.X+x-4*dx, src.Y+y-4*dy) {
							t.Fatalf("concave quarter lost donor %d %d", b, i)
						}
					}
				}
			}
		}
	}
}

func TestTownGrassOverlayMatchesOnlyMeadowNotOtherPaving(t *testing.T) {
	twn := &c.TownSpec{Rows: 8, Cols: 8, FloorMaterials: []c.TownFloorMaterial{{ID: "cobble"}, {ID: "plaza"}, {ID: "custom"}}, Ground: []c.TownPatch{
		{Kind: "cobble", Rect: [4]int{2, 2, 4, 4}},
		{Kind: "plaza", Rect: [4]int{1, 2, 1, 2}},
		{Kind: "road", Rect: [4]int{2, 1, 1, 1}},
		{Kind: "custom", Rect: [4]int{1, 1, 1, 1}},
	}}
	var g townGroundCache
	g.resolve(twn)
	// Deliberately no open_to declarations; different pavement alone is
	// not grass. This is independent of the actual stone-join predicate.
	p := r.At(2, 2)
	m := g.grassOverlapMaskAt(p)
	if !m.has(-1, 0) || !m.has(0, -1) || !m.has(-1, -1) {
		t.Fatal("nonmeadow joins gained a grass divider", m)
	}
	if m.has(-1, 1) {
		t.Fatal("actual grass corner masked", m)
	}
	if got := g.grassOverlapMaskAt(r.At(3, 3)); got != 255 {
		t.Fatal("interior stone should stay unaltered", got)
	}
}

func TestTownGrassOverlayDoesNotInventMeadowOutsideMapOrOnWater(t *testing.T) {
	twn := &c.TownSpec{Rows: 8, Cols: 9, FloorMaterials: []c.TownFloorMaterial{{ID: "cobble"}}, Ground: []c.TownPatch{
		{Kind: "cobble", Rect: [4]int{0, 0, 8, 9}},
	}}
	var g townGroundCache
	g.resolve(twn)
	for _, p := range []r.Cell{r.At(0, 0), r.At(0, 8), r.At(7, 0), r.At(7, 8), r.At(0, 4), r.At(3, 0)} {
		if got := g.grassOverlapMaskAt(p); got != 255 {
			t.Fatalf("edge invented nonexisting grass at %v: %d", p, got)
		}
	}
	// The bundled pond contains real wet cells whose backing is meadow.
	// Its actual water mask must win over the backing for grass edges.
	reg, err := c.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	g.resolve(&reg.Town)
	witnessed := 0
	for _, b := range reg.Town.WaterPatches {
		for y := b[0]; y < b[0]+b[2]; y++ {
			for x := b[1]; x < b[1]+b[3]; x++ {
				if reg.Town.GroundAt(y, x) != "grass" {
					t.Fatal("actual pond not grass-backed")
				}
				for _, d := range []r.Cell{r.At(-1, 0), r.At(1, 0), r.At(0, -1), r.At(0, 1)} {
					dry := r.At(y-d.Row, x-d.Col)
					if _, wet := reg.Town.WaterMask(dry.Row, dry.Col); wet {
						continue
					}
					if !g.grassOverlapMaskAt(dry).has(d.Col, d.Row) {
						t.Fatalf("invented grass overlay against pond at %v", dry)
					}
					witnessed++
				}
			}
		}
	}
	if witnessed == 0 {
		t.Fatal("no live pond bank verified")
	}
}
