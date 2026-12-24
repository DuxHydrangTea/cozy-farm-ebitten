package cropart

import (
	"math"

	"cozyfarm.local/golang/internal/world/river"
)

// InspectExtent returns native half-width and visible height above the planting
// pivot using the loaded frame's measured alpha tip (not the transparent sheet).
// It deliberately ignores fleeting lean/gesture animation: a label must not bob.
func (a *RiverArt) InspectExtent(kind river.Crop, growth float64) (int, int) {
	n, sx, sy := riverGrowthFrame(growth, growth >= 1)
	if a != nil {
		f := a.frames[kind]
		if frame := f.growth[n]; frame != nil {
			return int(math.Ceil(float64(frame.Bounds().Dx()) * sx / 2)), int(math.Ceil(float64(f.canopy[n]) * sy))
		}
	}
	return 3, int(math.Ceil(2 + 6*growth))
}
