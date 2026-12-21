package landground

import "image"

// Neighborhood reuses the road autotiler for independent maps and compatible
// 3×5 sheets. Coordinates in the result are relative to the sheet's origin.
func Neighborhood(joined func(dc, dr int) bool) [4]image.Point {
	var g grid
	for y := -1; y <= 1; y++ {
		for x := -1; x <= 1; x++ {
			g[y+1][x+1] = joined(x, y)
		}
	}
	var src [4]image.Point
	corner, whole := g.corner(1, 1)
	// The painted rim straddles the half-tile seam. Preserve the entire
	// straight edge, including the inward-facing shadow.
	if !whole {
		open := 0
		for _, d := range []image.Point{{X: -1}, {X: 1}, {Y: -1}, {Y: 1}} {
			if !g.road(1+d.X, 1+d.Y) {
				open++
				corner = image.Pt((1+d.X)*Tile, (6+d.Y)*Tile)
			}
		}
		whole = open == 1
	}
	for i := range src {
		x, y := i%2, i/2
		pos := corner.Add(image.Pt(x*Half, y*Half))
		if !whole {
			pos = g.quarter(1, 1, x, y).Min
		}
		src[i] = pos.Sub(image.Pt(0, 5*Tile))
	}
	return src
}
