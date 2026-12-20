package fieldart

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"image"
	"image/color"
	"testing"
)

func TestAll47MasksAndCellIdentity(t *testing.T) {
	seen := map[uint8]bool{}
	unique := map[int]bool{}
	cx, cy := 10, 8
	center := cy*world.FieldCols + cx
	p := [8][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}, {1, -1}, {1, 1}, {-1, 1}, {-1, -1}}
	for n := 0; n < 256; n++ {
		var b Beds
		b[center] = 3
		for j, q := range p {
			if n&(1<<j) != 0 {
				b[(cy+q[1])*world.FieldCols+cx+q[0]] = 1
			}
		}
		m := b.Mask(center, 1)
		seen[m] = true
		id, ok := Frame(m)
		if !ok || id < 0 || id >= 56 {
			t.Fatalf("missing %d/%d", n, m)
		}
		unique[id] = true
		if b.Mask(center, 2) != 0 {
			t.Fatalf("dry neighbor marked planted")
		}
	}
	if len(seen) != 47 || len(unique) != 47 {
		t.Fatal(len(seen), len(unique))
	}
	g := farm.New()
	saved := g
	l := Snapshot(&g)
	b := l.Beds()
	n := 0
	for _, v := range b {
		if v != 0 {
			n++
		}
	}
	if n != 6 || len(b) != 592 || saved != g {
		t.Fatal("field corrupted", n)
	}
	i := 0
	j := world.FieldCount - 1
	g.FieldCells[i] = j + 1
	g.Plots[i] = farm.Plot{Crop: farm.CropWheat, Growth: .4}
	l = Snapshot(&g)
	b = l.Beds()
	if b[j] != 3 || b[world.FieldDefault(0)] != 0 {
		t.Fatal("old ground was not restored after transplant")
	}
	g.Plots[i].Growth = .99
	g.Plots[i].Fertilized = true
	g.Day = 5
	if Snapshot(&g) != l {
		t.Fatal("unnecessary animation/crop-stage rebuild")
	}
	g.Level = 4
	l = Snapshot(&g)
	n = 0
	for _, v := range l.Beds() {
		if v != 0 {
			n++
		}
	}
	if n != 36 {
		t.Fatal(n)
	}
}
func synth() (*image.NRGBA, *image.NRGBA) {
	d := image.NewNRGBA(image.Rect(0, 0, 112, 128))
	w := image.NewNRGBA(d.Bounds())
	for m, id := range frames {
		x, y := id%7*16, id/7*16
		for yy := 0; yy < 16; yy++ {
			for xx := 0; xx < 16; xx++ {
				d.SetNRGBA(x+xx, y+yy, color.NRGBA{75, uint8(id + 40), 130, 255})
			}
		}
		f := func(xx, yy int) { w.SetNRGBA(x+xx, y+yy, color.NRGBA{28, 52, uint8(id + 96), 255}) }
		for yy := 5; yy < 11; yy++ {
			for xx := 5; xx < 11; xx++ {
				f(xx, yy)
			}
		}
		for i, q := range [8][2]int{{8, 0}, {15, 8}, {8, 15}, {0, 8}, {15, 0}, {15, 15}, {0, 15}, {0, 0}} {
			if m&(1<<i) != 0 {
				f(q[0], q[1])
			}
		}
	}
	return d, w
}
func TestVerifiedFootprintsUseEdgesAndCornerMatte(t *testing.T) {
	d, w := synth()
	if n := VerifiedMasks(w); n != 47 {
		t.Fatal(n)
	}
	im := composeDry(d, w)
	if p := im.NRGBAAt(0, 0); p.A != 0 {
		t.Fatal("undisturbed grass concealed", p)
	}
	if p := im.NRGBAAt(4, 8); p.A != 255 {
		t.Fatal("dry one-pixel earthen rim absent", p)
	}
	id, _ := Frame(255)
	w.SetNRGBA(id%7*16+15, id/7*16, color.NRGBA{})
	if VerifiedMasks(w) != 46 {
		t.Fatal("invalid interior corner accepted")
	}
}
