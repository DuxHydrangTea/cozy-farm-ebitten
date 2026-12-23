package rivercontent

import (
	"reflect"
	"strings"
	"testing"
)

func TestOldRiverPacksHydrateDockButPreserveTheirOwnBank(t *testing.T) {
	shipped, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	trim := shipped.Terrain.Dock.Trim
	if len(trim) != 3 || trim[0] != (DockDetail{Source: [4]int{16, 0, 8, 32}, Offset: [2]int{88, 0}, Count: 1, RepeatX: 0, WaterOnly: true, Edge: "east"}) || trim[1].Edge != "south" || trim[1].Count != 3 || trim[2].Count != 1 || trim[2].Source != [4]int{20, 39, 7, 8} || trim[2].Offset != [2]int{89, 32} {
		t.Fatal("east facing must precede the four southern supports", trim)
	}
	for _, contour := range []bool{false, true} {
		dir := t.TempDir()
		testDocuments(t, dir)
		editDocument(t, dir, "terrain.v1.json", func(doc map[string]any) {
			delete(doc, "dock")
			shore := doc["shore"].(map[string]any)
			shore["lip_pixels"] = 2
			if !contour {
				delete(shore, "collision")
			} else {
				shore["collision"].(map[string]any)["inset_pixels"] = 3
			}
		})
		a, e := LoadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		b, e := LoadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		want := 2
		if contour {
			want = 3
		}
		if a.Terrain.Shore.ContactInset() != want || !reflect.DeepEqual(a.Terrain.Dock, shipped.Terrain.Dock) || a.Digest() != b.Digest() {
			t.Fatal("old pack lost its own bank or default dock")
		}
		// Fallback documents do not share deep state with another snapshot.
		a.Terrain.Dock.Trim[0].Offset[0]++
		a.Terrain.Dock.TrimKeyColors[0][0]++
		if !reflect.DeepEqual(shipped.Terrain.Dock, b.Terrain.Dock) || reflect.DeepEqual(a.Terrain.Dock, b.Terrain.Dock) {
			t.Fatal("default dock aliases another registry")
		}
	}
	dir := t.TempDir()
	testDocuments(t, dir)
	editDocument(t, dir, "terrain.v1.json", func(doc map[string]any) { delete(doc, "dock") })
	inferred, e := LoadDir(dir)
	if e != nil || inferred.Digest() != shipped.Digest() {
		t.Fatal("absent/equivalent explicit dock must have same effective identity", e)
	}
}

func TestDockV1AuthorshipAndInvalidExplicitDefinitions(t *testing.T) {
	const file = "terrain.v1.json"
	edit := func(t *testing.T, mutate func(map[string]any)) (*Registry, error) {
		t.Helper()
		dir := t.TempDir()
		testDocuments(t, dir)
		editDocument(t, dir, file, mutate)
		return LoadDir(dir)
	}
	dock := func(doc map[string]any) map[string]any { return doc["dock"].(map[string]any) }
	trim := func(doc map[string]any) map[string]any { return dock(doc)["trim"].([]any)[1].(map[string]any) }
	base, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	edited, e := edit(t, func(doc map[string]any) {
		d := dock(doc)
		d["boat_offset"] = []int{-3, 1}
		d["trim"] = []any{map[string]any{"source": []int{67, 0, 5, 32}, "offset": []int{92, 0}, "count": 1, "repeat_x": 0, "edge": "east", "water_only": true}}
	})
	if e != nil || edited.Terrain.Dock.BoatOffset != [2]int{-3, 1} || edited.Digest() == base.Digest() {
		t.Fatal("authored registration not applied", e)
	}
	bad := map[string]func(map[string]any){
		"null":            func(doc map[string]any) { doc["dock"] = nil },
		"empty":           func(doc map[string]any) { doc["dock"] = map[string]any{} },
		"unknown setting": func(doc map[string]any) { dock(doc)["tiles"] = 4 },
		"path escape":     func(doc map[string]any) { dock(doc)["deck_asset"] = "../skins.png" },
		"missing boat":    func(doc map[string]any) { delete(dock(doc), "boat_asset") },
		"deck row count":  func(doc map[string]any) { dock(doc)["deck_rows"] = [][]int{{0, 0, 16, 16}} },
		"deck surface narrower than walk surface": func(doc map[string]any) { dock(doc)["deck_rows"] = [][]int{{0, 0, 16, 16}, {0, 16, 15, 16}} },
		"misregistered boat":                      func(doc map[string]any) { dock(doc)["boat_offset"] = []int{-22, 0} },
		"boat does not reach lateral deck":        func(doc map[string]any) { dock(doc)["boat_offset"] = []int{0, -48} },
		"invalid source origin":                   func(doc map[string]any) { dock(doc)["boat_source"] = []int{2047, 0, 48, 48} },
		"overdraw repeats":                        func(doc map[string]any) { trim(doc)["repeat_x"] = 1 },
		"support on land":                         func(doc map[string]any) { trim(doc)["water_only"] = false },
		"support covers run of boards":            func(doc map[string]any) { trim(doc)["offset"] = []int{32, 0} },
		"detail out of pier":                      func(doc map[string]any) { trim(doc)["offset"] = []int{65, 25} },
		"unknown edge":                            func(doc map[string]any) { trim(doc)["edge"] = "west" },
		"wrong color arity":                       func(doc map[string]any) { dock(doc)["trim_key_colors"] = [][]int{{0, 149}} },
		"duplicate matte colors":                  func(doc map[string]any) { dock(doc)["trim_key_colors"] = [][]int{{0, 149, 233}, {0, 149, 233}} },
		"too many layers": func(doc map[string]any) {
			dock(doc)["trim"] = make([]any, 9)
			a := dock(doc)["trim"].([]any)
			for i := range a {
				a[i] = map[string]any{"source": []int{0, 0, 16, 16}, "offset": []int{32, 25}, "count": 1, "repeat_x": 0, "edge": "south", "water_only": true}
			}
		},
	}
	for label, mutate := range bad {
		t.Run(label, func(t *testing.T) {
			r, err := edit(t, mutate)
			if r != nil || err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "dock") {
				t.Fatalf("invalid dock silently fell back or error is ambiguous: %v", err)
			}
		})
	}
}
