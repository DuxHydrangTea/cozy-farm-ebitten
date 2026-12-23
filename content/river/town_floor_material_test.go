package rivercontent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTownMaterialStrictShapesAndExternalIdentity(t *testing.T) {
	type fixture struct {
		Version   int                 `json:"version"`
		Materials []TownFloorMaterial `json:"floor_materials"`
	}
	brick := func() map[string]any {
		return map[string]any{"id": "plaza", "mode": "brick_rim", "asset": "Tiles/Pavement_Tiles.png", "fill": []int{0, 0, 32, 32}, "outer": []int{80, 0, 32, 32}, "inner": []int{32, 0, 48, 48}, "open_to": []string{"road", "cobble"}}
	}
	cob := func() map[string]any {
		return map[string]any{"id": "cobble", "mode": "cobble_3x5", "asset": "Tiles/Cobble_Road/Cobble_Road_1.png", "sheet": []int{0, 0, 48, 80}, "open_to": []string{}}
	}
	parse := func(items []any) (*TownSpec, error) {
		wire, e := json.Marshal(map[string]any{"version": 1, "floor_materials": items})
		if e != nil {
			t.Fatal(e)
		}
		var v fixture
		if e = decodeDocument(wire, &v); e != nil {
			return nil, e
		}
		s := &TownSpec{FloorMaterials: v.Materials}
		_, e = validateTownFloors(s)
		return s, e
	}
	a, e := parse([]any{brick(), cob()})
	if e != nil {
		t.Fatal(e)
	}
	names, e := validateTownFloors(a)
	if e != nil || !names["cobble"] || !names["plaza"] || !names["grass"] {
		t.Fatal(names, e)
	}
	empty := new(TownSpec)
	names, e = validateTownFloors(empty)
	if e != nil || len(names) != 3 {
		t.Fatal("legacy pack acquired a mandatory extra surface", e, names)
	}
	for tc, change := range map[string]func(map[string]any, map[string]any){
		"unknown layout":        func(a, b map[string]any) { a["mode"] = "guess" },
		"nongrid native fill":   func(a, b map[string]any) { a["fill"] = []int{0, 0, 31, 32} },
		"wrong inside template": func(a, b map[string]any) { a["inner"] = []int{32, 0, 32, 32} },
		"missing outer":         func(a, b map[string]any) { delete(a, "outer") },
		"duplicate ID":          func(a, b map[string]any) { b["id"] = "plaza" },
		"invalid material":      func(a, b map[string]any) { b["id"] = "grass" },
		"illegal asset":         func(a, b map[string]any) { a["asset"] = "../other.png" },
		"texture bounds":        func(a, b map[string]any) { b["sheet"] = []int{2047, 0, 48, 80} },
		"curb on cobble":        func(a, b map[string]any) { b["continuous_rim"] = true },
		"invalid curb option":   func(a, b map[string]any) { a["continuous_rim"] = "always" },
		"wrong role":            func(a, b map[string]any) { b["outer"] = []int{0, 0, 32, 32} },
		"open to undefined":     func(a, b map[string]any) { a["open_to"] = []string{"missing"} },
		"open to base":          func(a, b map[string]any) { a["open_to"] = []string{"grass"} },
		"duplicate joins":       func(a, b map[string]any) { a["open_to"] = []string{"road", "road"} },
		"missing coordinate":    func(a, b map[string]any) { a["fill"] = []int{0, 0, 32} },
		"unknown field":         func(a, b map[string]any) { a["outere"] = a["outer"] },
		"explicit null":         func(a, b map[string]any) { a["fill"] = nil },
	} {
		t.Run(tc, func(t *testing.T) {
			b, k := brick(), cob()
			change(b, k)
			_, err := parse([]any{b, k})
			if err == nil || !strings.Contains(err.Error(), "floor_materials") {
				t.Fatalf("invalid native surface silently accepted or ambiguous: %v", err)
			}
		})
	}
	orig, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	clone := *orig
	clone.Town.FloorMaterials = append([]TownFloorMaterial(nil), a.FloorMaterials...)
	first, e := clone.contentDigest()
	if e != nil {
		t.Fatal(e)
	}
	clone.Town.FloorMaterials[0].OpenTo = []string{"cobble"}
	second, e := clone.contentDigest()
	if e != nil || first == second {
		t.Fatal("opening a new material join must be part of deterministic pack identity", e)
	}
}
