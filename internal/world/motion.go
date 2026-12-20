package world

import "math"

func WalkSpeed(slow, sprint bool) float64 {
	if slow {
		return WalkingSpeed * 0.55
	}
	if sprint {
		return SprintingSpeed
	}
	return WalkingSpeed
}
func MoveVector(keys, pad Vec) Vec {
	if keys == (Vec{}) {
		return pad
	}
	if keys.X != 0 && keys.Y != 0 {
		return keys.Scale(0.70710678)
	}
	return keys
}
func RainRoadSpeed(a Area, p Vec, speed float64, raining bool) float64 {
	if speed != WalkingSpeed || !raining {
		return speed
	}
	road := func(x, y, w, h float64) bool { return p.X >= x+7 && p.X < x+w-7 && p.Y >= y+7 && p.Y < y+h-7 }
	if a == Farm && (road(127, 363, 1380, 53) || road(1359, 378, 106, 231)) || a == Town && road(108, 467, 1390, 87) {
		return speed * 1.08
	}
	return speed
}
func RailCell(x, y int) bool {
	if x < FieldWest || x > FieldEast || y < FieldNorth || y > FieldSouth {
		return false
	}
	if x == FieldWest {
		return true
	}
	if x == FieldEast {
		return y < 31 || y > 33
	}
	return y == FieldSouth && (x < 37 || x > 41)
}
func RailMask(x, y int) int {
	v := 0
	if RailCell(x, y-1) {
		v |= 1
	}
	if RailCell(x+1, y) {
		v |= 2
	}
	if RailCell(x, y+1) {
		v |= 4
	}
	if RailCell(x-1, y) {
		v |= 8
	}
	return v
}
func footprint(p, c Vec, l, t, r, b float64) bool {
	return p.X >= c.X+l-PlayerRadius && p.X <= c.X+r+PlayerRadius && p.Y >= c.Y+t-PlayerRadius && p.Y <= c.Y+b+PlayerRadius
}
func RailContains(p Vec) bool {
	if p.X < (FieldWest-1)*Tile || p.X > (FieldEast+2)*Tile || p.Y < (FieldNorth-1)*Tile || p.Y > (FieldSouth+2)*Tile {
		return false
	}
	c, r := int(p.X)/Tile, int(p.Y)/Tile
	if c > FieldWest+1 && c < FieldEast-1 && r < FieldSouth-1 {
		return false
	}
	for y := r - 1; y <= r+1; y++ {
		for x := c - 1; x <= c+1; x++ {
			if !RailCell(x, y) {
				continue
			}
			mask := RailMask(x, y)
			l, t, h, b := -2., -2., 2., 2.
			if mask&8 != 0 {
				l = -8
			}
			if mask&2 != 0 {
				h = 8
			}
			if mask&1 != 0 {
				t = -8
			}
			if mask&4 != 0 {
				b = 8
			}
			mid := Vec{float64(x*Tile + 8), float64(y*Tile + 8)}
			if footprint(p, mid, l, -2, h, 2) || footprint(p, mid, -2, t, 2, b) {
				return true
			}
		}
	}
	return false
}
func Blocks(a Area, from, to Vec) bool {
	enter := func(c Vec, l, t, r, b float64) bool {
		return footprint(to, c, l, t, r, b) && !footprint(from, c, l, t, r, b)
	}
	if a == Farm {
		return RailContains(to) && !RailContains(from) || enter(BedPos, -40, -59, 40, -8) || enter(ProcessPos, -40, -59, 40, -8) || enter(PenPos(2), -52, -24, 52, 23)
	}
	if a != Town {
		return true
	}
	for _, c := range Stalls {
		if enter(c, -38, -25, 38, -4) {
			return true
		}
	}
	return enter(FountainPos, -32, -25, 32, 24)
}

// Slide tests each axis separately in pieces of at most 9 units. A legacy
// position already inside a newly added obstacle may move back out of it.
func Slide(a Area, from, delta Vec) Vec {
	if !finite(from.X) || !finite(from.Y) || !finite(delta.X) || !finite(delta.Y) {
		return from
	}
	// The playable map bounds the greatest useful move; normal game frames travel <16 units.
	if math.Abs(delta.X) > WorldW*4 || math.Abs(delta.Y) > WorldH*4 {
		return from
	}
	n := max(1, int(math.Max(math.Abs(delta.X), math.Abs(delta.Y))/9)+1)
	d := delta.Scale(1 / float64(n))
	p := from
	for i := 0; i < n; i++ {
		nx := Vec{clamp(p.X+d.X, 36, WorldW-36), p.Y}
		if !Blocks(a, p, nx) {
			p = nx
		}
		ny := Vec{p.X, clamp(p.Y+d.Y, 36, WorldH-36)}
		if !Blocks(a, p, ny) {
			p = ny
		}
	}
	return p
}
