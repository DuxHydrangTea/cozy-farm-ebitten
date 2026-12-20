package cropart

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

func cropColor(i, j int) color.RGBA {
	return color.RGBA{R: uint8(22 + i*40), G: uint8(44 + j*47), B: 162, A: 255}
}
func fake(t *testing.T, root string, sheet, w, h int) {
	t.Helper()
	sp := sheets[sheet]
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, c := range specs {
		if c.sheet != sheet {
			continue
		}
		for j := 0; j < 4; j++ {
			p := c.frame(j).Min.Add(image.Pt(8, c.pivotY-1))
			im.SetRGBA(p.X, p.Y, cropColor(i, j))
		}
	}
	path := filepath.Join(root, sp.name)
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	e = png.Encode(f, im)
	e2 := f.Close()
	if e != nil || e2 != nil {
		t.Fatal("fixture PNG could not be written")
	}
}
func TestFourVerifiedRowsAndGrowth(t *testing.T) {
	stages := []struct {
		g     float64
		ready bool
		n     int
	}{{0, false, 0}, {.249, false, 0}, {.25, false, 1}, {.649, false, 1}, {.65, false, 2}, {1, false, 2}, {0, true, 3}, {1, true, 3}}
	for _, v := range stages {
		if stage(v.g, v.ready) != v.n {
			t.Fatalf("wrong stage for %+v", v)
		}
	}
	want := map[int][4]int{farm.CropWheat: {0, 16, 16, 13}, farm.CropBerry: {1, 96, 32, 28}, farm.CropPumpkin: {0, 160, 32, 30}, farm.CropSunflower: {1, 0, 32, 28}}
	for _, c := range specs {
		if want[c.kind] != ([4]int{c.sheet, c.y, c.h, c.pivotY}) {
			t.Fatalf("crop mapping %+v", c)
		}
		for n := 0; n < 4; n++ {
			if c.frame(n) != image.Rect(32+16*n, c.y, 48+16*n, c.y+c.h) {
				t.Fatal("crop source rectangle")
			}
		}
	}
	if _, ok := want[farm.CropMelon]; ok {
		t.Fatal("unverified melon row")
	}
}
func TestMissingAndWrongSheet(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 0, 12, 8)
	fake(t, root, 1, 112, 256)
	r, e := os.OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if readSheet(r, sheets[0]) != nil || readSheet(r, sheets[1]) == nil {
		t.Fatal("independent sheet validation")
	}
	if e := os.WriteFile(filepath.Join(root, sheets[1].name), []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	if readSheet(r, sheets[1]) != nil {
		t.Fatal("malformed sheet accepted")
	}
	a, n := Load("")
	if n != 0 || a.Draw(nil, farm.CropBerry, 1, true, 1, 1, 1) {
		t.Fatal("fallback")
	}
	a.Close()
	a.Close()
}
func TestLocalCropSheets(t *testing.T) {
	root := os.Getenv("COZY_CROPS_VERIFY_ROOT")
	if root == "" {
		t.Skip("optional local assets")
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	for i, s := range sheets {
		im := readSheet(r, s)
		if im == nil {
			t.Fatal("missing sheet", i)
		}
		for _, v := range specs {
			if v.sheet != i {
				continue
			}
			for j := 0; j < 4; j++ {
				rect := v.frame(j)
				covered := 0
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					for x := rect.Min.X; x < rect.Max.X; x++ {
						_, _, _, a := im.At(x, y).RGBA()
						if a != 0 {
							covered++
						}
					}
				}
				if covered == 0 {
					t.Fatalf("empty verified stage crop %d stage %d", v.kind, j)
				}
			}
		}
	}
	t.Log("2 local sheets and all 16 source-defined frame regions nonempty")
}

type cropProbe struct {
	a    *Art
	t    *testing.T
	done bool
}

func (g *cropProbe) Layout(w, h int) (int, int) { return 128, 128 }
func (g *cropProbe) Update() error {
	if g.done {
		return ebiten.Termination
	}
	return nil
}
func (g *cropProbe) Draw(_ *ebiten.Image) {
	if g.done {
		return
	}
	g.done = true
	s := ebiten.NewImage(128, 128)
	defer s.Deallocate()
	for i, c := range specs {
		for j, v := range []float64{0, .25, .65, 1} {
			s.Clear()
			if !g.a.Draw(s, c.kind, v, j == 3, 60, 50, 2) || s.At(60, 56) != cropColor(i, j) || s.At(60, 58) != (color.RGBA{}) {
				g.t.Errorf("wrong pivot/source for kind %d stage %d: %v", c.kind, j, s.At(60, 56))
			}
		}
	}
	for _, kind := range []int{-1, farm.CropNone, farm.CropMelon, farm.CropSnowTurnip, farm.CropMoonPlum, 999} {
		if g.a.Draw(s, kind, 1, true, 60, 50, 1) {
			g.t.Error("unsupported crop did not fall back", kind)
		}
	}
}
func TestSyntheticNativeCrops(t *testing.T) {
	if os.Getenv("COZY_CROPS_RENDER_TEST") != "1" {
		t.Skip("opt-in GPU test")
	}
	root := t.TempDir()
	for i, s := range sheets {
		fake(t, root, i, s.w, s.h)
	}
	a, count := Load(root)
	defer a.Close()
	if count != 2 {
		t.Fatal(count)
	}
	g := cropProbe{a: a, t: t}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(128, 128)
	ebiten.SetRunnableOnUnfocused(true)
	if e := ebiten.RunGameWithOptions(&g, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil {
		t.Fatal(e)
	}
	if !g.done {
		t.Fatal("no native draw")
	}
}
