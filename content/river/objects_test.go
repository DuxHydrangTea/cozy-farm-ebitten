package rivercontent

import "testing"

func TestObjectProfileValidationBoundsAndReferences(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ObjectDocument)
	}{
		{"unindexed_west", func(d *ObjectDocument) {
			d.GroundProfiles["lamp-base"] = GroundSpec{Kind: "rects", Boxes: [][4]int{{-12, 0, 5, 7}}}
		}},
		{"unindexed_north", func(d *ObjectDocument) {
			d.GroundProfiles["lamp-base"] = GroundSpec{Kind: "rects", Boxes: [][4]int{{-4, -9, 5, 7}}}
		}},
		{"cross_ref", func(d *ObjectDocument) { d.Objects[0].Ground = "no-such-profile" }},
		{"invalid_shape", func(d *ObjectDocument) { d.GroundProfiles["typo"] = GroundSpec{Kind: "plsa"} }},
		{"pen_gap", func(d *ObjectDocument) {
			g := d.GroundProfiles["coop-yard"]
			g.GapCells = 6
			d.GroundProfiles["coop-yard"] = g
		}},
		{"frame", func(d *ObjectDocument) { d.Gate.North.Tile = 28 }},
		{"swapped_slots", func(d *ObjectDocument) { d.Objects[1], d.Objects[2] = d.Objects[2], d.Objects[1] }},
		{"asset", func(d *ObjectDocument) { d.Sprites[0].Path = "../other.png" }},
		{"ground_hinge", func(d *ObjectDocument) { d.Gate.Isolated.Box = [4]int{-3, -3, 3, 3} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Bundled()
			if err != nil {
				t.Fatal(err)
			}
			tt.change(&r.Objects)
			if err := validateObjects(&r.Objects); err == nil {
				t.Fatal("expected an explicit validation error")
			}
		})
	}
}
func TestAdditionalReusableProfileAndSprite(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := &r.Objects
	sp := d.Sprites[0]
	sp.ID = "v2.flowerpot"
	d.Sprites = append(d.Sprites, sp)
	d.GroundProfiles["short-pot"] = GroundSpec{Kind: "rects", Boxes: [][4]int{{-4, 1, 4, 5}}}
	d.Objects[21].Ground = "short-pot"
	d.Objects[21].Sprite = sp.ID
	if err = validateObjects(d); err != nil {
		t.Fatal("ordinary independent data extension refused:", err)
	}
}

func TestGateSoleAgreementRequiresRealRectangleClearance(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	r.Objects.Gate.Isolated.Box = [4]int{3, -2, 5, 0}
	if validateObjects(&r.Objects) != nil {
		t.Fatal("valid local box needs the cross-document sole check")
	}
	if validateGateSole(&r.Objects, r.Terrain.PlayerSole) == nil {
		t.Fatal("hinge grazes right edge of configured soles")
	}
}
