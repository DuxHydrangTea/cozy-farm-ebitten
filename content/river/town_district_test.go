package rivercontent

import (
	"image"
	"path"
	"strconv"
	"strings"
	"testing"
)

func TestTownLargerBoundedSurveyExtents(t *testing.T) {
	for _, cs := range []struct {
		r, c int
		ok   bool
	}{{8, 8, true}, {40, 52, true}, {64, 64, true}, {40, 128, true}, {128, 64, true}, {64, 128, true}, {128, 65, false}, {40, 129, false}, {7, 128, false}, {128, 128, false}} {
		if TownExtentOK(cs.r, cs.c) != cs.ok {
			t.Fatal(cs)
		}
	}
}
func TestTownDistrictLandmarksDryConnectivityAndContainment(t *testing.T) {
	base, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	// Isolate this fixture from the optional artwork/layout in a current or
	// future district. All required market assets and portal stay in the west.
	clean := base.Town
	clean.Cols = 128
	clean.Rows = 40
	clean.WaterPatches = nil
	clean.Landmarks = nil
	// Use the registered remote edge as a deliberately empty, mutable test strip.
	// Replace the production fixture list with just the known pre-district west.
	var ls []TownFixture
	for _, f := range clean.Fixtures {
		if f.Cell[1] < 52 {
			ls = append(ls, f)
		}
	}
	clean.Fixtures = ls
	var residents []TownResident
	for _, n := range clean.Residents {
		if n.Cell[1] < 52 {
			residents = append(residents, n)
		}
	}
	clean.Residents = residents
	var patches []TownPatch
	for _, p := range clean.Ground {
		if p.Rect[1]+p.Rect[3] <= 52 {
			patches = append(patches, p)
		}
	}
	clean.Ground = patches
	clean.ClearLanes = nil
	clean.Boundaries = nil
	clean.water = nil
	for label, tc := range map[string]struct {
		edit func(*TownSpec)
		want string
	}{
		"legacy omissions": {func(*TownSpec) {}, ""},
		"street landmark":  {func(t *TownSpec) { t.Landmarks = []TownLandmark{{"far-east", "Pond", [2]int{30, 117}}} }, ""},
		"two labels same spot": {func(t *TownSpec) {
			t.Landmarks = []TownLandmark{{"loc-a", "A", [2]int{26, 117}}, {"loc-b", "B", [2]int{26, 117}}}
		}, "conflicts"},
		"landmark id typo":  {func(t *TownSpec) { t.Landmarks = []TownLandmark{{"east-f8", "A", [2]int{25, 118}}} }, "invalid"},
		"outside mark":      {func(t *TownSpec) { t.Landmarks = []TownLandmark{{"east", "A", [2]int{25, 128}}} }, "invalid"},
		"partial wet joins": {func(t *TownSpec) { t.WaterPatches = [][4]int{{28, 116, 1, 2}, {29, 116, 1, 3}} }, ""},
		"duplicated water":  {func(t *TownSpec) { t.WaterPatches = [][4]int{{28, 116, 2, 2}, {29, 117, 1, 1}} }, "overlapping"},
		"missing margin":    {func(t *TownSpec) { t.WaterPatches = [][4]int{{28, 127, 2, 1}} }, "bounds"},
		"wet waypoint": {func(t *TownSpec) {
			t.WaterPatches = [][4]int{{27, 116, 5, 4}}
			t.Landmarks = []TownLandmark{{"fish", "A", [2]int{30, 117}}}
		}, "unreachable"},
		"landmark cut off on grass": {func(t *TownSpec) {
			t.WaterPatches = [][4]int{{27, 116, 1, 3}, {29, 116, 1, 3}, {28, 116, 1, 1}, {28, 118, 1, 1}}
			t.Landmarks = []TownLandmark{{"island", "A", [2]int{28, 117}}}
		}, "unreachable"},
		"blocked paving": {func(t *TownSpec) {
			t.WaterPatches = [][4]int{{28, 116, 1, 1}}
			t.Ground = append(t.Ground, TownPatch{"road", [4]int{28, 116, 1, 1}})
		}, "meadow"},
		"building in pond": {func(t *TownSpec) {
			t.WaterPatches = [][4]int{{28, 116, 1, 1}}
			t.Fixtures = append(t.Fixtures, TownFixture{ID: "test-barrel", Name: "Barrel", Sprite: "barrel", Cell: [2]int{28, 116}, Solid: [4]int{-5, -3, 5, 4}, Service: "none"})
		}, "overlaps"},
	} {
		t.Run(label, func(t *testing.T) {
			s := clean
			s.Ground = append([]TownPatch(nil), clean.Ground...)
			s.Fixtures = append([]TownFixture(nil), clean.Fixtures...)
			tc.edit(&s)
			err := validateTown(&s, &base.Objects, base.Terrain.PlayerSole)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q got %v", tc.want, err)
			}
		})
	}
}

// This is a shipped-asset audit, not a runtime rule. Each of the five artist
// house silhouettes has its own real doorway. Verify every placed colour's
// front, rather than merely proving one west/east path crosses the district.
func TestTownTwentyHouseDoorFrontsAndNativeVariety(t *testing.T) {
	reg, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	town := &reg.Town
	entry, ok := town.Landmark("residential-entry")
	if !ok {
		t.Fatal("missing gate for the new district")
	}
	shapes, assets, goals := map[string]bool{}, map[string]bool{}, map[[2]int]string{}
	roofs, wall := map[string]bool{}, map[string]bool{}
	for _, f := range town.Fixtures {
		a, ok := town.localArt[f.Sprite]
		if !ok || !strings.Contains(a.Asset, "/Houses/") || f.Cell[1] < entry.Cell[1] {
			continue
		}
		z := strings.Split(strings.TrimSuffix(path.Base(a.Asset), ".png"), "_")
		if len(z) != 5 {
			t.Fatalf("unsupported house source in current pack %s", a.Asset)
		}
		n, e := strconv.Atoi(z[1])
		if e != nil || n < 1 || n > 5 {
			t.Fatal(a.Asset)
		}
		if assets[a.Asset] || len(a.Solids) < 1 || len(a.Solids) > 3 {
			t.Fatalf("a reused roof or ungrounded house: %s", a.Asset)
		}
		assets[a.Asset] = true
		shapes[z[1]+"/"+z[2]] = true
		roofs[z[4]] = true
		wall[z[2]+"/"+z[3]] = true
		door := [2]int{f.Cell[0] + 1, f.Cell[1] + [...]int{0, -2, 1, -1, -1}[n-1]}
		if _, dupe := goals[door]; dupe || town.GroundAt(door[0], door[1]) == "grass" {
			t.Fatalf("street does not reach a distinct doorstep: %s %v", f.ID, door)
		}
		goals[door] = f.ID
	}
	if len(assets) != 20 || len(shapes) != 15 || len(roofs) != 3 || len(wall) != 7 {
		t.Fatalf("published house diversity: %d native assets, %d silhouette/material pairs, %d roof hues, %d wall/material families", len(assets), len(shapes), len(roofs), len(wall))
	}
	solids := append([]image.Rectangle(nil), town.contact...)
	town.WaterBounds(func(q image.Rectangle) bool { solids = append(solids, q); return true })
	if err := validateTownRoutes(town, reg.Terrain.PlayerSole, solids, goals); err != nil {
		t.Fatal(err)
	}
}
