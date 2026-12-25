package desktop

import (
	"cozyfarm.local/golang/internal/desktop/art/original_ui"
	e "github.com/hajimehoshi/ebiten/v2"
	"math"
)

const originalUIPrefix = "original_ui."

// drawOriginalUIIcon is a draw-only decorative cue. No input, progression,
// clock, focus or hit target is altered. Missing art falls back to the label.
// Integer origins/scales retain crisp pixels on the 1280x720 logical canvas.
func (g *riverGame) drawOriginalUIIcon(dst *e.Image, key string, x, y float64, scale int) bool {
	if scale != 1 && scale != 2 {
		return false
	}
	cacheKey := originalUIPrefix + key
	icon := g.art[cacheKey]
	if icon == nil {
		im, err := originalui.Load(key)
		if err != nil {
			return false
		}
		if g.art == nil {
			g.art = make(map[string]*e.Image)
		}
		icon = e.NewImageFromImage(im)
		g.art[cacheKey] = icon
	}
	op := e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(float64(scale), float64(scale))
	op.GeoM.Translate(math.Round(x), math.Round(y))
	dst.DrawImage(icon, &op)
	return true
}
