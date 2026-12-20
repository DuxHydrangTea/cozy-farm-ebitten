// Package meadow varies the lawn with three original 16px grass-detail variants.
// Geometry, collision and gameplay never consult this layer. Blank or malformed
// optional image collections keep the original lawn presentation.
package meadow

import (
	"cozyfarm.local/golang/internal/localart"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"os"
)

const side = 16

var limits = image.Rect(0, 0, 1600, 1000)

type Art struct {
	tiles  [4][3]*ebiten.Image
	sprigs [6][3]*ebiten.Image
}
type Stamp struct{ X, Y, Variant int }

func hash(x, y, k int) uint32 {
	n := uint32(x+733)*0x9e3779b1 ^ uint32(y+571)*0x85ebca77 ^ uint32(k+17)*0xc2b2ae3d
	n ^= n >> 15
	n *= 0x7feb352d
	n ^= n >> 16
	return n
}

// stampAt defines a world-locked composition, independent of camera, frame or save.
// Macro density varies smoothly across small clearings; nearby tufts sometimes
// share a patch. Deterministic variants avoid a rectangular repeating pattern.
func stampAt(x, y, area int) (int, bool) {
	if area < 0 || area > 1 {
		return 0, false
	}
	fx, fy := x%6, y%6
	h := func(a, b int) int { return int(hash(a, b, area*7+1) % 23) }
	nx, ny := x/6, y/6
	pop := ((6-fx)*(6-fy)*h(nx, ny) + fx*(6-fy)*h(nx+1, ny) + (6-fx)*fy*h(nx, ny+1) + fx*fy*h(nx+1, ny+1)) / 36
	density := 6 + pop*3/2
	// Outlying open lawn is a little richer than the more heavily walked Town grass.
	if area == 1 {
		density = density * 3 / 4
	}
	u := hash(x, y, area*7+3)
	if int(u%100) >= density {
		return 0, false
	}
	return int(hash(x, y, area*7+5) % 3), true
}
func Visit(area int, rect image.Rectangle, emit func(Stamp)) {
	q := rect.Intersect(limits)
	if q.Empty() || emit == nil {
		return
	}
	for y := q.Min.Y / side; y <= (q.Max.Y-1)/side; y++ {
		for x := q.Min.X / side; x <= (q.Max.X-1)/side; x++ {
			if v, ok := stampAt(x, y, area); ok {
				emit(Stamp{x * side, y * side, v})
			}
		}
	}
}

// accents extracts only artist-drawn pixels absent from the verified season's
// plain Middle tile. Transparent surroundings allow wet/pen surfaces beneath.
func accents(sheet, base image.Image, v int) *image.NRGBA {
	if sheet == nil || base == nil || sheet.Bounds() != image.Rect(0, 0, 256, 160) || base.Bounds() != image.Rect(0, 0, 16, 16) || v < 0 || v > 2 {
		return nil
	}
	dst := image.NewNRGBA(base.Bounds())
	kept, same := 0, 0
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			a := color.NRGBAModel.Convert(sheet.At((5+v)*16+x, 9*16+y)).(color.NRGBA)
			b := color.NRGBAModel.Convert(base.At(x, y)).(color.NRGBA)
			if a == b {
				same++
				continue
			}
			if a.A != 0 {
				dst.SetNRGBA(x, y, a)
				kept++
			}
		}
	}
	// Fails closed on a differently organized but identically sized asset pack.
	if kept < 3 || kept > 90 || same < 150 {
		return nil
	}
	return dst
}
func decode(root string) (r [4][3]*image.NRGBA) {
	if root == "" {
		return
	}
	d, e := os.OpenRoot(root)
	if e != nil {
		return
	}
	defer d.Close()
	for i := 0; i < 4; i++ {
		sheet := localart.ReadPNG(d, fmt.Sprintf("Tiles/Grass/Grass_Tiles_%d.png", i+1), 256, 160)
		mid := localart.ReadPNG(d, fmt.Sprintf("Tiles/Grass/Grass_%d_Middle.png", i+1), 16, 16)
		for v := 0; v < 3; v++ {
			r[i][v] = accents(sheet, mid, v)
		}
	}
	return
}
func Load(root string) *Art {
	a := new(Art)
	r := decode(root)
	for s, variants := range r {
		for v, im := range variants {
			if im != nil {
				a.tiles[s][v] = ebiten.NewImageFromImage(im)
			}
		}
	}
	sprigs := readSprigs(root)
	for k, frames := range sprigs {
		for i, im := range frames {
			if im != nil {
				a.sprigs[k][i] = ebiten.NewImageFromImage(im)
			}
		}
	}
	return a
}
func (a *Art) Close() {
	if a == nil {
		return
	}
	for k, frames := range a.sprigs {
		for i, im := range frames {
			if im != nil {
				im.Deallocate()
				a.sprigs[k][i] = nil
			}
		}
	}
	for s, vs := range a.tiles {
		for v, im := range vs {
			if im != nil {
				im.Deallocate()
				a.tiles[s][v] = nil
			}
		}
	}
}
func (a *Art) Draw(dst *ebiten.Image, area, season int, rect image.Rectangle, hc bool) int {
	if a == nil || dst == nil || season < 0 || season >= 4 || hc {
		return 0
	}
	rect = rect.Intersect(dst.Bounds())
	n := 0
	Visit(area, rect, func(t Stamp) {
		tex := a.tiles[season][t.Variant]
		if tex == nil {
			return
		}
		x, y := t.X, t.Y
		k, frame, jx, jy := sprigAt(t, area, season)
		if k >= 0 && a.sprigs[k][frame] != nil {
			tex = a.sprigs[k][frame]
			x += jx
			y += jy
		}
		box := image.Rect(x, y, x+side, y+side)
		r := box.Intersect(rect)
		if r.Empty() {
			return
		}
		if r != box {
			tex = tex.SubImage(r.Sub(box.Min)).(*ebiten.Image)
		}
		op := ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterNearest
		op.GeoM.Translate(float64(r.Min.X), float64(r.Min.Y))
		dst.DrawImage(tex, &op)
		n++
	})
	return n
}
