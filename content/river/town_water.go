package rivercontent

import (
	"fmt"
	"image"
)

// A pond reuses the active terrain document's real shore. Adjacent rectangles
// describe one body of water, not independent decorative blue stamps.
func (t *TownSpec) WaterMask(row, col int) (uint8, bool) {
	m, ok := t.water[[2]int{row, col}]
	return m, ok
}
func (t *TownSpec) WaterBounds(yield func(image.Rectangle) bool) {
	for _, r := range t.WaterPatches {
		if !yield(image.Rect(r[1]*16, r[0]*16, (r[1]+r[3])*16, (r[0]+r[2])*16)) {
			return
		}
	}
}
func validateTownWater(t *TownSpec, solids []image.Rectangle) error {
	t.water = nil
	if len(t.WaterPatches) == 0 {
		return nil
	}
	if len(t.WaterPatches) > 64 {
		return fmt.Errorf("town.water_patches: at most 64 disjoint patches")
	}
	cells := make(map[[2]int]uint8)
	for i, q := range t.WaterPatches {
		y, x, h, w := q[0], q[1], q[2], q[3]
		if y < 1 || x < 1 || h < 1 || w < 1 || h >= t.Rows || w >= t.Cols || y >= t.Rows-h || x >= t.Cols-w || h*w > 512-len(cells) {
			return fmt.Errorf("town.water_patches[%d]: invalid bounds, missing dry margin, or over 512 water cells", i)
		}
		box := image.Rect(x*16, y*16, (x+w)*16, (y+h)*16)
		for _, b := range solids {
			if b.Overlaps(box) {
				return fmt.Errorf("town.water_patches[%d]: overlaps a fixture or boundary contact", i)
			}
		}
		for r := y; r < y+h; r++ {
			for c := x; c < x+w; c++ {
				p := [2]int{r, c}
				if _, dup := cells[p]; dup || t.GroundAt(r, c) != "grass" {
					return fmt.Errorf("town.water_patches[%d]: overlapping patch or non-meadow backing at %v", i, p)
				}
				cells[p] = 0
			}
		}
	}
	for p := range cells {
		bit := uint8(1)
		var mask uint8
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if dx == 0 && dy == 0 {
					continue
				}
				if _, ok := cells[[2]int{p[0] + dy, p[1] + dx}]; ok {
					mask |= bit
				}
				bit <<= 1
			}
		}
		cells[p] = mask
	}
	t.water = cells
	return nil
}
