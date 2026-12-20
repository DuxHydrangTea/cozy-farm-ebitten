package landground

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func fixturePNG(t *testing.T, root, name string, src image.Image) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	e = png.Encode(f, src)
	closeErr := f.Close()
	if e != nil {
		t.Fatal(e)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
func TestFourSeasonOptionalAuthoredRoadDecodeAndInk(t *testing.T) {
	root := t.TempDir()
	tan := color.NRGBA{R: 164, G: 92, A: 255}
	fixturePNG(t, root, "Tiles/Grass/Path_Middle.png", solid(16, 16, tan))
	for k := 1; k <= 4; k++ {
		grass := color.NRGBA{G: 40 + uint8(k*12), B: 26 + uint8(k*25), A: 255}
		accent := color.NRGBA{R: 90, G: 22 + uint8(k*25), B: 44, A: 255}
		fixturePNG(t, root, fmt.Sprintf("Tiles/Grass/Grass_%d_Middle.png", k), solid(16, 16, grass))
		sheet := solid(256, 160, tan)
		sheet.SetNRGBA(0, 80, grass)
		sheet.SetNRGBA(47, 127, grass)
		for x := 16; x < 32; x++ {
			sheet.SetNRGBA(x, 81, accent)
		}
		fixturePNG(t, root, fmt.Sprintf("Tiles/Grass/Grass_Tiles_%d.png", k), sheet)
	}
	marks := solid(48, 16, tan)
	for k := 0; k < 3; k++ {
		draw.Draw(marks, image.Rect(k*16+3, 1, k*16+7, 10), image.NewUniform(color.NRGBA{R: 93, G: 58, A: 255}), image.Point{}, draw.Src)
	}
	fixturePNG(t, root, "Tiles/Grass/Path_Decoration.png", marks)
	fixturePNG(t, root, "Tiles/Pavement_Tiles.png", solid(144, 128, color.NRGBA{R: 22, G: 47, A: 255}))
	fixturePNG(t, root, "Tiles/Water/Water_Stone_Tile_1.png", solid(48, 80, color.NRGBA{R: 62, G: 137, B: 72, A: 255}))
	fixturePNG(t, root, "Outdoor decoration/Outdoor_Decor_Animations/Other_Animations/Fountain_Anim.png", solid(256, 48, color.NRGBA{B: 115, A: 255}))
	a := Load(root)
	roles := a.Roles()
	if roles.Seasonal != ([4]bool{true, true, true, true}) || !roles.Basin || !roles.Pavement || !roles.Jet || !roles.PathMarks {
		t.Fatal(roles)
	}
	for k := 0; k < 4; k++ {
		p := a.Roads(world.Farm, k)
		if p == nil {
			t.Fatal(k)
		}
		// Farmhouse's middle tile at the north edge: verified source row 5
		// reaches the camera without guessing a frame or replacing other seasons.
		c, r := 15, 18
		g := roadGrid(world.Farm)
		q := g.quarter(c, r, 0, 0)
		if q.Min != image.Pt(16, 80) {
			t.Fatal("non-top edge fixture", q)
		}
		expect := color.NRGBA{R: 90, G: 22 + uint8((k+1)*25), B: 44, A: 255}
		if got := pixel(p, c*16, r*16+1); got != expect {
			t.Fatalf("season %d did not use its exact installed source: %#v", k, got)
		}
		if got := pixel(p, 1410, 512); got != (color.NRGBA{R: 22, G: 47, A: 255}) {
			t.Fatal("pavement layer missed")
		}
	}
}
