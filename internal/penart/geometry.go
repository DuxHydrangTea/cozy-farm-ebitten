package penart

import (
	"image"
	"math"
)

const (
	PondWidth     = 120
	PondHeight    = 72
	PondColumns   = (PondWidth + 15) / 16
	PondRows      = (PondHeight + 15) / 16
	BridgeColumns = 3
	BridgeRows    = 2
	RippleFrames  = 8
)

type Tile struct {
	Src  image.Rectangle
	X, Y float64
}

type Bounds struct{ X, Y, Width, Height float64 }

func finite(n float64) bool          { return !math.IsNaN(n) && !math.IsInf(n, 0) }
func validDraw(x, y, z float64) bool { return finite(x) && finite(y) && z > 0 && z <= 16 }

// SpriteBounds is display-only: the anchor is always the existing pen center.
func SpriteBounds(role Role, x, y, z float64) (Bounds, bool) {
	if role >= RoleCount || sprites[role].src.Empty() || !validDraw(x, y, z) {
		return Bounds{}, false
	}
	r := sprites[role]
	return Bounds{x + (r.shiftX-r.footX)*z, y + (r.shiftY-r.footY)*z, float64(r.src.Dx()) * z, float64(r.src.Dy()) * z}, true
}

// Patch preserves the outside 16-pixel rims and clips only the last
// middle repeat. These are the same rows/columns as terrain_patch_axis.
func patch(n, extent int) (band, offset, size int) {
	count := (extent + 15) / 16
	offset, size = n*16, 16
	if n == 0 {
		return 0, offset, size
	}
	if n == count-1 {
		return 2, extent - 16, size
	}
	return 1, offset, min(16, extent-16-offset)
}

// ShoreCell coordinates are relative to the actual Duck pen anchor;
// the source y+3 visual shift has already been applied.
func ShoreCell(col, row int) (Tile, bool) {
	if col < 0 || col >= PondColumns || row < 0 || row >= PondRows {
		return Tile{}, false
	}
	u, dx, w := patch(col, PondWidth)
	v, dy, h := patch(row, PondHeight)
	return Tile{image.Rect(u*16, v*16, u*16+w, v*16+h), float64(dx) - PondWidth/2, float64(dy) - PondHeight/2 + 3}, true
}

func RippleCell(col, row int, elapsed float64, reduced bool) (Tile, bool) {
	if col <= 0 || col >= PondColumns-1 || row <= 0 || row >= PondRows-1 {
		return Tile{}, false
	}
	q, _ := ShoreCell(col, row)
	phase := 0.
	if !reduced && elapsed > 0 && finite(elapsed) {
		phase = math.Mod(elapsed, 2)
	}
	frame := (int(phase*4) + (col-1)*2) % RippleFrames
	q.Src = image.Rect(frame*16, 0, frame*16+q.Src.Dx(), q.Src.Dy())
	return q, true
}

// BridgeCell is the original 3x2 walk-up boardwalk, not a new bridge
// across water. The deeper atlas rows contain posts and are never drawn.
func BridgeCell(col, row int) (Tile, bool) {
	if col < 0 || col >= BridgeColumns || row < 0 || row >= BridgeRows {
		return Tile{}, false
	}
	return Tile{image.Rect(16*col, 0, 16*(col+1), 16), float64(16*col - 24), float64(16*row + 44)}, true
}
