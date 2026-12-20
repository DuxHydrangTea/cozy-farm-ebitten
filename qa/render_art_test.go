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
	read := func(label string, art bool) image.Image {
		t.Helper()
		p := filepath.Join(scratch, label+".png")
		args := []string{"--smoke", "--smoke-scene", "weather-clear", "--capture", p}
		if art {
			args = append(args, "--assets", root)
		}
		run(true, "", args...)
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
	// Ordinary Farm day one now correctly renders an amber dawn. For calibration
	// use real, unmodified midday rendering on the same synthetic position on all
	// three shots. Never introduce an option to disable world grading.
	base = read("calibration-player-noon", false)
	incomplete := read("generated-player-missing-shirt", true)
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
	complete := read("generated-player-three-layers", true)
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

// Compare a real herd scene drawn with test-only colour rectangles, against
// the same camera without local art. Nothing is read from the user's asset path.
func runSyntheticLivestock(t *testing.T, scratch string, run func(bool, string, ...string) string) {
	t.Helper()
	root := filepath.Join(scratch, "generated-animal-colors")
	markers := []color.RGBA{{25, 231, 203, 255}, {241, 15, 169, 255}}
	for i, s := range []struct {
		species string
		h       int
	}{{"Chicken", 512}, {"Duck", 640}} {
		dir := filepath.Join(root, "Animals", s.species)
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		im := image.NewPaletted(image.Rect(0, 0, 256, s.h), color.Palette{color.Transparent, markers[i]})
		for row := 0; row < s.h/32; row++ {
			for col := 0; col < 8; col++ {
				for y := 10; y < 19; y++ {
					for x := 13; x < 20; x++ {
						im.SetColorIndex(col*32+x, row*32+y, 1)
					}
				}
			}
		}
		out, e := os.OpenFile(filepath.Join(dir, s.species+"_01.png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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
	path := filepath.Join(scratch, "generated-herd-chicken-and-duck.png")
	run(true, "", "--smoke", "--smoke-scene", "herd", "--assets", root, "--capture", path)
	file, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	im, e := png.Decode(file)
	if e != nil {
		t.Fatal(e)
	}
	if im.Bounds().Dx() != 960 {
		t.Fatal("unexpected herd viewport")
	}
	for i, expected := range []int{3, 1} {
		counts := 0
		blobs := 0
		gap := 10
		for x := 0; x < im.Bounds().Dx(); x++ {
			col := 0
			for y := 70; y < 480; y++ {
				if color.RGBAModel.Convert(im.At(x, y)).(color.RGBA) == markers[i] {
					col++
				}
			}
			if col > 0 {
				counts += col
				if gap > 4 {
					blobs++
				}
				gap = 0
			} else {
				gap++
			}
		}
		if blobs != expected || counts < 20*expected {
			t.Fatalf("species %d synthetic markers: got %d spatial groups (%d pixels), want %d", i, blobs, counts, expected)
		}
		t.Logf("native synthetic species %d: %d distinct actors, %d calibration pixels", i, blobs, counts)
	}
}

// Prove all five terrain layers reach the final real game frame. Use only locally
// generated, flat calibration tiles; no commercial images are read or sampled.
func runSyntheticTerrain(t *testing.T, scratch string, run func(bool, string, ...string) string) {
	t.Helper()
	root := filepath.Join(scratch, "generated-plain-ground-tiles")
	paths := []string{"Tiles/Grass/Grass_1_Middle.png", "Tiles/Grass/Path_Middle.png", "Tiles/FarmLand/FarmLand_Tile_Squared_01.png", "Tiles/FarmLand/FarmLand_Tile_Squared_02.png", "Outdoor decoration/Fences.png"}
	colors := []color.RGBA{{15, 173, 231, 255}, {229, 22, 143, 255}, {244, 110, 18, 255}, {188, 25, 242, 255}, {31, 245, 149, 255}}
	for i, p := range paths {
		name := filepath.Join(root, filepath.FromSlash(p))
		if e := os.MkdirAll(filepath.Dir(name), 0700); e != nil {
			t.Fatal(e)
		}
		n := 16
		if i == 4 {
			n = 64
		}
		im := image.NewPaletted(image.Rect(0, 0, n, n), color.Palette{colors[i]})
		file, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if e := png.Encode(file, im); e != nil {
			file.Close()
			t.Fatal(e)
		}
		if e := file.Close(); e != nil {
			t.Fatal(e)
		}
	}
	p := filepath.Join(scratch, "generated-terrain-five-layers.png")
	run(true, "", "--smoke", "--smoke-scene", "terrain", "--assets", root, "--capture", p)
	file, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	im, e := png.Decode(file)
	if e != nil {
		t.Fatal(e)
	}
	counts := [5]int{}
	for y := 70; y < 485; y++ {
		for x := 0; x < im.Bounds().Dx(); x++ {
			c := color.RGBAModel.Convert(im.At(x, y)).(color.RGBA)
			for i, m := range colors {
				if c == m {
					counts[i]++
				}
			}
		}
	}
	for i, n := range counts {
		if n < 35 {
			t.Fatalf("terrain role %d missing from world view: %v", i, counts)
		}
	}
	t.Logf("actual native terrain calibration pixels grass/path/empty/plant/fence=%v", counts)
}
