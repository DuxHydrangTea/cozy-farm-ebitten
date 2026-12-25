package rivercontent

import (
	"image"
	"reflect"
	"testing"
)

func TestCommunityGardenQARegistryAndRoutes(t *testing.T) {
	shipped, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	base, err := CommunityGardenLegacyQARegistry(shipped)
	if err != nil {
		t.Fatal(err)
	}
	before := base.Digest()
	qa, err := CommunityGardenQARegistry(base)
	if err != nil {
		t.Fatal(err)
	}
	if qa.Digest() != shipped.Digest() {
		t.Fatal("QA combined registry differs from shipped actual bundle")
	}
	if before == qa.Digest() || base.Digest() != before || len(qa.Town.Fixtures) != len(base.Town.Fixtures)+8 || len(qa.Town.Landmarks) != len(base.Town.Landmarks)+1 {
		t.Fatal("QA content isolation")
	}
	if _, _, ok := CommunityGardenLandmark(&base.Town); ok {
		t.Fatal("legacy garden must be absent")
	}
	if p, a, ok := CommunityGardenLandmark(&qa.Town); !ok || p.Cell != [2]int{4, 44} || a != [2]int{4, 43} {
		t.Fatal("incorrect board/map", p, a)
	}
	if !reflect.DeepEqual(base.Town.Residents, qa.Town.Residents) || !reflect.DeepEqual(base.Town.ClearLanes, qa.Town.ClearLanes) {
		t.Fatal("old town changed")
	}
	changed := 0
	for r := 0; r < base.Town.Rows; r++ {
		for c := 0; c < base.Town.Cols; c++ {
			a, b := base.Town.GroundAt(r, c), qa.Town.GroundAt(r, c)
			if a == b {
				continue
			}
			changed++
			if a != "grass" || b != "cobble" {
				t.Fatal("old paving changed", r, c, a, b)
			}
			box := image.Rect(c*16, r*16, c*16+16, r*16+16)
			// No existing authored art bounding rectangle enters the new paving.
			for _, f := range base.Town.Fixtures {
				var bounds image.Rectangle
				if local, ok := base.Town.localArt[f.Sprite]; ok {
					bounds = local.bounds()
				} else {
					for _, sp := range base.Objects.Sprites {
						if sp.ID == f.Sprite {
							w, h := sp.Source[2], sp.Source[3]
							bounds = image.Rect(-w/2, 8-h, -w/2+w, 8)
							break
						}
					}
				}
				if !bounds.Empty() && bounds.Add(townPoint(f.Cell)).Overlaps(box) {
					t.Fatal("new path beneath existing art", f.ID, r, c)
				}
			}
		}
	}
	if changed != 19 {
		t.Fatal("unexpected number of new grass→cobble cells", changed)
	}
	oldCount := len(base.Town.contact)
	// All old contacts remain, independently ordered; new footprints cannot intersect a public lane.
	for _, old := range base.Town.contact {
		found := false
		for _, cur := range qa.Town.contact {
			if old == cur {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("lost old collider", old)
		}
	}
	if len(qa.Town.contact) != oldCount+10 {
		t.Fatalf("fixed contacts %d -> %d, expected 10 native rects", oldCount, len(qa.Town.contact))
	}
	goals := map[[2]int]string{}
	for _, p := range [][2]int{{10, 61}, {10, 70}, {10, 83}, {10, 90}, {10, 103}, {10, 113}, {10, 124}, {22, 60}, {22, 69}, {22, 82}, {22, 90}, {22, 99}, {22, 112}, {22, 124}, {33, 60}, {33, 71}, {33, 83}, {33, 92}, {33, 100}, {33, 111}, {4, 43}, {4, 44}} {
		goals[p] = "door/access"
	}
	solids := append([]image.Rectangle(nil), qa.Town.contact...)
	qa.Town.WaterBounds(func(q image.Rectangle) bool { solids = append(solids, q); return true })
	if err := validateTownRoutes(&qa.Town, qa.Terrain.PlayerSole, solids, goals); err != nil {
		t.Fatal(err)
	}
}
