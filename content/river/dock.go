package rivercontent

import (
	"fmt"
	"strings"
)

// These dimensions are the registered River gameplay footprint in tile cells.
// Art can change without changing the walkable deck or moving existing saves.
const (
	DockWidthCells  = 6
	DockHeightCells = 2
	dockTile        = 16
)

// Source rectangles are [x,y,width,height] in the respective source PNG.
// DeckRows are repeated across the registered full-width walkable surface.
type DockSpec struct {
	Rim           *DockRim                `json:"rim,omitempty"`
	DeckAsset     string                  `json:"deck_asset"`
	DeckRows      [DockHeightCells][4]int `json:"deck_rows"`
	Trim          []DockDetail            `json:"trim"`
	TrimKeyColors [][3]uint8              `json:"trim_key_colors"`
	BoatAsset     string                  `json:"boat_asset"`
	BoatSource    [4]int                  `json:"boat_source"`
	BoatOffset    [2]int                  `json:"boat_offset"` // top-left of boat crop relative to upper east corner
}

type DockDetail struct {
	Source    [4]int `json:"source"` // relative to the same PNG as DeckRows
	Offset    [2]int `json:"offset"` // from pier top-left, in native pixels
	Count     int    `json:"count"`
	RepeatX   int    `json:"repeat_x"`
	WaterOnly bool   `json:"water_only"`     // require real water outside this edge; not a new walking surface
	Edge      string `json:"edge,omitempty"` // absent or "south"; "east" is the tip
}

func dockPNG(s string) bool { return validAssetPath(s) && strings.HasSuffix(s, ".png") }
func dockFrame(b [4]int, max int) bool {
	return b[2] >= 1 && b[2] <= max && b[3] >= 1 && b[3] <= max &&
		b[0] >= 0 && b[0] <= 2048-b[2] && b[1] >= 0 && b[1] <= 2048-b[3]
}

func validateDock(t *TerrainSpec) error {
	if t.Dock == nil {
		// 86441f8/bbca55c v1 packs did not have a dock object. Resolve the
		// same versioned shipped definition used by a new pack. Each caller
		// gets its own slices; invalid authored sections never take this path.
		b, e := bundledDocs.ReadFile("terrain.v1.json")
		if e != nil {
			return fmt.Errorf("terrain.dock: read bundled v1: %w", e)
		}
		var v TerrainSpec
		if e = decodeDocument(b, &v); e != nil {
			return fmt.Errorf("terrain.dock: invalid bundled v1: %w", e)
		}
		if v.Dock == nil {
			return fmt.Errorf("terrain.dock: missing bundled v1 definition")
		}
		t.Dock = v.Dock
	}
	d := t.Dock
	if !dockPNG(d.DeckAsset) || !dockPNG(d.BoatAsset) {
		return fmt.Errorf("terrain.dock: deck_asset and boat_asset must be portable relative PNG paths")
	}
	for i, b := range d.DeckRows {
		if !dockFrame(b, dockTile) || b[2] != dockTile || b[3] != dockTile {
			return fmt.Errorf("terrain.dock.deck_rows[%d]: need a 16x16 native floor crop", i)
		}
	}
	if !dockFrame(d.BoatSource, 96) {
		return fmt.Errorf("terrain.dock.boat_source: expected a 1..96px frame within the PNG coordinate budget")
	}
	const width, height = DockWidthCells * dockTile, DockHeightCells * dockTile
	bx, by := d.BoatOffset[0], d.BoatOffset[1]
	if bx < -dockTile/2 || bx > dockTile || bx+d.BoatSource[2] <= 0 || by <= -d.BoatSource[3] || by >= height {
		return fmt.Errorf("terrain.dock.boat_offset: boat must lie alongside the east edge; up to 8px attachment overlap is permitted")
	}
	if len(d.Trim) > 8 || len(d.TrimKeyColors) > 8 {
		return fmt.Errorf("terrain.dock: expected at most eight trim layers and eight trim_key_colors")
	}
	seen := map[[3]uint8]bool{}
	for i, c := range d.TrimKeyColors {
		if seen[c] {
			return fmt.Errorf("terrain.dock.trim_key_colors[%d]: duplicate RGB color", i)
		}
		seen[c] = true
	}
	total := 0
	for i, v := range d.Trim {
		b := v.Source
		x, y := v.Offset[0], v.Offset[1]
		errAt := func(reason string) error { return fmt.Errorf("terrain.dock.trim[%d]: %s", i, reason) }
		if !dockFrame(b, 32) {
			return errAt("source must be a native crop no larger than 32x32")
		}
		if !v.WaterOnly {
			return errAt("water_only must be true; never draw a support on the shore")
		}
		if v.Count < 1 || v.Count > DockWidthCells || (v.Count == 1 && v.RepeatX != 0) || (v.Count > 1 && (v.RepeatX < b[2] || v.RepeatX > width)) {
			return errAt("invalid count/repeat_x; write 0 step for one stamp, and a non-overlapping step for repeated stamps")
		}
		if x < 0 || x > width || y < 0 || y > height {
			return errAt("offset outside the registered pier")
		}
		end := x + (v.Count-1)*v.RepeatX + b[2]
		switch v.Edge {
		case "", "south":
			if y < height-dockTile || y+b[3] <= height || y+b[3] > height+2*dockTile || end > width {
				return errAt("southern trim must cross the bottom edge and stay within the deck width")
			}
		case "east":
			if v.Count != 1 || x < width-dockTile || end < width || end > width+4 || y+b[3] > height {
				return errAt("east trim must mark the single tip; maximum overhang is 4px")
			}
		default:
			return errAt("edge must be south or east")
		}
		total += v.Count
	}
	if total > 24 {
		return fmt.Errorf("terrain.dock.trim: at most 24 stamps across all layers")
	}
	return validateDockRim(d.Rim)
}
