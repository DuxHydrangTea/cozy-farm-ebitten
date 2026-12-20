package treeart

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

func TestOriginalTreeOrderingAndGates(t *testing.T) {
	f, h := Perimeter(false), Perimeter(true)
	if len(f) != 40 || len(h) != 40 {
		t.Fatal(len(f), len(h))
	}
	diff := 0
	kinds := map[int]bool{}
	for i, x := range f {
		town := h[i]
		kinds[x.Kind] = true
		if x.Kind != town.Kind {
			diff++
		}
		if x.X != town.X || x.Y != town.Y || x.Scale != town.Scale {
			t.Fatal("cosmetic map kind moved perimeter")
		}
		if i < 30 {
			col := i / 2
			if x.X != float64(46+108*col) {
				t.Fatal("north/south changed")
			}
			if i%2 == 0 && (x.Y < 44 || x.Y > 72 || x.Sample != 124+col) {
				t.Fatal("north order", x)
			}
			if i%2 == 1 && (x.Y < 975 || x.Y > 997 || x.Sample != 285+col) {
				t.Fatal("south order", x)
			}
		} else if x.Y == 496 || x.Y == 618 {
			t.Fatal("tree obscures gate", x)
		}
	}
	if diff < 10 || len(kinds) != 4 {
		t.Fatal(diff, kinds)
	}
}

type probe struct {
	root string
	done bool
	e    error
}

func (p *probe) Layout(w, h int) (int, int) { return 300, 300 }
func (p *probe) Update() error {
	if p.e != nil {
		return p.e
	}
	if p.done {
		return ebiten.Termination
	}
	return nil
}
func (p *probe) Draw(dst *ebiten.Image) {
	if p.done {
		return
	}
	p.done = true
	a, n := Load(p.root)
	defer a.Close()
	if n != 4 {
		p.e = fmt.Errorf("loaded %d", n)
		return
	}
	for i, s := range sprites {
		for season := 0; season < 4; season++ {
			im := ebiten.NewImage(130, 130)
			localX, localY := 7, 8
			tree := Tree{X: float64(20) + s.footX, Y: float64(20) + s.footY - 14, Scale: 1, Kind: i}
			if !a.Draw(im, tree, season, false) {
				p.e = fmt.Errorf("no draw %d", i)
				return
			}
			r, g, b, h := im.At(20+localX, 20+localY).RGBA()
			c := tint[season]
			if r>>8 != uint32(c[0]) || g>>8 != uint32(c[1]) || b>>8 != uint32(c[2]) || h>>8 != 255 {
				p.e = fmt.Errorf("tree %d season %d got %x/%x/%x/%x", i, season, r>>8, g>>8, b>>8, h>>8)
				return
			}
			_, _, _, outside := im.At(19, 20).RGBA()
			if outside != 0 || a.Draw(im, tree, season, true) {
				p.e = fmt.Errorf("unexpected atlas stump/crown or HC art")
				return
			}
			im.Deallocate()
		}
	}
}
func TestNativeTreeFramesAnchorsTintAndFallback(t *testing.T) {
	root := t.TempDir()
	for _, s := range sprites {
		im := image.NewRGBA(image.Rect(0, 0, s.w, s.h))
		im.SetRGBA(s.rect.Min.X+7, s.rect.Min.Y+8, color.RGBA{255, 255, 255, 255})
		im.SetRGBA(s.rect.Min.X-1, s.rect.Min.Y, color.RGBA{215, 3, 9, 255})
		path := filepath.Join(root, s.name)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		f, e := os.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, im)
		ce := f.Close()
		if e != nil || ce != nil {
			t.Fatal(e, ce)
		}
	}
	p := &probe{root: root}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(300, 300)
	ebiten.SetRunnableOnUnfocused(true)
	if e := ebiten.RunGameWithOptions(p, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil || p.e != nil || !p.done {
		t.Fatal(e, p.e)
	}
}
