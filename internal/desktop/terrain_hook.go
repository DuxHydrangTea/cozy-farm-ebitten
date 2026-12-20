package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
)

func (g *Game) terrainPath(dst *ebiten.Image, x, y, w, h float64) {
	if !g.highContrast && g.terrain != nil && g.terrain.Path(dst, image.Rect(int(x), int(y), int(math.Ceil(x+w)), int(math.Ceil(y+h)))) {
		g.terrainRoles.Paths++
		return
	}
	path(dst, x, y, w, h)
}
func (g *Game) plantedSoil(dst *ebiten.Image, x, y, z float64) bool {
	if g.highContrast || g.terrain == nil {
		return false
	}
	if !g.plantTileChecked {
		g.plantTileChecked = true
		im := ebiten.NewImage(16, 16)
		if g.terrain.Soil(im, 0, 0, true) {
			g.plantTile = im
		} else {
			im.Deallocate()
		}
	}
	if g.plantTile == nil {
		return false
	}
	var op ebiten.DrawImageOptions
	op.GeoM.Scale(z, z)
	op.GeoM.Translate(x-8*z, y-8*z)
	op.Filter = ebiten.FilterNearest
	dst.DrawImage(g.plantTile, &op)
	return true
}
func (g *Game) terrainBackdropKey() int {
	n := g.state.Area*128 + g.state.Level*16 + farm.Season(g.state.Day)*4
	if g.vi {
		n++
	}
	if g.highContrast {
		n += 2
	}
	return n
}
