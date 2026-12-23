package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestTownInlayUsesAuthoredRegionOrPaving(t *testing.T) {
	dir := t.TempDir()
	p := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	expected := color.NRGBA{R: 17, G: 180, B: 61, A: 255}
	for y := 0; y < 16; y++ {
		for x := 16; x < 32; x++ {
			p.SetNRGBA(x, y, expected)
		}
	}
	file, err := os.Create(filepath.Join(dir, "stones.png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, p)
	if cl := file.Close(); err != nil || cl != nil {
		t.Fatalf("fixture: %v, %v", err, cl)
	}
	art, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer art.Close()
	in := c.TownInlay{Asset: "stones.png", Source: [4]int{16, 0, 16, 16}}
	tile := townInlayImage(art, &in)
	if tile == nil || tile.Bounds() != image.Rect(0, 0, 16, 16) || tile.NRGBAAt(0, 0) != expected || tile.NRGBAAt(15, 15) != expected {
		t.Fatal("wrong sampled plaza region")
	}
	if townInlayImage(art, nil) != nil {
		t.Fatal("absent table must use paving")
	}
	in.Source[0] = 17
	if townInlayImage(art, &in) != nil {
		t.Fatal("read outside sheet")
	}
	in.Source[0] = 0
	in.Asset = "missing.png"
	if townInlayImage(art, &in) != nil {
		t.Fatal("missing optional art must use paving")
	}
}
