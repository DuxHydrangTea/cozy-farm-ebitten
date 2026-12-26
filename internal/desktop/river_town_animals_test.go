package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestYardSourceNativeFeetAndWalkingFrames(t *testing.T) {
	dir := os.Getenv("COZY_QA_ASSETS")
	if dir == "" {
		dir = filepath.Join("..", "..", "assets")
	}
	root, e := os.OpenRoot(dir)
	if os.IsNotExist(e) {
		t.Skip("owner art not installed")
	}
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	for _, l := range c.Active().TownAnimals.Looks {
		sources, err := yardLookSources(l, func(k yardSheetKey) image.Image { return localart.ReadPNG(root, k.asset, k.sheet[0], k.sheet[1]) })
		if err != nil {
			if l.Optional {
				t.Logf("optional %s not installed: %v", l.ID, err)
				continue
			}
			t.Fatal(err)
		}
		for key, clip := range l.Clips {
			src := sources[key]
			im := localart.ReadPNG(root, src.asset, src.sheet[0], src.sheet[1])
			for i := range clip.Count {
				if !yardNativeFrame(im, l.Size, clip.Row, i) {
					t.Fatal("empty native frame", l.ID, clip.Row, i)
				}
				// The lowest solid pixel of the actual source must stay by the authored
				// sort/contact pivot across every gait, rest and turn; ignore alpha shadow.
				bottom := -1
				for y := 0; y < l.Size; y++ {
					for x := 0; x < l.Size; x++ {
						_, _, _, a := im.At(i*l.Size+x, clip.Row*l.Size+y).RGBA()
						if a > 180*257 {
							bottom = y
						}
					}
				}
				gap := l.Pivot[1] - (bottom + 1)
				if l.Stride != "" && (gap < -2 || gap > 3) {
					t.Fatal(l.ID, clip.Row, i, "ground-pivot discrepancy", gap)
				}
			}
		}
	}
}
func TestYardContactOrderAcrossPlayerAndForeground(t *testing.T) {
	var f r.YardFrame
	f.Count = 3
	f.Poses[0].Y = 16
	f.Poses[1].Y = 49
	f.Poses[2].Y = 32
	layers := townYardLayers([]townLayer{{y: 20, sign: true}, {y: 32, player: true}, {y: 48, boundary: true}}, f)
	if len(layers) != 6 || !layers[0].yard || !layers[1].sign || !layers[2].yard || !layers[3].player || !layers[4].boundary || !layers[5].yard {
		t.Fatal(layers)
	}
}
