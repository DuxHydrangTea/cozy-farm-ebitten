package structureart

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestReferenceBounds(t *testing.T) {
	for k, w := range []struct {
		rect         image.Rectangle
		x, y, offset float64
	}{
		{image.Rect(13, 1, 83, 115), 35, 113, -8},
		{image.Rect(13, 1, 150, 122), 68.5, 120, -8},
		{image.Rect(0, 0, 16, 16), 8, 15, 7},
	} {
		s := specs[k]
		if s.src != w.rect || s.pivotX != w.x || s.pivotY != w.y || s.offsetY != w.offset || !s.src.In(image.Rect(0, 0, s.w, s.h)) {
			t.Fatal("reference mismatch", k)
		}
	}
	a, count := Load("")
	if count != 0 || a.Draw(nil, House, 0, 0, 1, false) {
		t.Fatal("no-art fallback")
	}
	a.Close()
	a.Close()
}

func writeFixture(t *testing.T, root string, k Kind, valid bool) {
	t.Helper()
	s := specs[k]
	w, h := s.w, s.h
	if !valid {
		w++
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	m := s.src.Min.Add(image.Pt(int(s.pivotX), int(s.pivotY)-1))
	im.SetRGBA(m.X, m.Y, color.RGBA{R: 0x82, B: 0xe4, A: 255})
	p := filepath.Join(root, filepath.FromSlash(s.path))
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	e = png.Encode(f, im)
	e2 := f.Close()
	if e != nil || e2 != nil {
		t.Fatal("fixture write")
	}
}
func TestIndependentReadFallback(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, House, true)
	writeFixture(t, root, Workshop, false)
	r, e := os.OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	for k, want := range []bool{true, false, false} {
		s := specs[k]
		got := localart.ReadPNG(r, s.path, s.w, s.h)
		if (got != nil) != want {
			t.Fatal("independent sheet", k)
		}
	}
}
func TestExplicitLocalStructures(t *testing.T) {
	root := os.Getenv("COZY_STRUCTURES_VERIFY_ROOT")
	if root == "" {
		t.Skip("local optional art")
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	for k, s := range specs {
		im := localart.ReadPNG(r, s.path, s.w, s.h)
		if im == nil {
			t.Fatal("missing", k)
		}
		visible := 0
		for y := s.src.Min.Y; y < s.src.Max.Y; y++ {
			for x := s.src.Min.X; x < s.src.Max.X; x++ {
				_, _, _, alpha := im.At(x, y).RGBA()
				if alpha > 0 {
					visible++
				}
			}
		}
		if visible == 0 {
			t.Fatal("transparent source", k)
		}
	}
	t.Log("three exact locally installed sheets decoded with nonempty selected source")
}

type probe struct {
	a    *Art
	t    *testing.T
	done bool
}

func (g *probe) Layout(int, int) (int, int) { return 400, 400 }
func (g *probe) Update() error {
	if g.done {
		return ebiten.Termination
	}
	return nil
}
func (g *probe) Draw(_ *ebiten.Image) {
	if g.done {
		return
	}
	g.done = true
	dst := ebiten.NewImage(400, 400)
	defer dst.Deallocate()
	for i, s := range specs {
		dst.Clear()
		if !g.a.Draw(dst, Kind(i), 180, 300, 2, false) {
			g.t.Fatal("no art", i)
		}
		x := 180 + int(math.Floor((float64(int(s.pivotX))-s.pivotX)*2))
		y := 300 + int((s.offsetY-1)*2)
		if got := dst.At(x, y); got != (color.RGBA{R: 0x82, B: 0xe4, A: 255}) {
			g.t.Errorf("wrong pivot %d (%d,%d): %v", i, x, y, got)
		}
		dst.Clear()
		if g.a.Draw(dst, Kind(i), 180, 300, 2, true) || dst.At(x, y) != (color.RGBA{}) {
			g.t.Error("contrast fallback modified target", i)
		}
	}
	if g.a.Draw(dst, Kind(-1), 0, 0, 1, false) || g.a.Draw(dst, Kind(99), 0, 0, 1, false) {
		g.t.Error("invalid accepted")
	}
}
func TestSyntheticNativeLandmarks(t *testing.T) {
	if os.Getenv("COZY_STRUCTURES_RENDER_TEST") != "1" {
		t.Skip("opt-in native GPU")
	}
	root := t.TempDir()
	for i := range specs {
		writeFixture(t, root, Kind(i), true)
	}
	a, n := Load(root)
	defer a.Close()
	if n != 3 {
		t.Fatal(n)
	}
	g := probe{a: a, t: t}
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
