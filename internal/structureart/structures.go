// Package structureart draws three source-mapped Farm landmarks in ordinary
// art mode. Anchors never change world collision, shop reach or plot geometry.
package structureart

import (
	"image"
	"math"
	"os"

	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

type Kind int

const (
	House Kind = iota
	Workshop
	Chest
)

type spec struct {
	path                    string
	w, h                    int
	src                     image.Rectangle
	pivotX, pivotY, offsetY float64
}

// See FARM_STRUCTURE_ART in farm_structure_art.odin. A chest frame is the
// closed first tile, not an inventory icon or a seat.
var specs = [...]spec{
	{"Buildings/Buildings/Houses/Wood/House_1_Wood_Base_Red.png", 96, 128, image.Rect(13, 1, 83, 115), 35, 113, -8},
	{"Buildings/Buildings/Unique_Buildings/Blacksmith_House/Blacksmith_House_Red.png", 160, 128, image.Rect(13, 1, 150, 122), 68.5, 120, -8},
	{"Buildings/House_Decor/Chest_Anim.png", 96, 16, image.Rect(0, 0, 16, 16), 8, 15, 7},
}

type Art struct{ parent, frame [len(specs)]*ebiten.Image }

func Load(root string) (*Art, int) {
	a := new(Art)
	count := 0
	if root == "" {
		return a, 0
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return a, 0
	}
	defer r.Close()
	for i, s := range specs {
		if im := localart.ReadPNG(r, s.path, s.w, s.h); im != nil {
			p := ebiten.NewImageFromImage(im)
			a.parent[i] = p
			a.frame[i] = p.SubImage(s.src).(*ebiten.Image)
			count++
		}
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
func (a *Art) Draw(dst *ebiten.Image, kind Kind, x, y, zoom float64, highContrast bool) bool {
	if a == nil || highContrast || dst == nil || kind < 0 || int(kind) >= len(specs) || a.frame[kind] == nil || !(zoom > 0 && zoom <= 16) || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	s := specs[kind]
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(-s.pivotX, s.offsetY-s.pivotY)
	op.GeoM.Scale(zoom, zoom)
	op.GeoM.Translate(x, y)
	dst.DrawImage(a.frame[kind], &op)
	return true
}
