//go:build windows

package fieldart

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/penart"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"os"
	"testing"
)

type probe struct {
	art  *Art
	done bool
	err  error
}

func (p *probe) Layout(w, h int) (int, int) { return 320, 200 }
func (p *probe) Update() error {
	if p.err != nil {
		return p.err
	}
	if p.done {
		return ebiten.Termination
	}
	return nil
}
func (p *probe) Draw(s *ebiten.Image) {
	if p.done {
		return
	}
	p.done = true
	a := farm.New()
	a.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: .5}
	l := Snapshot(&a)
	b := l.Beds()
	im := p.art.Layer(l)
	samples:=make([]byte,im.Bounds().Dx()*im.Bounds().Dy()*4);im.ReadPixels(samples)
	marks:=0;for j:=0;j<len(samples);j+=4{if samples[j+3]==255 && (samples[j]==57 || samples[j]==10){marks++}}
	if marks==0 {p.err=fmt.Errorf("native bed displayed no interior-only authentic-source marker");return}
	expect := func(id int, c color.NRGBA) bool {
		x, y := id%world.FieldCols*16+8, id/world.FieldCols*16+8
		got := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
		if got != c {
			p.err = fmt.Errorf("bed sample %d: got %v, want %v", id, got, c)
			return false
		}
		return true
	}
	original := world.FieldDefault(1)
	left := world.FieldDefault(0)
	dry, _ := Frame(b.Mask(left, 1))
	if !expect(left, color.NRGBA{75, uint8(dry + 40), 130, 255}) || !expect(original, color.NRGBA{28, 52, 96, 255}) || !expect(world.FieldCount-1, color.NRGBA{}) {
		return
	}
	a.FieldCells[1] = world.FieldCount
	l = Snapshot(&a)
	im = p.art.Layer(l)
	if !expect(original, color.NRGBA{}) || !expect(world.FieldCount-1, color.NRGBA{28, 52, 96, 255}) {
		return
	}
	a.Plots[1] = farm.Plot{}
	im = p.art.Layer(Snapshot(&a))
	if !expect(world.FieldCount-1, color.NRGBA{75, 40, 130, 255}) {
		return
	}
	s.DrawImage(im, nil)
	// Real seasonal texture must survive the yard, not disappear under an
	// opaque rectangle. This sentinel is generated here, never from user art.
	grass := ebiten.NewImage(210, 170)
	defer grass.Deallocate()
	cols := [2]color.RGBA{{R: 43, G: 156, B: 47, A: 255}, {R: 161, G: 191, B: 85, A: 255}}
	pix := make([]byte, 210*170*4)
	for yy := 0; yy < 170; yy++ {
		for xx := 0; xx < 210; xx++ {
			c := cols[(xx+yy)%2]
			off := (yy*210 + xx) * 4
			pix[off], pix[off+1], pix[off+2], pix[off+3] = c.R, c.G, c.B, c.A
		}
	}
	grass.WritePixels(pix)
	if !penart.EnclosureOverGrass(grass, farm.Chicken, 105, 60, true, false, true) {
		p.err = fmt.Errorf("native grass enclosure missing")
		return
	}
	grass.ReadPixels(pix)
	different := 0
	for yy := 38; yy < 110; yy++ {
		for xx := 60; xx < 150; xx++ {
			a, b := (yy*210+xx)*4, (yy*210+xx+1)*4
			if pix[a] != pix[b] || pix[a+1] != pix[b+1] || pix[a+2] != pix[b+2] {
				different++
			}
		}
	}
	if different < 6000 {
		p.err = fmt.Errorf("pasture flattened too many seasonal neighbors: %d/6480", different)
		return
	}
}
func TestNativeCultivationSyntheticOnly(t *testing.T) {
	if os.Getenv("COZY_FIELD_NATIVE") != "1" {
		t.Skip("opt-in no-capture native renderer with synthetic sheets only")
	}
	d, w := synth()
	art := newArt(d, w)
	if !art.Available() {
		t.Fatal("synthetic sheets rejected")
	}
	defer art.Close()
	root:=t.TempDir();sw:=image.NewNRGBA(image.Rect(0,0,16,16))
	for y:=1;y<15;y++{for x:=1;x<15;x++{sw.SetNRGBA(x,y,color.NRGBA{R:120,G:110,B:90,A:255})}}
	sw.SetNRGBA(7,5,color.NRGBA{R:96,G:88,B:74,A:255});sw.SetNRGBA(7,11,color.NRGBA{R:96,G:88,B:74,A:255})
	for _,name:=range []string{dryDetails,darkDetails}{p:=filepath.Join(root,filepath.FromSlash(name));if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)};file,e:=os.Create(p);if e!=nil{t.Fatal(e)};e=png.Encode(file,sw);closeErr:=file.Close();if e!=nil||closeErr!=nil{t.Fatal(e,closeErr)}}
	art.prepareDetails(root,d,w)
	p := &probe{art: art}
	ebiten.SetWindowSize(320, 200)
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetRunnableOnUnfocused(true)
	if e := ebiten.RunGameWithOptions(p, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil {
		t.Fatal(e)
	}
	if !p.done {
		t.Fatal("no native frame")
	}
}
