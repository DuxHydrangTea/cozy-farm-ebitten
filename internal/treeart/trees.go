// Package treeart places the four optional, locally owned tree sprites at
// the original Farm/Town perimeter positions. They add no blockers.
package treeart

import (
	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
	"os"
)

type Tree struct {
	X, Y, Scale  float64
	Kind, Sample int
}
type spec struct {
	name         string
	w, h         int
	rect         image.Rectangle
	footX, footY float64
}

var sprites = [...]spec{
	{"Trees/Big_Oak_Tree.png", 192, 80, image.Rect(75, 9, 116, 72), 21.5, 55},
	{"Trees/Big_Birch_Tree.png", 96, 80, image.Rect(33, 1, 63, 70), 16, 63},
	{"Trees/Big_Spruce_tree.png", 192, 80, image.Rect(78, 3, 114, 72), 18.5, 61},
	{"Trees/Big_Fruit_Tree.png", 96, 64, image.Rect(34, 7, 61, 53), 14, 41},
}
var tint = [4][3]uint8{{255, 255, 255}, {246, 255, 236}, {255, 223, 178}, {203, 222, 244}}

func noise(i int) float32 {
	u := uint32(i)*747796405 + 2891336453
	m := ((u >> ((u >> 28) + 4)) ^ u) * 277803737
	return float32(((m>>22)^m)&4095) / 4095
}
func kind(town bool, i int) int {
	f := [7]int{0, 1, 2, 0, 3, 2, 1}
	if town {
		f = [7]int{3, 0, 1, 3, 2, 0, 0}
	}
	return f[min(6, int(noise(i)*7))]
}

// Perimeter retains the original draw order. The east/west openings at rows
// three and four are intentional and remain empty in both maps.
func Perimeter(town bool) []Tree {
	r := make([]Tree, 0, 40)
	add := func(x, y, sc float32, seed int) {
		r = append(r, Tree{float64(x), float64(y), float64(sc), kind(town, seed), seed})
	}
	for col := 0; col < 15; col++ {
		x := float32(46 + col*108)
		a := .72 + noise(col+224)*.35
		add(x, 44+noise(col+431)*28, a, col+124)
		add(x, 997-noise(col+622)*22, .84+a*.2, col+285)
	}
	for row := 0; row < 7; row++ {
		if row == 3 || row == 4 {
			continue
		}
		y := float32(130 + row*122)
		add(40+noise(row+451)*31, y, .88, row+513)
		add(1600-40-noise(row+480)*31, y, .9, row+642)
	}
	return r
}

type Art struct{ atlas, frame [4]*ebiten.Image }

func Load(root string) (*Art, int) {
	a := new(Art)
	if root == "" {
		return a, 0
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return a, 0
	}
	defer r.Close()
	n := 0
	for i, s := range sprites {
		if im := localart.ReadPNG(r, s.name, s.w, s.h); im != nil {
			a.atlas[i] = ebiten.NewImageFromImage(im)
			a.frame[i] = a.atlas[i].SubImage(s.rect).(*ebiten.Image)
			n++
		}
	}
	return a, n
}
func (a *Art) Close() {
	if a != nil {
		for _, p := range a.atlas {
			if p != nil {
				p.Deallocate()
			}
		}
		*a = Art{}
	}
}
func (a *Art) Draw(dst *ebiten.Image, t Tree, season int, hc bool) bool {
	if a == nil || dst == nil || hc || t.Kind < 0 || t.Kind >= len(sprites) || a.frame[t.Kind] == nil || math.IsNaN(t.X) || math.IsNaN(t.Y) || math.IsInf(t.X, 0) || math.IsInf(t.Y, 0) || !(t.Scale > 0 && t.Scale <= 4) {
		return false
	}
	s := sprites[t.Kind]
	c := tint[min(3, max(0, season))]
	op := ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterNearest
	// Original geometry leaves the artwork at native size; the seed scale
	// changes the contact height, not the crop widths or atlas silhouette.
	op.GeoM.Translate(t.X-s.footX, t.Y+14*t.Scale-s.footY)
	op.ColorScale.Scale(float32(c[0])/255, float32(c[1])/255, float32(c[2])/255, 1)
	dst.DrawImage(a.frame[t.Kind], &op)
	return true
}
