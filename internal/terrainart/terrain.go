// Package terrainart renders the verified local 16px ground/fence tile layers.
// It does not move a cell, touch collision, create game state or write art files.
package terrainart

import (
	"image"
	"image/draw"
	"os"

	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

const tile = 16
const block = 256
const worldW, worldH = 1600, 1000

var names = [...]string{
	"Tiles/Grass/Grass_1_Middle.png", "Tiles/Grass/Grass_2_Middle.png",
	"Tiles/Grass/Grass_3_Middle.png", "Tiles/Grass/Grass_4_Middle.png",
	"Tiles/Grass/Path_Middle.png", "Tiles/FarmLand/FarmLand_Tile_Squared_01.png",
	"Tiles/FarmLand/FarmLand_Tile_Squared_02.png", "Outdoor decoration/Fences.png",
}

// Copied from source FIELD_RAIL_SPRITES (N,E,S,W = bits 1,2,4,8).
var railIndex = [...]int{12, 8, 1, 13, 0, 4, 5, 9, 3, 15, 2, 14, 7, 11, 6, 10}

type Art struct {
	sheet [8]*ebiten.Image
	rail  [16]*ebiten.Image
	draws Report
}
type Report struct{ Grass, Paths, Soils, Fences int }

func inspect(root string) (loaded [8]image.Image, report Report) {
	if root == "" {
		return
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return
	}
	defer r.Close()
	for i, name := range names {
		size := tile
		if i == 7 {
			size = 64
		}
		loaded[i] = localart.ReadPNG(r, name, size, size)
		if loaded[i] == nil {
			continue
		}
		switch {
		case i < 4:
			report.Grass++
		case i == 4:
			report.Paths++
		case i < 7:
			report.Soils++
		default:
			report.Fences++
		}
	}
	return
}
func Inspect(root string) Report { _, r := inspect(root); return r }
func Load(root string) *Art {
	a := new(Art)
	imgs, _ := inspect(root)
	for i, src := range imgs {
		if src == nil {
			continue
		}
		if i < 5 {
			// A precomposed 16x16-tile block reduces a complete map from ~6300
			// submissions to ~28. The world-aligned phase is identical per pixel.
			s := image.NewNRGBA(image.Rect(0, 0, block, block))
			for y := 0; y < block; y += tile {
				for x := 0; x < block; x += tile {
					draw.Draw(s, image.Rect(x, y, x+tile, y+tile), src, image.Point{}, draw.Src)
				}
			}
			a.sheet[i] = ebiten.NewImageFromImage(s)
		} else {
			a.sheet[i] = ebiten.NewImageFromImage(src)
		}
	}
	if a.sheet[7] != nil {
		for mask, id := range railIndex {
			x, y := 16*(id%4), 16*(id/4)
			a.rail[mask] = a.sheet[7].SubImage(image.Rect(x, y, x+16, y+16)).(*ebiten.Image)
		}
	}
	return a
}

// Drawn counts successful production draws, without ever exposing art pixels.
func (a *Art) Drawn() Report {
	if a == nil {
		return Report{}
	}
	return a.draws
}
func (a *Art) Close() {
	if a == nil {
		return
	}
	for i, im := range a.sheet {
		if im != nil {
			im.Deallocate()
			a.sheet[i] = nil
		}
	}
	a.rail = [16]*ebiten.Image{}
}

func emitTile(d, src *ebiten.Image, x, y int) {
	op := ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(float64(x), float64(y))
	d.DrawImage(src, &op)
}
func fragments(rect image.Rectangle, yield func(src, dst image.Rectangle)) {
	rect = rect.Intersect(image.Rect(0, 0, worldW, worldH))
	if rect.Empty() {
		return
	}
	for y := rect.Min.Y / block * block; y < rect.Max.Y; y += block {
		for x := rect.Min.X / block * block; x < rect.Max.X; x += block {
			dst := image.Rect(x, y, x+block, y+block).Intersect(rect)
			src := dst.Sub(image.Pt(x, y))
			yield(src, dst)
		}
	}
}
func (a *Art) repeat(d *ebiten.Image, index int, rect image.Rectangle) bool {
	if a == nil || d == nil || index < 0 || index >= 5 || a.sheet[index] == nil {
		return false
	}
	rect = rect.Intersect(d.Bounds()).Intersect(image.Rect(0, 0, worldW, worldH))
	if rect.Empty() {
		return false
	}
	fragments(rect, func(src, dst image.Rectangle) {
		im := a.sheet[index]
		if src != im.Bounds() {
			im = im.SubImage(src).(*ebiten.Image)
		}
		emitTile(d, im, dst.Min.X, dst.Min.Y)
	})
	return true
}
func (a *Art) Grass(d *ebiten.Image, season int, rect image.Rectangle) bool {
	if season < 0 || season >= 4 {
		return false
	}
	if a.repeat(d, season, rect) {
		a.draws.Grass++
		return true
	}
	return false
}
func (a *Art) Path(d *ebiten.Image, rect image.Rectangle) bool {
	if a.repeat(d, 4, rect) {
		a.draws.Paths++
		return true
	}
	return false
}
func cellDraw(d, src *ebiten.Image, x, y int) bool {
	if d == nil || src == nil {
		return false
	}
	dst := image.Rect(x, y, x+tile, y+tile)
	clipped := dst.Intersect(d.Bounds()).Intersect(image.Rect(0, 0, worldW, worldH))
	if clipped.Empty() {
		return false
	}
	if clipped != dst {
		t := clipped.Sub(image.Pt(x, y)).Add(src.Bounds().Min)
		src = src.SubImage(t).(*ebiten.Image)
	}
	emitTile(d, src, clipped.Min.X, clipped.Min.Y)
	return true
}
func (a *Art) Soil(d *ebiten.Image, x, y int, planted bool) bool {
	if a == nil {
		return false
	}
	i := 5
	if planted {
		i++
	}
	if cellDraw(d, a.sheet[i], x, y) {
		a.draws.Soils++
		return true
	}
	return false
}
func (a *Art) Fence(d *ebiten.Image, x, y, mask int) bool {
	if a == nil || mask < 0 || mask > 15 {
		return false
	}
	if cellDraw(d, a.rail[mask], x, y) {
		a.draws.Fences++
		return true
	}
	return false
}
