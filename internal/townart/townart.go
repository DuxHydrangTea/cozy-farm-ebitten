// Package townart draws source-mapped Town visual details from optional
// user-installed PNGs. It does not import the world or change interaction,
// positioning, collision, labels, save data or the active camera.
package townart

import (
	"image"
	"image/color"
	"math"
	"os"

	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

type sheet int

const (
	stalls sheet = iota
	signs
	planters
	bench
	basin
	nSheets
)

type spec struct {
	path string
	w, h int
}

var sheets = [nSheets]spec{
	{"Buildings/Buildings/Unique_Buildings/Stalls/Market_Stalls.png", 192, 48},
	{"Outdoor decoration/Signs.png", 96, 528},
	{"Buildings/House_Decor/Planters.png", 160, 96},
	{"Outdoor decoration/Benches.png", 64, 32},
	{"Tiles/Water/Water_Stone_Tile_1.png", 48, 80},
}

const (
	StallLabelLift = 83
	nStalls        = 5
	nPlanters      = 2
)

var variants = [nStalls]int{1, 3, 2, 0, 1}
var planterFeet = [nPlanters][2]float64{{742, 424}, {876, 424}}

type Frame struct {
	Source                image.Rectangle
	PivotX, PivotY, Scale float64
}

func StallFrame(i int) (Frame, bool) {
	if i < 0 || i >= len(variants) {
		return Frame{}, false
	}
	x := variants[i]*48 + 1
	return Frame{image.Rect(x, 10, x+46, 48), 23, 38, 1.75}, true
}
func BulletinFrame() Frame { return Frame{image.Rect(2, 152, 29, 192), 10, 39, .92} }
func PlanterFrame(i int) (Frame, bool) {
	if i < 0 || i >= len(planterFeet) {
		return Frame{}, false
	}
	y := 12 + 32*i
	return Frame{image.Rect(88, y, 121, y+19), 16.5, 19, 1}, true
}
func BenchFrame() Frame { return Frame{image.Rect(33, 6, 64, 27), 15.5, 21, 2} }
func BasinFrame() Frame { return Frame{image.Rect(0, 0, 48, 48), 24, 24, 22.0 / 16} }
func (f Frame) Placement(feetX, feetY float64) (x, y, width, height float64) {
	return feetX - f.PivotX*f.Scale, feetY - f.PivotY*f.Scale, float64(f.Source.Dx()) * f.Scale, float64(f.Source.Dy()) * f.Scale
}

var greenKey = color.NRGBA{R: 62, G: 137, B: 72, A: 255}

func fountainMasked(im image.Image) image.Image {
	result := image.NewNRGBA(im.Bounds())
	for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
		for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			if c == greenKey {
				c = color.NRGBA{}
			}
			result.SetNRGBA(x, y, c)
		}
	}
	return result
}

// Art only accepts the exact, bounded sheet paths from the Odin asset map.
// Missing or wrong-sized sheets leave the caller's geometric fallback intact.
type Art struct {
	parent                 [nSheets]*ebiten.Image
	stalls                 [nStalls]*ebiten.Image
	planters               [nPlanters]*ebiten.Image
	bulletin, bench, basin *ebiten.Image
	wood                   [3]*ebiten.Image
}

func Load(root string) (*Art, int) {
	a := new(Art)
	if root == "" {
		return a, 0
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return a, 0
	}
	defer r.Close()
	count := 0
	for i, s := range sheets {
		im := localart.ReadPNG(r, s.path, s.w, s.h)
		if im == nil {
			continue
		}
		if sheet(i) == basin {
			im = fountainMasked(im)
		}
		a.parent[i] = ebiten.NewImageFromImage(im)
		count++
	}
	cut := func(i sheet, r image.Rectangle) *ebiten.Image {
		p := a.parent[i]
		if p == nil || !r.In(p.Bounds()) {
			return nil
		}
		return p.SubImage(r).(*ebiten.Image)
	}
	for i := range a.stalls {
		f, _ := StallFrame(i)
		a.stalls[i] = cut(stalls, f.Source)
	}
	for i := range a.planters {
		f, _ := PlanterFrame(i)
		a.planters[i] = cut(planters, f.Source)
	}
	a.bulletin = cut(signs, BulletinFrame().Source)
	a.bench = cut(bench, BenchFrame().Source)
	a.basin = cut(basin, BasinFrame().Source)
	for i, r := range [...]image.Rectangle{image.Rect(4, 353, 7, 361), image.Rect(7, 353, 17, 361), image.Rect(17, 353, 20, 361)} {
		a.wood[i] = cut(signs, r)
	}
	return a, count
}
func (a *Art) Close() {
	if a == nil {
		return
	}
	for _, p := range a.parent {
		if p != nil {
			p.Deallocate()
		}
	}
	*a = Art{}
}
func usable(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func rect(dst, frame *ebiten.Image, x, y, w, h float64) bool {
	if dst == nil || frame == nil || !usable(x) || !usable(y) || !usable(w) || !usable(h) || w <= 0 || h <= 0 {
		return false
	}
	op := ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	op.GeoM.Scale(w/float64(frame.Bounds().Dx()), h/float64(frame.Bounds().Dy()))
	op.GeoM.Translate(x, y)
	dst.DrawImage(frame, &op)
	return true
}
func paint(dst, im *ebiten.Image, f Frame, x, y float64) bool {
	x, y, w, h := f.Placement(x, y)
	return rect(dst, im, x, y, w, h)
}
func (a *Art) Stall(dst *ebiten.Image, x, y float64, i int, hc bool) bool {
	f, ok := StallFrame(i)
	return !hc && ok && a != nil && paint(dst, a.stalls[i], f, x, y)
}
func (a *Art) Bulletin(dst *ebiten.Image, x, y float64, hc bool) bool {
	return !hc && a != nil && paint(dst, a.bulletin, BulletinFrame(), x, y)
}
func (a *Art) Fountain(dst *ebiten.Image, x, y float64, hc bool) bool {
	return !hc && a != nil && paint(dst, a.basin, BasinFrame(), x, y)
}
func (a *Art) Bench(dst *ebiten.Image, x, y float64, hc bool) bool {
	return !hc && a != nil && paint(dst, a.bench, BenchFrame(), x, y)
}
func (a *Art) Planters(dst *ebiten.Image, hc bool) bool {
	if a == nil || hc || dst == nil || a.parent[planters] == nil {
		return false
	}
	for i, at := range planterFeet {
		f, _ := PlanterFrame(i)
		paint(dst, a.planters[i], f, at[0], at[1])
	}
	return true
}

// Waypost uses the original three-part wooden inlay. The caller paints
// their own localized text and arrow, maintaining accessible contrast.
func (a *Art) Waypost(dst *ebiten.Image, x, y, w, h float64, hc bool) bool {
	if a == nil || hc || dst == nil || a.parent[signs] == nil || w < 15 || h <= 4 || !usable(x) || !usable(y) || !usable(w) || !usable(h) {
		return false
	}
	x += 2
	y += 2
	w -= 4
	h -= 4
	at := x
	for i, n := range [...]float64{5, w - 10, 5} {
		if !rect(dst, a.wood[i], at, y, n, h) {
			return false
		}
		at += n
	}
	return true
}
