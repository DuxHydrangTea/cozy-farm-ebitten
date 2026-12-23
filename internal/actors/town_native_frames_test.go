package actors

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

// Native art is installed locally rather than distributed with the source.
// Test the actual same window used by GPU upload in all 252 walking/standing
// cells; this catches a clipped hat/tip/shadow even if the normal view is tiny.
func TestTownResidentNativePNGsRetainAlpha(t *testing.T) {
	root, err := os.OpenRoot(filepath.Join("..", "..", "assets"))
	if os.IsNotExist(err) {
		t.Skip("local art not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, v := range villagers {
		t.Run(v.name, func(t *testing.T) {
			if _, err := root.Stat(v.name); os.IsNotExist(err) {
				t.Skip("native resident sheet not installed")
			}
			im := readClip(root, v)
			if im == nil {
				t.Fatal("failed to decode expected native sheet")
			}
			for y := 0; y < strips; y++ {
				for x := 0; x < columns; x++ {
					p := image.Pt(x*cell, y*cell)
					bounds := image.Rectangle{Min: p, Max: p.Add(image.Pt(cell, cell))}
					keep := npcNativeFrame.Add(p)
					pixels := 0
					for j := bounds.Min.Y; j < bounds.Max.Y; j++ {
						for i := bounds.Min.X; i < bounds.Max.X; i++ {
							if im.RGBAAt(i, j).A != 0 {
								pixels++
								if !image.Pt(i, j).In(keep) {
									t.Fatalf("clipped nontransparent pixel at %v in frame %d,%d", image.Pt(i, j), x, y)
								}
							}
						}
					}
					if pixels == 0 {
						t.Fatalf("empty frame %d,%d", x, y)
					}
				}
			}
		})
	}
}
