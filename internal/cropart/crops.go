// Package cropart draws locally owned crop sheets. The fallback for unmapped
// crops is intentional: in particular, the red-fruit row is not a melon.
package cropart

import (
	"image"
	"math"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

type sheetSpec struct {
	name string
	w, h int
}

var sheets = [...]sheetSpec{{"Crops/Crops.png", 112, 704}, {"Crops/Crops_2.png", 112, 256}}

// Exact frames from farm_crop_sprite.odin and farm_crop_object_art.odin.
type cropSpec struct{ kind, sheet, y, h, pivotY int }

var specs = [...]cropSpec{
	{farm.CropWheat, 0, 16, 16, 13},
	{farm.CropBerry, 1, 96, 32, 28},
	{farm.CropPumpkin, 0, 160, 32, 30},
	{farm.CropSunflower, 1, 0, 32, 28},
}

func stage(growth float64, ready bool) int {
	switch {
	case ready:
		return 3
	case growth >= .65:
		return 2
	case growth >= .25:
		return 1
	default:
		return 0
	}
}
func (c cropSpec) frame(n int) image.Rectangle {
	x := (2 + n) * 16
	return image.Rect(x, c.y, x+16, c.y+c.h)
}
func readSheet(r *os.Root, s sheetSpec) image.Image { return localart.ReadPNG(r, s.name, s.w, s.h) }

type Art struct {
	textures [len(sheets)]*ebiten.Image
	frames   [len(specs)][4]*ebiten.Image
}

// Load probes two fixed relative paths inside root. There is no discovery of
// other directories, no saving, and missing sheets fail independently.
func Load(root string) (*Art, int) {
	a := new(Art)
	count := 0
	if root == "" {
		return a, count
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return a, count
	}
	defer r.Close()
	for i, s := range sheets {
		if im := readSheet(r, s); im != nil {
			a.textures[i] = ebiten.NewImageFromImage(im)
			count++
		}
	}
	for i, c := range specs {
		if t := a.textures[c.sheet]; t != nil {
			for j := range a.frames[i] {
				a.frames[i][j] = t.SubImage(c.frame(j)).(*ebiten.Image)
			}
		}
	}
	return a, count
}

func (a *Art) Close() {
	if a == nil {
		return
	}
	for _, t := range a.textures {
		if t != nil {
			t.Deallocate()
		}
	}
	*a = Art{}
}

// Draw anchors at the rendered soil cell center, shifted four native pixels
// down. No output icon, fertilizer or readiness cue is drawn or suppressed by
// this routine. Return false to let the caller draw its ordinary geometry.
func (a *Art) Draw(dst *ebiten.Image, kind int, growth float64, ready bool, x, y, zoom float64) bool {
	return a.DrawPose(dst, kind, growth, ready, x, y, zoom, 1, 0)
}

// DrawPose bends and stretches the stem relative to the soil contact point.
func (a *Art) DrawPose(dst *ebiten.Image, kind int, growth float64, ready bool, x, y, zoom, height, lean float64) bool {
	if height <= 0 {
		return true
	}
	if a == nil || dst == nil || !(zoom > 0 && zoom <= 16) || math.IsInf(x, 0) || math.IsNaN(x) || math.IsInf(y, 0) || math.IsNaN(y) {
		return false
	}
	for i, c := range specs {
		if c.kind != kind {
			continue
		}
		im := a.frames[i][stage(growth, ready)]
		if im == nil {
			return false
		}
		var op ebiten.DrawImageOptions
		op.Filter = ebiten.FilterNearest
		op.GeoM.Translate(-8, float64(-c.pivotY))
		op.GeoM.Skew(lean, 0)
		op.GeoM.Scale(zoom, zoom*height)
		op.GeoM.Translate(0, 4*zoom)
		op.GeoM.Translate(x, y)
		dst.DrawImage(im, &op)
		return true
	}
	return false
}
