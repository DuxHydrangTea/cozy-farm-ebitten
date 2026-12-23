package rivercontent

import (
	"fmt"
	"image"
	"sort"
	"strings"
)

// The town's linear scenery is independent from floor blending, the farm
// object catalog and other families. Native sources need only cover masks
// used by the authored map. Mask bits: north=1 east=2 south=4 west=8.
type TownBoundaryProfile struct {
	ID             string              `json:"id"`
	Asset          string              `json:"asset"`
	DrawOffset     [2]int              `json:"draw_offset"`
	SortY          int                 `json:"sort_y"`
	Core           [4]int              `json:"core"`                      // ground-contact rect relative to cell center, half open
	HorizontalBand *[2]int             `json:"horizontal_band,omitempty"` // local Y range of joining arms
	VerticalBand   *[2]int             `json:"vertical_band,omitempty"`   // local X range of joining arms
	Frames         []TownBoundaryFrame `json:"frames"`
}
type TownBoundaryFrame struct {
	Mask   int    `json:"mask"`
	Source [4]int `json:"source"`
}
type TownBoundaryRun struct {
	Profile string   `json:"profile"`
	Cells   [][2]int `json:"cells"`
}

// Read-only native result; SortY is relative to this cell's center.
type TownBoundaryTile struct {
	Cell           [2]int
	Profile, Asset string
	Mask           int
	Source         [4]int
	DrawOffset     [2]int
	SortY          int
}

// BoundaryTileAt returns an immutable value; valid indices are [0,BoundaryCount).
func (t *TownSpec) BoundaryCount() int                    { return len(t.boundaryTiles) }
func (t *TownSpec) BoundaryTileAt(i int) TownBoundaryTile { return t.boundaryTiles[i] }
func (t *TownSpec) BoundaryTiles(yield func(TownBoundaryTile) bool) {
	for _, v := range t.boundaryTiles {
		if !yield(v) {
			break
		}
	}
}
func (t *TownSpec) BoundaryAt(cell [2]int) (TownBoundaryTile, bool) {
	i := sort.Search(len(t.boundaryTiles), func(i int) bool {
		p := t.boundaryTiles[i].Cell
		return p[0] > cell[0] || p[0] == cell[0] && p[1] >= cell[1]
	})
	if i < len(t.boundaryTiles) && t.boundaryTiles[i].Cell == cell {
		return t.boundaryTiles[i], true
	}
	return TownBoundaryTile{}, false
}
func (p *TownBoundaryProfile) identity() error {
	fail := func(s string) error { return fmt.Errorf("boundary_profiles (%s): %s", p.ID, s) }
	if !validID(p.ID) || !validAssetPath(p.Asset) || !strings.HasSuffix(p.Asset, ".png") {
		return fail("expected a stable ID and a portable relative PNG path")
	}
	q := p.Core
	if q[0] < -8 || q[1] < -8 || q[2] > 8 || q[3] > 8 || q[0] >= q[2] || q[1] >= q[3] {
		return fail("core must be a nonempty ground-contact rectangle in the native [-8,8] cell")
	}
	check := func(v *[2]int, a, b int) bool { return v == nil || (a <= v[0] && v[0] < v[1] && v[1] <= b) }
	if !check(p.HorizontalBand, q[1], q[3]) || !check(p.VerticalBand, q[0], q[2]) {
		return fail("arm band must be a nonempty subrange of the core")
	}
	if p.SortY < -16 || p.SortY > 16 || p.DrawOffset[0] < -16 || p.DrawOffset[0] > 16 || p.DrawOffset[1] < -16 || p.DrawOffset[1] > 16 {
		return fail("sort/draw offsets must fit one native cell")
	}
	if len(p.Frames) < 1 || len(p.Frames) > 16 {
		return fail("register 1..16 distinct neighbor masks")
	}
	var seen uint16
	for _, f := range p.Frames {
		if f.Mask < 0 || f.Mask > 15 || seen&(1<<f.Mask) != 0 {
			return fail("mask must be unique and in 0..15")
		}
		seen |= 1 << f.Mask
		b := f.Source
		if b[0] < 0 || b[1] < 0 || b[2] < 1 || b[2] > 48 || b[3] < 1 || b[3] > 48 || b[0] > 2048-b[2] || b[1] > 2048-b[3] {
			return fail("invalid native frame crop (1..48 px within atlas budget)")
		}
		// Never allow a topology to produce a hitbox beyond its authored frame.
		left, bottom := p.DrawOffset[0]-b[2]/2, p.DrawOffset[1]+8
		art := image.Rect(left, bottom-b[3], left+b[2], bottom)
		valid := true
		p.localRects(f.Mask, func(r image.Rectangle) {
			if !r.In(art) {
				valid = false
			}
		})
		if !valid {
			return fail(fmt.Sprintf("mask %d has contact outside its visual frame", f.Mask))
		}
	}
	return nil
}

