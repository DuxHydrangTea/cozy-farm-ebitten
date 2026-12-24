package rivercontent

import (
	"fmt"
	"strings"
)

// A surface ID participates in topology, not physics. Rectangles are native
// x,y,width,height in a single existing sheet. Each mode has a different
// artist template; invalid mixed templates are not silently guessed.
type TownFloorMaterial struct {
	ID            string            `json:"id"`
	Mode          string            `json:"mode"`
	Asset         string            `json:"asset"`
	OpenTo        []string          `json:"open_to"`
	ContinuousRim bool              `json:"continuous_rim,omitempty"`
	GrassOverlap  *TownGrassOverlap `json:"grass_overlap,omitempty"`
	Fill          *[4]int           `json:"fill,omitempty"`
	Outer         *[4]int           `json:"outer,omitempty"`
	Inner         *[4]int           `json:"inner,omitempty"`
	Sheet         *[4]int           `json:"sheet,omitempty"`
}

// TownGrassOverlap is an optional 3x5 transparent-centre grass atlas. A
// different source asset supplies only the meadow edge, not new terrain.
type TownGrassOverlap struct {
	Asset  string `json:"asset"`
	Source [4]int `json:"source"`
}

func (m TownFloorMaterial) Frames(yield func(string, [4]int) bool) {
	for _, r := range []struct {
		id string
		q  *[4]int
	}{{"fill", m.Fill}, {"outer", m.Outer}, {"inner", m.Inner}, {"sheet", m.Sheet}} {
		if r.q != nil && !yield("town.floor_materials."+m.ID+"."+r.id, *r.q) {
			return
		}
	}
}
func validateTownFloors(t *TownSpec) (map[string]bool, error) {
	ids := map[string]bool{"grass": true, "road": true, "plaza": true}
	if len(t.FloorMaterials) > 8 {
		return nil, fmt.Errorf("town.floor_materials: at most eight authored materials")
	}
	placed := map[string]bool{}
	for _, m := range t.FloorMaterials {
		if !validID(m.ID) || m.ID == "grass" || placed[m.ID] {
			return nil, fmt.Errorf("town.floor_materials: invalid/duplicate ID %q", m.ID)
		}
		ids[m.ID] = true
		placed[m.ID] = true
	}
	for _, m := range t.FloorMaterials {
		fail := func(s string) error { return fmt.Errorf("town.floor_materials.%s: %s", m.ID, s) }
		if !validAssetPath(m.Asset) || !strings.HasSuffix(m.Asset, ".png") {
			return nil, fail("expected a portable relative PNG")
		}
		for n, r := range m.Frames {
			if !dockFrame(r, 128) {
				return nil, fmt.Errorf("%s: invalid source bounds", n)
			}
		}
		size := func(q *[4]int, w, h int) bool { return q != nil && q[2] == w && q[3] == h }
		switch m.Mode {
		case "brick_rim":
			if m.Fill == nil || m.Fill[2]%16 != 0 || m.Fill[3]%16 != 0 || !size(m.Outer, 32, 32) || !size(m.Inner, 48, 48) || m.Sheet != nil {
				return nil, fail("brick_rim requires tileable 16px-multiple fill, 32x32 outer and 48x48 inner rects only")
			}
		case "cobble_3x5":
			if m.ContinuousRim {
				return nil, fail("continuous_rim requires the brick_rim template")
			}
			if !size(m.Sheet, 48, 80) || m.Fill != nil || m.Inner != nil || m.Outer != nil {
				return nil, fail("cobble_3x5 requires only a native 48x80 sheet")
			}
		default:
			return nil, fail("unknown native floor template mode")
		}
		if q := m.GrassOverlap; q != nil {
			if m.Mode != "cobble_3x5" || !validAssetPath(q.Asset) || !strings.HasSuffix(q.Asset, ".png") || !dockFrame(q.Source, 128) || q.Source[2] != 48 || q.Source[3] != 80 {
				return nil, fail("grass_overlap requires cobble_3x5 with a 48x80 native alpha-edge PNG crop")
			}
		}
		joins := map[string]bool{}
		for _, id := range m.OpenTo {
			if !ids[id] || id == "grass" || id == m.ID || joins[id] {
				return nil, fail("open_to requires distinct other paved material IDs")
			}
			joins[id] = true
		}
	}
	return ids, nil
}
