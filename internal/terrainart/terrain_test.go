package terrainart

import (
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func sw(i, x, y int) color.RGBA {
	return color.RGBA{byte(i*19 + 5), byte((x%16)*9 + 3), byte((y%16)*11 + 2), 255}
}
func fixtures(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for i, n := range names {
		dim := 16
		if i == 7 {
			dim = 64
		}
		im := image.NewRGBA(image.Rect(0, 0, dim, dim))
		for y := 0; y < dim; y++ {
			for x := 0; x < dim; x++ {
				k := i
				if i == 7 {
					k = (y/16)*4 + x/16
				}
				im.SetRGBA(x, y, sw(k, x, y))
			}
		}
		p := filepath.Join(root, filepath.FromSlash(n))
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		f, e := os.Create(p)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, im)
		ce := f.Close()
		if e != nil || ce != nil {
			t.Fatal(e, ce)
		}
	}
	return root
}
func TestFragmentGridSeamAndWorldLimits(t *testing.T) {
	for _, r := range []image.Rectangle{image.Rect(35, 67, 65, 87), image.Rect(241, 247, 278, 280), image.Rect(1560, 990, 1620, 1010), image.Rect(-5, -20, 30, 40), image.Rect(1600, 1000, 1610, 1020)} {
		want := r.Intersect(image.Rect(0, 0, 1600, 1000))
		n := 0
		fragments(r, func(s, d image.Rectangle) {
			if s.Size() != d.Size() || !s.In(image.Rect(0, 0, block, block)) || !d.In(want) || s.Min.X%16 != d.Min.X%16 || s.Min.Y%16 != d.Min.Y%16 {
				t.Fatal(r, s, d)
			}
			n += d.Dx() * d.Dy()
		})
		if n != want.Dx()*want.Dy() {
			t.Fatal("gap or duplicate", n, want)
		}
	}
}

type tileProbe struct {
	root     string
	finished bool
	err      error
}

func (p *tileProbe) Layout(w, h int) (int, int) { return 384, 256 }
func (p *tileProbe) Update() error {
	if p.err != nil {
		return p.err
	}
	if p.finished {
		return ebiten.Termination
	}
	return nil
}
func (p *tileProbe) Draw(dst *ebiten.Image) {
	if p.finished {
		return
	}
	p.finished = true
	a := Load(p.root)
	defer a.Close()
	im := ebiten.NewImage(384, 256)
	defer im.Deallocate()
	for i := 0; i < 4; i++ {
		if !a.Grass(im, i, image.Rect(0, i*16, 384, (i+1)*16)) {
			p.err = fmt.Errorf("no grass season %d", i)
			return
		}
	}
	a.Path(im, image.Rect(35, 67, 290, 82))
	a.Soil(im, 0, 90, false)
	a.Soil(im, 16, 90, true)
	for i := 0; i < 16; i++ {
		if !a.Fence(im, i*16, 125, i) {
			p.err = fmt.Errorf("fence %d", i)
			return
		}
	}
	check := func(x, y int, v color.RGBA) {
		if p.err != nil {
			return
		}
		r, g, b, h := im.At(x, y).RGBA()
		if r>>8 != uint32(v.R) || g>>8 != uint32(v.G) || b>>8 != uint32(v.B) || h>>8 != uint32(v.A) {
			p.err = fmt.Errorf("pixel %d,%d got %x/%x/%x/%x want %+v", x, y, r>>8, g>>8, b>>8, h>>8, v)
		}
	}
	for i := 0; i < 4; i++ {
		for _, x := range []int{0, 15, 16, 255, 256, 383} {
			check(x, i*16+11, sw(i, x, 11))
		}
	}
	for _, x := range []int{35, 47, 48, 255, 256, 289} {
		check(x, 67, sw(4, x, 67))
	}
	check(34, 67, color.RGBA{})
	check(290, 67, color.RGBA{})
	check(3, 94, sw(5, 3, 4))
	check(19, 94, sw(6, 3, 4))
	for i, id := range railIndex {
		check(i*16+7, 130, sw(id, 7, 5))
	}
	if got := a.Drawn(); got != (Report{4, 1, 2, 16}) {
		p.err = fmt.Errorf("wrong witness %+v", got)
	}
}
func TestNativeSyntheticTerrainTiles(t *testing.T) {
	root := fixtures(t)
	if got := Inspect(root); got != (Report{4, 1, 2, 1}) {
		t.Fatal(got)
	}
	p := &tileProbe{root: root}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(384, 256)
	ebiten.SetRunnableOnUnfocused(true)
	if e := ebiten.RunGameWithOptions(p, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil || !p.finished || p.err != nil {
		t.Fatal(p.finished, e, p.err)
	}
	if e := os.Remove(filepath.Join(root, filepath.FromSlash(names[1]))); e != nil {
		t.Fatal(e)
	}
	if got := Inspect(root); got != (Report{3, 1, 2, 1}) {
		t.Fatal("missing sheet did not remain independent", got)
	}
	if got := Inspect(""); got != (Report{}) {
		t.Fatal("unrequested assets were discovered")
	}
}
