// Package fieldart renders the actual cultivated field footprint independently of
// simulation and original save IDs. It never restricts which of the 592 cells
// may be planted in or moved to.
package fieldart

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

type Layout struct {
	IDs      [world.FieldSlots]uint16
	Occupied uint64
}

func Snapshot(s *farm.State) (l Layout) {
	if s == nil {
		return
	}
	for i := 0; i < farm.PlotCapacity(s.Level); i++ {
		k := world.FieldSlotID(&s.FieldCells, i)
		if k < 0 || k >= world.FieldCount {
			continue
		}
		l.IDs[i] = uint16(k + 1)
		if s.Plots[i].Crop != farm.CropNone {
			l.Occupied |= uint64(1) << i
		}
	}
	return
}

type Beds [world.FieldCount]uint8

// Leave strips of living grass between broad swathes of unworked soil.
// The stepped margins follow the native tile grid and stay fixed across seasons.
func fallowBeds() (b Beds) {
	// Centers and radii in field-local tiles. Overlapping patches share edges.
	for _, patch := range [...][4]int{
		{5, 3, 5, 3}, {10, 5, 4, 2}, {20, 3, 6, 2}, {31, 4, 4, 3},
		{4, 12, 4, 2}, {13, 11, 6, 3}, {24, 10, 4, 2}, {30, 12, 5, 2},
	} {
		cx, cy, rx, ry := patch[0], patch[1], patch[2], patch[3]
		for id := range b {
			dx, dy := id%world.FieldCols-cx, id/world.FieldCols-cy
			if dx*dx*ry*ry+dy*dy*rx*rx < rx*rx*ry*ry {
				b[id] = 1
			}
		}
	}
	return
}

func (l Layout) Beds() (b Beds) {
	for i, id := range l.IDs {
		if id == 0 || int(id) > len(b) {
			continue
		}
		b[id-1] |= 1
		if l.Occupied&(uint64(1)<<i) != 0 {
			b[id-1] |= 2
		}
	}
	return
}
func (b *Beds) has(x, y int, kind uint8) bool {
	return x >= 0 && x < world.FieldCols && y >= 0 && y < world.FieldRows && b[y*world.FieldCols+x]&kind != 0
}
func (b *Beds) Mask(id int, kind uint8) uint8 {
	if id < 0 || id >= len(b) || b[id]&kind == 0 {
		return 0
	}
	x, y := id%world.FieldCols, id/world.FieldCols
	m := uint8(0)
	for i, p := range [8][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}, {1, -1}, {1, 1}, {-1, 1}, {-1, -1}} {
		if b.has(x+p[0], y+p[1], kind) {
			m |= 1 << i
		}
	}
	// A blob corner only exists if both adjacent cardinal edges continue.
	for i, bits := range [4]uint8{3, 6, 12, 9} {
		if m&bits != bits {
			m &^= 16 << i
		}
	}
	return m
}

// Authored FarmLand sheets are a 7x8 pack of 47 valid blobs. Cardinals use
// the four edge alpha runs and NE/SE/SW/NW use corner alpha in its companion
// matte. All 47 verified bit patterns and frame ordinals are unique.
var frames = map[uint8]int{
	0: 0, 1: 21, 2: 22, 3: 18, 4: 7, 5: 14, 6: 4, 7: 11, 8: 24, 9: 20, 10: 23, 11: 19, 12: 6, 13: 13, 14: 5, 15: 12,
	19: 15, 23: 28, 27: 37, 31: 51, 38: 1, 39: 35, 46: 30, 47: 44, 55: 8, 63: 50, 76: 3, 77: 38, 78: 29, 79: 45,
	95: 34, 110: 2, 111: 43, 127: 33, 137: 17, 139: 36, 141: 31, 143: 52, 155: 16, 159: 42, 175: 27, 191: 26,
	205: 10, 207: 49, 223: 25, 239: 32, 255: 9,
}

func Frame(mask uint8) (int, bool) { v, ok := frames[mask]; return v, ok }
