package rivercontent

import (
	"fmt"
	"image"
)

// HUD areas are descriptive; moving between them never changes the save zone,
// collision, controls or merchant ownership. Authored half-open cell rectangles.
type TownArea struct {
	Name string `json:"name"`
	Rect [4]int `json:"rect"`
}

func (a TownArea) bounds() image.Rectangle {
	q := a.Rect
	return image.Rect(q[1], q[0], q[1]+q[3], q[0]+q[2])
}
func (t *TownSpec) areaLabelsOK() error {
	if len(t.Areas) > 12 {
		return fmt.Errorf("town.areas: too many labels")
	}
	for k, a := range t.Areas {
		q := a.Rect
		if !townText(a.Name, 32) || q[2] < 1 || q[3] < 1 || q[2] > t.Rows || q[3] > t.Cols || q[0] < 0 || q[1] < 0 || q[0] > t.Rows-q[2] || q[1] > t.Cols-q[3] {
			return fmt.Errorf("town.areas[%d]: invalid name or cell bounds", k)
		}
		for _, b := range t.Areas[:k] {
			if a.bounds().Overlaps(b.bounds()) {
				return fmt.Errorf("town.areas[%d]: ambiguous overlapping labels", k)
			}
		}
	}
	return nil
}
func (t *TownSpec) AreaLabel(row, col int) string {
	p := image.Pt(col, row)
	for _, a := range t.Areas {
		if p.In(a.bounds()) {
			return a.Name
		}
	}
	return ""
}
