// Package itemart contains the original reviewed inventory icon crop map.
// It loads optional local art only: no embedding, package generation or I/O on Draw.
package itemart

import (
	"image"
	"math"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

const (
	Sheet    = "Icons/Outline/Food_Icons_Outline.png"
	Width    = 128
	Height   = 192
	Side     = 16
	LabelGap = 22
)

type point struct {
	X, Y  int
	Valid bool
}

// Only these twelve entries are reviewed in Odin item_icon_atlas.odin.
// Never infer a seed packet from a crop's neighboring decoration.
var mapOf = [farm.NumItems]point{
	farm.Wheat: {0, 48, true}, farm.WheatSeed: {16, 48, true},
	farm.Berry: {0, 176, true}, farm.BerrySeed: {16, 176, true},
	farm.Melon: {96, 112, true}, farm.Pumpkin: {0, 96, true}, farm.PumpkinSeed: {16, 96, true},
	farm.Sunflower: {0, 128, true}, farm.SunflowerSeed: {16, 128, true},
	farm.Egg: {96, 16, true}, farm.Milk: {112, 144, true}, farm.Cheese: {96, 128, true},
}

func Frame(item int) (image.Rectangle, bool) {
	if item <= farm.Hands || item >= len(mapOf) {
		return image.Rectangle{}, false
	}
	p := mapOf[item]
	if !p.Valid {
		return image.Rectangle{}, false
	}
	return image.Rect(p.X, p.Y, p.X+Side, p.Y+Side), true
}

type Art struct {
	parent *ebiten.Image
	frames [farm.NumItems]*ebiten.Image
}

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
	im := localart.ReadPNG(r, Sheet, Width, Height)
	if im == nil {
		return a, 0
	}
	a.parent = ebiten.NewImageFromImage(im)
	for item := range a.frames {
		if b, ok := Frame(item); ok {
			a.frames[item] = a.parent.SubImage(b).(*ebiten.Image)
		}
	}
	return a, 1
}
func (a *Art) Close() {
	if a == nil {
		return
	}
	if a.parent != nil {
		a.parent.Deallocate()
	}
	*a = Art{}
}
func (a *Art) Draw(dst *ebiten.Image, item int, x, y float64, hc bool) bool {
	return a.drawScaled(dst, item, x, y, hc, 1)
}

// DrawSlot keeps the original pixel grid at twice the native icon size.
func (a *Art) DrawSlot(dst *ebiten.Image, item int, x, y float64, hc bool) bool {
	return a.drawScaled(dst, item, x, y, hc, 2)
}

func (a *Art) drawScaled(dst *ebiten.Image, item int, x, y float64, hc bool, scale float64) bool {
	if a == nil || hc || dst == nil || item <= farm.Hands || item >= len(a.frames) || a.frames[item] == nil || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	op := ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(math.Trunc(x), math.Trunc(y))
	dst.DrawImage(a.frames[item], &op)
	return true
}

// Caption adds the icon only when the complete label and a separated icon
// fit. Its return value is how far the existing text rail may safely shift.
func (a *Art) Caption(dst *ebiten.Image, item int, x, y, labelWidth, available float64, hc bool) float64 {
	if !(labelWidth >= 0 && available-labelWidth >= LabelGap) || !a.Draw(dst, item, x, y, hc) {
		return 0
	}
	return LabelGap
}
