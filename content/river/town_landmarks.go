package rivercontent

import (
	"fmt"
	"strings"
)

// GPU surfaces, route searches and authored extents share one bound: at most
// 2048 pixels on an axis and eight MiB per native RGBA panorama/ground layer.
func TownExtentOK(rows, cols int) bool {
	return 8 <= rows && rows <= 128 && 8 <= cols && cols <= 128 && rows*cols <= 8192
}

// A cartographic point, not a new zone, fast-travel target, obstacle or save ID.
type TownLandmark struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Cell [2]int `json:"cell"`
}

func (t *TownSpec) Landmark(id string) (TownLandmark, bool) {
	for _, p := range t.Landmarks {
		if p.ID == id {
			return p, true
		}
	}
	return TownLandmark{}, false
}
func addTownLandmarks(t *TownSpec, ids map[string]bool, goals map[[2]int]string) error {
	if len(t.Landmarks) > 4 {
		return fmt.Errorf("town.landmarks: at most four featured map points")
	}
	for i, p := range t.Landmarks {
		if !validID(p.ID) || ids[p.ID] || strings.HasSuffix(p.ID, "-f8") || !townText(p.Name, 48) || !townIn(p.Cell, t.Rows, t.Cols) {
			return fmt.Errorf("town.landmarks[%d]: invalid or duplicate id/name/cell", i)
		}
		if label, used := goals[p.Cell]; used {
			return fmt.Errorf("town.landmarks[%d] (%s): cell conflicts with %s", i, p.ID, label)
		}
		ids[p.ID] = true
		goals[p.Cell] = "landmark " + p.ID
	}
	return nil
}
