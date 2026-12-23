package rivercontent

import (
	"fmt"
	"image"
)

// An authored straight part of the pedestrian network. Width applies to the
// shorter axis; joins may overlap. Forecourts and fountain islands need not
// be signed as streets. The optional data adds no blockers or map paint.
type TownClearLane struct {
	ID       string `json:"id"`
	Rect     [4]int `json:"rect"` // row, column, height, width in cells
	MinWidth int    `json:"min_width"`
}

// GroundAt is the final visible base, not the first patch found under a prop.
// A plaza/grass/planted verge drawn later replaces an earlier road completely.
func (t *TownSpec) GroundAt(row, col int) string {
	if row < 0 || col < 0 || row >= t.Rows || col >= t.Cols {
		return "grass"
	}
	for i := len(t.Ground) - 1; i >= 0; i-- {
		p := t.Ground[i]
		a := p.Rect
		if row >= a[0] && row-a[0] < a[2] && col >= a[1] && col-a[1] < a[3] {
			return p.Kind
		}
	}
	return "grass"
}

func validateTownLanes(t *TownSpec, sole SoleSpec, solids []image.Rectangle, global map[string]SpriteSpec) error {
	if len(t.ClearLanes) > 96 || len(t.RoadsideSprites) > 128 {
		return fmt.Errorf("town: too many circulation entries")
	}
	side := make(map[string]bool, len(t.RoadsideSprites))
	for i, id := range t.RoadsideSprites {
		_, local := t.localArt[id]
		_, known := global[id]
		if (!local && !known) || side[id] {
			return fmt.Errorf("town.roadside_sprites[%d]: unknown or repeated sprite %q", i, id)
		}
		side[id] = true
	}
	// Check even fractional-cell bases. A wide bench or planter can be
	// anchored on grass but protrude a number of pixels into a road.
	for _, f := range t.Fixtures {
		if !side[f.Sprite] {
			continue
		}
		set := [][4]int{f.Solid}
		if a, ok := t.localArt[f.Sprite]; ok {
			set = a.Solids
		}
		for _, b := range set {
			q := image.Rect(b[0], b[1], b[2], b[3]).Add(townPoint(f.Cell))
			if q.Empty() {
				continue
			}
			for r := q.Min.Y / 16; r <= (q.Max.Y-1)/16; r++ {
				for c := q.Min.X / 16; c <= (q.Max.X-1)/16; c++ {
					if t.GroundAt(r, c) == "road" {
						return fmt.Errorf("town.roadside_sprites: fixture %q foot enters road [%d,%d]", f.ID, r, c)
					}
				}
			}
		}
	}
	ids := map[string]bool{}
	for i, lane := range t.ClearLanes {
		a := lane.Rect
		r, c, h, w := a[0], a[1], a[2], a[3]
		if !validID(lane.ID) || ids[lane.ID] || r < 0 || c < 0 || h < 1 || w < 1 || h > t.Rows || w > t.Cols || r > t.Rows-h || c > t.Cols-w || lane.MinWidth < 3 || min(h, w) < lane.MinWidth {
			return fmt.Errorf("town.clear_lanes[%d] (%s): require unique ID, in-bounds rectangle and declared width of at least three cells", i, lane.ID)
		}
		ids[lane.ID] = true
		rect := image.Rect(c*16, r*16, (c+w)*16, (r+h)*16)
		// Cover the actual lane area AND every possible sweep between cell
		// centers (including a custom asymmetrical/oversize sole).
		centerSweeps := image.Rect(c*16+8+sole.Left, r*16+8+sole.Top, (c+w-1)*16+8+sole.Right+1, (r+h-1)*16+8+sole.Bottom+1)
		q := rect.Union(centerSweeps)
		if !q.In(image.Rect(0, 0, t.Cols*16, t.Rows*16)) {
			return fmt.Errorf("town.clear_lanes[%d] (%s): player feet leave map at edge", i, lane.ID)
		}
		for _, b := range solids {
			if b.Overlaps(q) {
				return fmt.Errorf("town.clear_lanes[%d] (%s): ground contact %v obstructs public width", i, lane.ID, b)
			}
		}
		for y := r; y < r+h; y++ {
			for x := c; x < c+w; x++ {
				if t.GroundAt(y, x) == "grass" {
					return fmt.Errorf("town.clear_lanes[%d] (%s): missing paved cell [%d,%d]", i, lane.ID, y, x)
				}
			}
		}
	}
	return nil
}
