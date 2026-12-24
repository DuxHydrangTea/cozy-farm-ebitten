package rivercontent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestTownGrassOverlapStrictOptionalMetadataAndDigest(t *testing.T) {
	reg, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	original := reg.Town
	ms := append([]TownFloorMaterial(nil), original.FloorMaterials...)
	at := -1
	for k, m := range ms {
		if m.ID == "cobble" {
			at = k
		}
	}
	if at < 0 || ms[at].GrassOverlap == nil {
		t.Fatal("published cobble lacks native grass rim")
	}
	expected := *ms[at].GrassOverlap
	if expected.Source != ([4]int{0, 0, 48, 80}) || expected.Asset != "Tiles/Grass/Grass_Tiles_3.png" {
		t.Fatalf("wrong authored donor: %+v", expected)
	}
	legacy := original
	legacy.FloorMaterials = append([]TownFloorMaterial(nil), ms...)
	legacy.FloorMaterials[at].GrassOverlap = nil
	if _, err = validateTownFloors(&legacy); err != nil {
		t.Fatal("legacy metadata without grass overlap", err)
	}
	// Same authored contact rectangles and water mask after validating the
	// otherwise identical town without the new render-only field.
	if err := validateTown(&legacy, &reg.Objects, reg.Terrain.PlayerSole); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(legacy.contact, original.contact) || !reflect.DeepEqual(legacy.water, original.water) || !reflect.DeepEqual(legacy.Fixtures, original.Fixtures) || !reflect.DeepEqual(legacy.ClearLanes, original.ClearLanes) || !reflect.DeepEqual(legacy.Residents, original.Residents) || !reflect.DeepEqual(legacy.Ground, original.Ground) {
		t.Fatal("visual overlay changes physical/contact or movement data")
	}
	clone := *reg
	clone.Town = legacy
	a, err := clone.contentDigest()
	if err != nil || a == reg.Digest() {
		t.Fatal("overlay missing from content identity", a, err)
	}
	for name, method := range map[string]func(*TownFloorMaterial){
		"wrong native dimensions": func(x *TownFloorMaterial) { x.GrassOverlap.Source[3] = 64 },
		"wrong source bounds":     func(x *TownFloorMaterial) { x.GrassOverlap.Source[0] = 2047 },
		"nonlocal path":           func(x *TownFloorMaterial) { x.GrassOverlap.Asset = "../atlas.png" },
		"not a PNG":               func(x *TownFloorMaterial) { x.GrassOverlap.Asset = "Tiles/Grass.svg" },
	} {
		t.Run(name, func(t *testing.T) {
			q := expected
			bad := original
			bad.FloorMaterials = append([]TownFloorMaterial(nil), ms...)
			m := &bad.FloorMaterials[at]
			m.GrassOverlap = &q
			method(m)
			if _, err := validateTownFloors(&bad); err == nil || !strings.Contains(err.Error(), "grass_overlap") {
				t.Fatal(err)
			}
		})
	}
	for k, m := range ms {
		if m.Mode != "brick_rim" {
			continue
		}
		bad := original
		bad.FloorMaterials = append([]TownFloorMaterial(nil), ms...)
		bad.FloorMaterials[k].GrassOverlap = &expected
		if _, err := validateTownFloors(&bad); err == nil || !strings.Contains(err.Error(), "grass_overlap") {
			t.Fatal("brick trim no longer protected", err)
		}
	}
	// The strict external loader must not silently accept misspelled fields.
	b, _ := json.Marshal(ms[at])
	var m TownFloorMaterial
	if err := decodeDocument([]byte(strings.Replace(string(b), "\"grass_overlap\"", "\"grass_overlaps\"", 1)), &m); err == nil {
		t.Fatal("strict decoder accepted misspelling")
	}
}
