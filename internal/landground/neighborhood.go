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

// Farmland uses the same topology as Neighborhood, with its 3x3 core
// one column to the right and its four inside corners four columns over.
func Farmland(joined func(dc, dr int) bool) [4]image.Point {
	src := Neighborhood(joined)
	for i, p := range src {
		if p.Y >= 3*Tile {
			src[i].X += 4 * Tile
		} else {
			src[i].X += Tile
		}
	}
	return src
}

// SoilVertex returns four source quadrants for the 16px patch shared by
// NW, NE, SW, SE plots (bits 0..3). The caller skips empty vertices.
func SoilVertex(mask int) (src [4]image.Point) {
	const inset = 4
	for i := range src {
		x, y := i%2, i/2
		u, v := Tile, Tile
		if mask&(1<<i) == 0 && mask&(1<<(i^1)) != 0 && mask&(1<<(i^2)) != 0 {
			// Two diagonal plots share a dirt bridge between opposite inside corners.
			u, v = 18-20*x, 3*Tile+18-20*y
		} else {
			if mask&5 == 0 {
				u = inset
			} else if mask&10 == 0 {
				u = 2*Tile - inset
			}
			if mask&3 == 0 {
				v = inset
			} else if mask&12 == 0 {
				v = 2*Tile - inset
			}
		}
		src[i] = image.Pt(u+x*Half, v+y*Half)
	}
	return
}
