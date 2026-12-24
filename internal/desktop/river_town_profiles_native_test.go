package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Compare complete native atlas variant vs the published frame. Count every
// nontransparent pixel, including shadows, on all edges (not just corners).
func TestTownLocalBuildingAndStallSilhouettes(t *testing.T) {
	reg, e := c.Bundled()
	if e != nil {
		t.Fatal(e)
	}
	count, pixels := 0, 0
	old := map[string]bool{"town.timber": false, "town.stone-hall": false, "town.inn": false, "town.forge": false, "town.fisher": false, "town.limestone": false, "town.mews": false, "town.glasshouse": false, "town.stall-red": false, "town.stall-green": false, "town.stall-blue": false}
	for _, p := range reg.Town.Art {
		if !strings.HasPrefix(p.Asset, "Buildings/Buildings/") {
			continue
		}
		f, e := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(p.Asset)))
		if os.IsNotExist(e) {
			t.Skip("licensed native town atlas unavailable")
		}
		if e != nil {
			t.Fatal(e)
		}
		im, e := png.Decode(f)
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
		q := p.Source
		box := image.Rect(q[0], q[1], q[0]+q[2], q[1]+q[3])
		variant := im.Bounds()
		switch filepath.Base(p.Asset) {
		case "GreenHouse_Wood.png":
			variant = image.Rect((q[0]/96)*96, 0, (q[0]/96+1)*96, 128)
		case "Market_Stalls.png":
			variant = image.Rect((q[0]/48)*48, 0, (q[0]/48+1)*48, 48)
		}
		if !variant.In(im.Bounds()) || !box.In(variant) {
			t.Fatalf("%s: source %v outside native variant %v", p.ID, box, variant)
		}
		used, lost := 0, 0
		for y := variant.Min.Y; y < variant.Max.Y; y++ {
			for x := variant.Min.X; x < variant.Max.X; x++ {
				_, _, _, a := im.At(x, y).RGBA()
				if a == 0 {
					continue
				}
				used++
				if !image.Pt(x, y).In(box) {
					lost++
				}
			}
		}
		if used == 0 || lost != 0 {
			t.Errorf("%s: %d/%d nontransparent pixels outside crop %v", p.ID, lost, used, box)
		}
		if _, legacy := old[p.ID]; legacy {
			old[p.ID] = true
		}
		pixels += used
		count++
	}
	for id, ok := range old {
		if !ok {
			t.Fatalf("missing one of the eleven required original structures: %s", id)
		}
	}
	t.Logf("all %d native structure frames: %d nontransparent source pixels checked", count, pixels)
}
