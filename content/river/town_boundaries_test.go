package rivercontent

import (
	"image"
	"reflect"
	"strings"
	"testing"
)

func testRail(id string) TownBoundaryProfile {
	hy, vx := [2]int{2, 5}, [2]int{-1, 2}
	p := TownBoundaryProfile{ID: id, Asset: "Outdoor decoration/Fences.png", Core: [4]int{-2, 0, 2, 5}, HorizontalBand: &hy, VerticalBand: &vx}
	// Distinct sources prove that the resolver returns the registered frame,
	// not mask-as-atlas-index (this real atlas does not order masks numerically).
	lookup := [16]int{12, 8, 1, 13, 0, 4, 5, 9, 3, 15, 2, 14, 7, 11, 6, 10}
	for mask, ix := range lookup {
		p.Frames = append(p.Frames, TownBoundaryFrame{Mask: mask, Source: [4]int{ix % 4 * 16, ix / 4 * 16, 16, 16}})
	}
	return p
}
func TestTownBoundaryAllMasksNativeContactIncludingEndsAndTees(t *testing.T) {
	home := [2]int{3, 3}
	for mask := 0; mask < 16; mask++ {
		p := testRail("wood")
		cells := [][2]int{home}
		for bit, adj := range [4][2]int{{2, 3}, {3, 4}, {4, 3}, {3, 2}} {
			if mask&(1<<bit) != 0 {
				cells = append(cells, adj)
			}
		}
		town := TownSpec{Rows: 8, Cols: 8, BoundaryProfiles: []TownBoundaryProfile{p}, Boundaries: []TownBoundaryRun{{"wood", cells}}}
		got, e := validateTownBoundaries(&town, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		tile, ok := town.BoundaryAt(home)
		if !ok || tile.Mask != mask || tile.Source != p.Frames[mask].Source || town.BoundaryCount() != len(cells) {
			t.Fatalf("mask %d: %+v", mask, tile)
		}
		// Compare every pixel of the requested cell to hand-expressed footing.
		// The visible upper post/leaf can be stepped behind, not a full tile wall.
		for y := -8; y < 8; y++ {
			for x := -8; x < 8; x++ {
				want := x >= -2 && x < 2 && y >= 0 && y < 5 || mask&1 != 0 && x >= -1 && x < 2 && y < 0 || mask&4 != 0 && x >= -1 && x < 2 && y >= 5 || mask&2 != 0 && x >= 2 && y >= 2 && y < 5 || mask&8 != 0 && x < -2 && y >= 2 && y < 5
				pt := townPoint(home).Add(image.Pt(x, y))
				count := 0
				for _, r := range got {
					if pt.In(r) {
						count++
					}
				}
				if (count == 1) != want || count > 1 {
					t.Fatalf("mask=%d point=(%d,%d) want=%v covers=%d", mask, x, y, want, count)
				}
			}
		}
	}
}
func TestTownBoundaryRunOrderCrossFamilyAndSparseTemplates(t *testing.T) {
	a, b := testRail("hedge"), testRail("stone")
	a.Frames = []TownBoundaryFrame{a.Frames[2], a.Frames[8]}
	b.Frames = b.Frames[:1]
	town := TownSpec{Rows: 8, Cols: 8, BoundaryProfiles: []TownBoundaryProfile{a, b}, Boundaries: []TownBoundaryRun{{"hedge", [][2]int{{2, 3}}}, {"stone", [][2]int{{2, 4}}}, {"hedge", [][2]int{{2, 2}}}}}
	out, err := validateTownBoundaries(&town, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	west, _ := town.BoundaryAt([2]int{2, 2})
	mid, _ := town.BoundaryAt([2]int{2, 3})
	end, _ := town.BoundaryAt([2]int{2, 4})
	if west.Mask != 2 || mid.Mask != 8 || end.Mask != 0 {
		t.Fatal(west, mid, end)
	}
	if town.BoundaryTileAt(0) != west || town.BoundaryTileAt(2) != end {
		t.Fatal("nondeterministic tile order")
	}
	hits := 0
	town.BoundaryTiles(func(TownBoundaryTile) bool { hits++; return false })
	if hits != 1 {
		t.Fatal("early exit ignored")
	}
	town.Boundaries[0], town.Boundaries[2] = town.Boundaries[2], town.Boundaries[0]
	before := append([]TownBoundaryTile(nil), town.boundaryTiles...)
	again, e := validateTownBoundaries(&town, nil, nil)
	if e != nil || !reflect.DeepEqual(before, town.boundaryTiles) || !reflect.DeepEqual(out, again) {
		t.Fatal("authoring order changed native topology", e)
	}
	town.BoundaryProfiles[0].Frames = town.BoundaryProfiles[0].Frames[:1]
	if _, e = validateTownBoundaries(&town, nil, nil); e == nil || !strings.Contains(e.Error(), "mask 8") {
		t.Fatal("missing actual topology was silently substituted", e)
	}
}
func TestTownBoundaryRejectsMisalignedOrAmbiguousAuthoring(t *testing.T) {
	tests := map[string]func(*TownSpec){
		"outside_core":       func(t *TownSpec) { t.BoundaryProfiles[0].Core = [4]int{-11, -2, 1, 5} },
		"empty_band":         func(t *TownSpec) { t.BoundaryProfiles[0].HorizontalBand = &[2]int{2, 2} },
		"reserved":           func(t *TownSpec) { t.Boundaries[0].Cells = [][2]int{{3, 2}} },
		"outside_png_budget": func(t *TownSpec) { t.BoundaryProfiles[0].Frames[0].Source = [4]int{2047, 0, 16, 16} },
		"truncated_contact":  func(t *TownSpec) { t.BoundaryProfiles[0].Frames[2].Source = [4]int{0, 0, 4, 16} },
		"duplicated_cell":    func(t *TownSpec) { t.Boundaries[0].Cells = append(t.Boundaries[0].Cells, [2]int{3, 3}) },
		"duplicate_mask":     func(t *TownSpec) { t.BoundaryProfiles[0].Frames[1].Mask = 0 },
		"fixture_clash":      func(t *TownSpec) { t.Boundaries[0].Cells = [][2]int{{1, 1}} },
		"unknown":            func(t *TownSpec) { t.Boundaries[0].Profile = "not.registered" },
	}
	for name, mut := range tests {
		t.Run(name, func(t *testing.T) {
			town := TownSpec{Rows: 8, Cols: 8, BoundaryProfiles: []TownBoundaryProfile{testRail("a")}, Boundaries: []TownBoundaryRun{{"a", [][2]int{{3, 3}}}}}
			mut(&town)
			_, e := validateTownBoundaries(&town, []image.Rectangle{image.Rect(22, 24, 26, 29)}, map[[2]int]string{{3, 2}: "merchant approach"})
			if e == nil {
				t.Fatal("accepted invalid boundary")
			}
		})
	}
}
func TestTownBoundaryRingProtectsRealRoutesButLeavesDoor(t *testing.T) {
	town := TownSpec{Rows: 9, Cols: 9, Portal: TownPortal{TownArrival: [2]int{4, 0}}, BoundaryProfiles: []TownBoundaryProfile{testRail("stone")}, Boundaries: []TownBoundaryRun{{Profile: "stone"}}}
	for r := 2; r <= 6; r++ {
		for col := 2; col <= 6; col++ {
			if r == 2 || r == 6 || col == 2 || col == 6 {
				town.Boundaries[0].Cells = append(town.Boundaries[0].Cells, [2]int{r, col})
			}
		}
	}
	check := func() error {
		target := map[[2]int]string{{4, 4}: "public counter"}
		solids, e := validateTownBoundaries(&town, nil, target)
		if e != nil {
			return e
		}
		return validateTownRoutes(&town, SoleSpec{Left: -3, Right: 3, Top: -2, Bottom: 0}, solids, target)
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatal("sealed ring erroneously reachable", err)
	}
	cells := town.Boundaries[0].Cells
	out := cells[:0]
	for _, v := range cells {
		if v != [2]int{4, 2} {
			out = append(out, v)
		}
	}
	town.Boundaries[0].Cells = out
	if e := check(); e != nil {
		t.Fatal("visible gateway is not traversable", e)
	}
}
