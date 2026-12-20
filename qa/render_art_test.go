package qa_test

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func runSyntheticArt(t *testing.T, scratch string, base image.Image, run func(bool, string, ...string) string) {
	t.Helper()
	// Deliberately geometric calibration swatches; never read any external or commercial artwork.
	root := filepath.Join(scratch, "our-generated-rectangles")
	marks := []color.RGBA{{13, 221, 247, 255}, {218, 13, 191, 255}, {240, 127, 18, 255}}
	paths := []string{"Player/Player_Base/Player_Base_animations.png", "Player/Legs/Farmer_Pants/Farmer_Pants_1_Blue.png", "Player/Chest/OG_Shirt/Shirt_1_Green.png"}
	write := func(i int) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(paths[i]))
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		im := image.NewPaletted(image.Rect(0, 0, 576, 3584), color.Palette{color.Transparent, marks[i]})
		for row := 0; row < 6; row++ {
			for col := 0; col < 6; col++ {
				for y := 15 + i*7; y < 21+i*7; y++ {
					for x := 27; x < 37; x++ {
						im.SetColorIndex(col*64+x, row*64+y, 1)
					}
				}
			}
		}
		out, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if e := png.Encode(out, im); e != nil {
			out.Close()
			t.Fatal(e)
		}
		if e := out.Close(); e != nil {
			t.Fatal(e)
		}
	}
	read := func(label string) image.Image {
		t.Helper()
		p := filepath.Join(scratch, label+".png")
		run(true, "", "--smoke", "--assets", root, "--capture", p)
		f, e := os.Open(p)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		im, e := png.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		return im
	}
	write(0)
	write(1)
	incomplete := read("generated-player-missing-shirt")
	// Missing an essential overlay: full fallback, not a partially rendered player.
	if incomplete.Bounds() != base.Bounds() {
		t.Fatal("fallback size changed")
	}
	for y := 0; y < base.Bounds().Dy(); y++ {
		for x := 0; x < base.Bounds().Dx(); x++ {
			if base.At(x, y) != incomplete.At(x, y) {
				t.Fatalf("missing essential shirt failed pixel-exact fallback at %d,%d", x, y)
			}
		}
	}
	write(2)
	complete := read("generated-player-three-layers")
	sizes := complete.Bounds().Size()
	counts := [3]int{}
	for y := sizes.Y/2 - 100; y < sizes.Y/2+20; y++ {
		for x := sizes.X/2 - 70; x < sizes.X/2+70; x++ {
			c := color.RGBAModel.Convert(complete.At(x, y)).(color.RGBA)
			for i, m := range marks {
				if c == m {
					counts[i]++
				}
			}
		}
	}
	for i, n := range counts {
		if n < 12 {
			t.Fatalf("missing native player swatch %d; center counts %v", i, counts)
		}
	}
	t.Logf("native synthetic actor layer marker pixels %v; missing-shirt fallback pixel exact", counts)
}
