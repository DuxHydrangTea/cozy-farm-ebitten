package rivercontent

import (
	"reflect"
	"testing"
)

func TestHiveArtRegistryAppendAndGround(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := r.Objects
	if len(d.Objects) != 28 || d.Objects[26].ID != "silo" {
		t.Fatal("hive must append after all legacy slots")
	}
	h := d.Objects[27]
	if h.ID != "hive" || h.Slot != 27 || h.Sprite != "hive" || h.Width != 1 || h.Depth != 1 || h.Cost != 96 || h.DrawShift != [2]int{0, 0} || h.SortY != 8 || h.BuildMinRow != 0 || !reflect.DeepEqual(h.Flags, []string{"interactive"}) || h.Ground != "hive-base" {
		t.Fatal("incorrect hive registration", h)
	}
	p := d.GroundProfiles[h.Ground]
	if p.Kind != "rects" || !reflect.DeepEqual(p.Boxes, [][4]int{{-6, -1, 6, 5}, {-5, 5, -2, 7}, {2, 5, 5, 7}}) {
		t.Fatal("incorrect hive ground", p)
	}
	frameWanted := map[string][4]int{"hive": {0, 0, 16, 16}, "hive.full": {16, 0, 16, 16}, "hive.bees": {0, 0, 64, 32}}
	for _, sp := range d.Sprites {
		if crop, ok := frameWanted[sp.ID]; ok {
			wantPath := "Animals/Bee/Bee_Nest.png"
			if sp.ID == "hive.bees" {
				wantPath = "Animals/Bee/Bee_Flying_Animation.png"
			}
			if sp.Path != wantPath || sp.Source != crop {
				t.Fatal("incorrect hive frame", sp)
			}
			delete(frameWanted, sp.ID)
		}
	}
	if len(frameWanted) != 0 {
		t.Fatal("missing hive frames", frameWanted)
	}
}
