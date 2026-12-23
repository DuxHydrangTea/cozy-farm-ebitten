package rivercontent

import (
	"reflect"
	"strings"
	"testing"
)

func TestStraightShoreAuthoringAndV1Compatibility(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	const name = "terrain.v1.json"
	original, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	edit := func(fn func(map[string]any)) {
		t.Helper()
		editDocument(t, dir, name, func(doc map[string]any) { fn(doc["shore"].(map[string]any)) })
	}
	// Existing author packs from 86441f8 had no collision section. Their PNG
	// registration is retained and their existing lip provides the new inset.
	edit(func(s map[string]any) { delete(s, "collision"); s["lip_pixels"] = 3 })
	old, err := LoadDir(dir)
	if err != nil || old.Terrain.Shore.ContactInset() != 3 {
		t.Fatal("v1 pack without collision", err)
	}
	for _, n := range []int{0, 2, 7} {
		edit(func(s map[string]any) {
			s["collision"] = map[string]any{"profile": "straight_contour", "inset_pixels": n}
		})
		c, err := LoadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		twice, err := LoadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if c.Terrain.Shore.ContactInset() != n || c.Digest() == old.Digest() || c.Digest() != twice.Digest() || !reflect.DeepEqual(original.Terrain.Shore.Atlas, c.Terrain.Shore.Atlas) {
			t.Fatalf("author collision setting leaked into art or content identity: %d", n)
		}
	}
	for _, bad := range []map[string]any{{"profile": "painted", "inset_pixels": 4}, {"profile": "straight_contour", "inset_pixels": -1}, {"profile": "straight_contour", "inset_pixels": 8}, {"profile": "straight_contour", "inset_pixels": 2.5}, {"profile": "straight_contour"}} {
		edit(func(s map[string]any) { s["collision"] = bad })
		_, err := LoadDir(dir)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal("invalid shoreline profile accepted or file unnamed", bad, err)
		}
	}
}
