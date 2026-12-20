package fieldart

import (
	"cozyfarm.local/golang/internal/localart"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"os"
)

const (
	Dry      = "Tiles/FarmLand/FarmLand_Tile.png"
	Occupied = "Tiles/FarmLand/FarmLand_Wet_Tile.png" // darker occupied soil, not an irrigation state
)

type Art struct {
	dry, dark *ebiten.Image
	accents   [2][4]*ebiten.Image
	cells     [2][256]*ebiten.Image
	last      Layout
	bed       *ebiten.Image
}

func sheets(root string) (image.Image, image.Image) {
	if root == "" {
		return nil, nil
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, nil
	}
	defer r.Close()
	return localart.ReadPNG(r, Dry, 112, 128), localart.ReadPNG(r, Occupied, 112, 128)
}

// The dry source has an opaque sandy surround. The companion footprint allows
// seasonal grass to remain visible outside each bed. Keep a one-pixel authored
// dry border; never fill the spare 556+ cells with individually outlined tiles.
func composeDry(d, w image.Image) *image.NRGBA {
	if d == nil || w == nil {
		return nil
	}
	out := image.NewNRGBA(d.Bounds())
	for _, idx := range frames {
		x0, y0 := idx%7*16, idx/7*16
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				sx, sy := x+x0, y+y0
				_, _, _, a := w.At(sx, sy).RGBA()
				if a == 0 {
					for _, v := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
						xx, yy := x+v[0], y+v[1]
						if xx < 0 || xx > 15 || yy < 0 || yy > 15 {
							continue
						}
						_, _, _, ca := w.At(x0+xx, y0+yy).RGBA()
						if ca != 0 {
							a = 65535
							break
						}
					}
				}
				if a != 0 {
					p := color.NRGBAModel.Convert(d.At(sx, sy)).(color.NRGBA)
					out.SetNRGBA(sx, sy, p)
				}
			}
		}
	}
	return out
}
func Load(root string) *Art {
	d, w := sheets(root)
	a := newArt(d, w)
	a.prepareDetails(root, d, w)
	return a
}
func newArt(d, w image.Image) *Art {
	if d == nil || w == nil || d.Bounds() != image.Rect(0, 0, 112, 128) || w.Bounds() != d.Bounds() || VerifiedMasks(w) != 47 {
		return nil
	}
	a := &Art{dry: ebiten.NewImageFromImage(composeDry(d, w)), dark: ebiten.NewImageFromImage(w)}
	for m, id := range frames {
		x, y := id%7*16, id/7*16
		rect := image.Rect(x, y, x+16, y+16)
		a.cells[0][m] = a.dry.SubImage(rect).(*ebiten.Image)
		a.cells[1][m] = a.dark.SubImage(rect).(*ebiten.Image)
	}
	return a
}
func (a *Art) Available() bool { return a != nil && a.dry != nil && a.dark != nil }
func (a *Art) Close() {
	if a == nil {
		return
	}
	if a.bed != nil {
		a.bed.Deallocate()
	}
	if a.dry != nil {
		a.dry.Deallocate()
	}
	if a.dark != nil {
		a.dark.Deallocate()
	}
	for _, row := range a.accents {
		for _, im := range row {
			if im != nil {
				im.Deallocate()
			}
		}
	}
	*a = Art{}
}

// DrawFallow stamps the static backdrop only. It must not invalidate the
// separate cultivated layer or make the unused field look ready to harvest.
func (a *Art) DrawFallow(dst *ebiten.Image) bool {
	if !a.Available() || dst == nil {
		return false
	}
	b := fallowBeds()
	for id, kind := range b {
		if kind == 0 {
			continue
		}
		mask := b.Mask(id, 1)
		x, y := world.FieldLeft+id%world.FieldCols, world.FieldTop+id/world.FieldCols
		var op ebiten.DrawImageOptions
		op.GeoM.Translate(float64(x*16), float64(y*16))
		op.ColorScale.ScaleAlpha(0.58)
		dst.DrawImage(a.cells[0][mask], &op)
		if detail := a.stamp(0, id, mask); detail != nil && id%3 != 0 {
			dst.DrawImage(detail, &op)
		}
	}
	return true
}

// Layer rebuilds only for actual allocation, plant/harvest, or transplants.
// Weather, clock, growth, hover, renders and gradual fertilizer do not invalidate it.
func (a *Art) Layer(l Layout) *ebiten.Image {
	if !a.Available() {
		return nil
	}
	if a.bed != nil && a.last == l {
		return a.bed
	}
	if a.bed == nil {
		a.bed = ebiten.NewImage(world.FieldCols*16, world.FieldRows*16)
	} else {
		a.bed.Clear()
	}
	a.last = l
	b := l.Beds()
	for mode := 0; mode < 2; mode++ {
		kind := uint8(1 << mode)
		for id, v := range b {
			if v&kind == 0 {
				continue
			}
			mask := b.Mask(id, kind)
			im := a.cells[mode][mask]
			if im == nil {
				continue
			}
			op := &ebiten.DrawImageOptions{}
			op.Filter = ebiten.FilterNearest
			op.GeoM.Translate(float64(id%world.FieldCols*16), float64(id/world.FieldCols*16))
			a.bed.DrawImage(im, op)
			if accent := a.stamp(mode, id, mask); accent != nil {
				a.bed.DrawImage(accent, op)
			}
		}
	}
	return a.bed
}
