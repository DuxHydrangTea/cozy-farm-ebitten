package river

// Decode-only test of a historical raster shoreline. Bounds are inclusive
// native pixel indices. Current movement never rounds the swept sole to pixels.
func shoreRowsOverlap(rows [Tile]uint16, p Cell, l, t, rr, bb int) bool {
	x, y := p.Col*Tile, p.Row*Tile
	left, right := max(0, l-x), min(Tile-1, rr-x)
	top, bottom := max(0, t-y), min(Tile-1, bb-y)
	if left > right || top > bottom {
		return false
	}
	mask := uint16(0xffff) << left & (uint16(0xffff) >> (Tile - 1 - right))
	for row := top; row <= bottom; row++ {
		if rows[row]&mask != 0 {
			return true
		}
	}
	return false
}