// Disjoint half-open boxes share a seam at the native cell edge. Unjoined
// ends stop at the post/core, not at the tile boundary or outer foliage.
func (p *TownBoundaryProfile) localRects(mask int, yield func(image.Rectangle)) {
	q := p.Core
	vx := [2]int{q[0], q[2]}
	hy := [2]int{q[1], q[3]}
	if p.VerticalBand != nil {
		vx = *p.VerticalBand
	}
	if p.HorizontalBand != nil {
		hy = *p.HorizontalBand
	}
	yield(image.Rect(q[0], q[1], q[2], q[3]))
	if mask&1 != 0 && q[1] > -8 {
		yield(image.Rect(vx[0], -8, vx[1], q[1]))
	}
	if mask&2 != 0 && q[2] < 8 {
		yield(image.Rect(q[2], hy[0], 8, hy[1]))
	}
	if mask&4 != 0 && q[3] < 8 {
		yield(image.Rect(vx[0], q[3], vx[1], 8))
	}
	if mask&8 != 0 && q[0] > -8 {
		yield(image.Rect(-8, hy[0], q[0], hy[1]))
	}
}

// Resolve before both portal reachability and NPC route validation, so one
// measured contact union controls navigation and the F8 overlay.
func validateTownBoundaries(t *TownSpec, fixtureRects []image.Rectangle, protected map[[2]int]string) ([]image.Rectangle, error) {
	t.boundaryTiles = nil
	if len(t.BoundaryProfiles) > 32 || len(t.Boundaries) > 256 {
		return nil, fmt.Errorf("town.boundaries: at most 32 profiles and 256 runs")
	}
	type lookup struct {
		p      *TownBoundaryProfile
		frames [16][4]int
	}
	profiles := make(map[string]*lookup, len(t.BoundaryProfiles))
	for i := range t.BoundaryProfiles {
		p := &t.BoundaryProfiles[i]
		if e := p.identity(); e != nil {
			return nil, e
		}
		if profiles[p.ID] != nil {
			return nil, fmt.Errorf("boundary_profiles: duplicate ID %s", p.ID)
		}
		m := &lookup{p: p}
		for _, f := range p.Frames {
			m.frames[f.Mask] = f.Source
		}
		profiles[p.ID] = m
	}
	grid := map[[2]int]*lookup{}
	for _, group := range t.Boundaries {
		v := profiles[group.Profile]
		if v == nil || len(group.Cells) == 0 {
			return nil, fmt.Errorf("town.boundaries: unknown profile or empty run %q", group.Profile)
		}
		for _, cell := range group.Cells {
			if !townIn(cell, t.Rows, t.Cols) || grid[cell] != nil {
				return nil, fmt.Errorf("town.boundaries: out-of-bounds or repeated cell %v", cell)
			}
			if reserved, ok := protected[cell]; ok {
				return nil, fmt.Errorf("town.boundaries: cell %v occupies public target %s", cell, reserved)
			}
			grid[cell] = v
			if len(grid) > 1024 {
				return nil, fmt.Errorf("town.boundaries: maximum 1024 authored cells")
			}
		}
	}
	dirs := [4][2]int{{-1, 0}, {0, 1}, {1, 0}, {0, -1}}
	solids := make([]image.Rectangle, 0, len(grid)*2)
	for row := 0; row < t.Rows; row++ {
		for col := 0; col < t.Cols; col++ {
			cell := [2]int{row, col}
			v := grid[cell]
			if v == nil {
				continue
			}
			mask := 0
			for j, d := range dirs {
				if grid[[2]int{row + d[0], col + d[1]}] == v {
					mask |= 1 << j
				}
			}
			frame := v.frames[mask]
			p := v.p
			if frame[2] == 0 {
				return nil, fmt.Errorf("town.boundaries: %s at %v needs missing frame for mask %d (N/E/S/W = 1/2/4/8)", p.ID, cell, mask)
			}
			t.boundaryTiles = append(t.boundaryTiles, TownBoundaryTile{Cell: cell, Mask: mask, Profile: p.ID, Asset: p.Asset, DrawOffset: p.DrawOffset, Source: frame, SortY: p.SortY})
			center := townPoint(cell)
			clash := false
			p.localRects(mask, func(box image.Rectangle) {
				box = box.Add(center)
				for _, other := range fixtureRects {
					if box.Overlaps(other) {
						clash = true
						break
					}
				}
				solids = append(solids, box)
			})
			if clash {
				return nil, fmt.Errorf("town.boundaries: %s at %v overlaps an existing fixture's contact", p.ID, cell)
			}
		}
	}
	return mergeTownBoundaryRects(solids), nil
}

// Join uninterrupted collinear boxes (including cell seams) without filling
// any notch or changing a pixel of the union. This reduces walking/survey work.
func mergeTownBoundaryRects(boxes []image.Rectangle) []image.Rectangle {
	for axis := 0; axis < 2; axis++ {
		coords := func(r image.Rectangle) [4]int {
			if axis == 0 {
				return [4]int{r.Min.Y, r.Max.Y, r.Min.X, r.Max.X}
			}
			return [4]int{r.Min.X, r.Max.X, r.Min.Y, r.Max.Y}
		}
		sort.Slice(boxes, func(i, j int) bool {
			a, b := coords(boxes[i]), coords(boxes[j])
			for i := range a {
				if a[i] != b[i] {
					return a[i] < b[i]
				}
			}
			return false
		})
		out := boxes[:0]
		for _, r := range boxes {
			if len(out) > 0 {
				p := &out[len(out)-1]
				a, b := coords(*p), coords(r)
				if a[0] == b[0] && a[1] == b[1] && a[3] == b[2] {
					*p = p.Union(r)
					continue
				}
			}
			out = append(out, r)
		}
		boxes = out
	}
	return boxes
}
