package cropart

import (
	"crypto/sha256"
	"image"
	"image/color"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/localart"
	"cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestRiverAtlasCatalog(t *testing.T) {
	seen := map[river.Crop]bool{}
	for _, spec := range riverSpecies() {
		if seen[spec.kind] {
			t.Fatalf("duplicate crop %v", spec.kind)
		}
		seen[spec.kind] = true
		for _, sprite := range append(spec.growth[:], spec.seed, spec.produce) {
			sheet := riverSheets[sprite.sheet]
			if sprite.rect.Empty() || !sprite.rect.In(image.Rect(0, 0, sheet.w, sheet.h)) {
				t.Fatalf("crop %v out of bounds: %+v", spec.kind, sprite)
			}
		}
	}
	wants := river.Crops()
	if len(seen) != len(wants) {
		t.Fatalf("atlas %d kinds, rules %d", len(seen), len(wants))
	}
	for _, kind := range wants {
		if !seen[kind] {
			t.Fatalf("crop %v is missing all art", kind)
		}
	}
}

func TestRiverFiveVisiblePhases(t *testing.T) {
	cases := []struct {
		growth float64
		ready  bool
		frame  int
	}{{0, false, 0}, {.26, false, 0}, {.52, false, 1}, {.78, false, 2}, {1, true, 3}, {1, false, 2}}
	for _, v := range cases {
		f, x, y := riverGrowthFrame(v.growth, v.ready)
		if f != v.frame || (x < 1 || y < 1) != (v.growth == 0) {
			t.Fatalf("unexpected growth sprite/scale at %+v: %d %v %v", v, f, x, y)
		}
	}
}

func TestRiverFieldBackupAndMissingArt(t *testing.T) {
	var decoded [len(riverSheets)]image.Image
	spec := riverSpecies()[14]
	sprite := spec.growth[0]
	placeholder := image.NewRGBA(image.Rect(0, 0, 112, 256))
	decoded[riverCopySheet] = placeholder
	if _, ok := riverFrameBounds(decoded, sprite); ok {
		t.Fatal("blank backup accepted")
	}
	fallbackRect := sprite.rect.Sub(image.Pt(0, 14*32))
	placeholder.SetRGBA(fallbackRect.Min.X, fallbackRect.Min.Y, color.RGBA{A: 255})
	got, ok := riverFrameBounds(decoded, sprite)
	if !ok || got.sheet != riverCopySheet || got.rect != fallbackRect {
		t.Fatalf("backup frame not used: %+v", got)
	}
	if _, ok := riverFrameBounds(decoded, riverSpecies()[0].growth[0]); ok {
		t.Fatal("missing wheat got unrelated backup row")
	}
	a, n := LoadRiver("")
	if n != 0 || a.Available(river.CropWheat) || a.DrawIcon(nil, river.CropWheat, true, 0, 0, 1) {
		t.Fatal("fallback art reported a usable frame")
	}
	a.Close()
	a.Close()
}

func TestRiverLocalAtlasFrames(t *testing.T) {
	path := os.Getenv("COZY_CROPS_VERIFY_ROOT")
	if path == "" {
		t.Skip("optional licensed local assets")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var decoded [len(riverSheets)]image.Image
	for i, s := range riverSheets {
		decoded[i] = localart.ReadPNG(root, s.name, s.w, s.h)
		if decoded[i] == nil {
			t.Fatalf("missing local art %s", s.name)
		}
	}
	for _, crop := range riverSpecies() {
		last := map[[32]byte]bool{}
		for j, frame := range crop.growth {
			_, ok := riverFrameBounds(decoded, frame)
			if !ok {
				t.Fatalf("kind %v stage %d is blank", crop.kind, j)
			}
			sum := riverPixelDigest(decoded[frame.sheet], frame.rect)
			if last[sum] {
				t.Fatalf("kind %v stage %d duplicates an earlier frame", crop.kind, j)
			}
			last[sum] = true
		}
		for _, frame := range []riverSprite{crop.seed, crop.produce} {
			if _, ok := riverFrameBounds(decoded, frame); !ok {
				t.Fatalf("kind %v has a blank icon", crop.kind)
			}
		}
	}
	// The backup atlas is pixel-identical, including the sale icon's outline.
	for i := 0; i < 8; i++ {
		a := image.Rect(0, (i+14)*32, 112, (i+15)*32)
		b := image.Rect(0, i*32, 112, (i+1)*32)
		if riverPixelDigest(decoded[riverFieldSheet], a) != riverPixelDigest(decoded[riverCopySheet], b) {
			t.Fatalf("backup row %d is not identical to its original", i)
		}
	}
}

func riverPixelDigest(im image.Image, r image.Rectangle) [32]byte {
	pixels := make([]byte, 0, r.Dx()*r.Dy()*4)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			pixels = append(pixels, c.R, c.G, c.B, c.A)
		}
	}
	return sha256.Sum256(pixels)
}

type riverArtProbe struct {
	art  *RiverArt
	t    *testing.T
	done bool
}

func (g *riverArtProbe) Layout(_, _ int) (int, int) { return 128, 128 }
func (g *riverArtProbe) Update() error {
	if g.done {
		return ebiten.Termination
	}
	return nil
}
func (g *riverArtProbe) Draw(_ *ebiten.Image) {
	if g.done {
		return
	}
	g.done = true
	canvas := ebiten.NewImage(128, 128)
	defer canvas.Deallocate()
	pixels := make([]byte, 128*128*4)
	blank := sha256.Sum256(pixels)
	for _, kind := range river.Crops() {
		cropChecks := map[[32]byte]bool{}
		for phase, growth := range []float64{0, .26, .52, .78, 1} {
			canvas.Clear()
			if !g.art.DrawPose(canvas, kind, growth, phase == 4, 64, 92, 2, 1, 0) {
				g.t.Errorf("no renderer for crop %v phase %d", kind, phase)
				continue
			}
			canvas.ReadPixels(pixels)
			got := sha256.Sum256(pixels)
			if got == blank || cropChecks[got] {
				g.t.Errorf("blank or repeated native appearance for crop %v phase %d", kind, phase)
			}
			cropChecks[got] = true
		}
		for _, seed := range []bool{true, false} {
			canvas.Clear()
			if !g.art.DrawIcon(canvas, kind, seed, 64, 64, 2) {
				g.t.Errorf("no authored icon: crop %v, seed=%t", kind, seed)
			}
			canvas.ReadPixels(pixels)
			if sha256.Sum256(pixels) == blank {
				g.t.Errorf("blank authored icon: crop %v, seed=%t", kind, seed)
			}
		}
	}
}

func TestRiverNativeAtlas(t *testing.T) {
	path := os.Getenv("COZY_CROPS_VERIFY_ROOT")
	if path == "" || os.Getenv("COZY_RIVER_CROP_RENDER_TEST") != "1" {
		t.Skip("optional local native atlas test")
	}
	art, count := LoadRiver(path)
	defer art.Close()
	if count != len(river.Crops()) {
		t.Fatalf("wanted all species, loaded %d", count)
	}
	g := riverArtProbe{art: art, t: t}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(128, 128)
	ebiten.SetRunnableOnUnfocused(true)
	if err := ebiten.RunGameWithOptions(&g, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); err != nil {
		t.Fatal(err)
	}
	if !g.done {
		t.Fatal("no native draw")
	}
}
