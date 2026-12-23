package rivercontent

import (
	"image"
	"strings"
	"testing"
)

func TestNamedClearLanesRejectNarrowingAndContactIntrusions(t *testing.T) {
	base := func() TownSpec {
		return TownSpec{Rows: 12, Cols: 15, Ground: []TownPatch{{Kind: "road", Rect: [4]int{2, 2, 4, 9}}}, ClearLanes: []TownClearLane{{ID: "main", Rect: [4]int{2, 2, 4, 9}, MinWidth: 4}}}
	}
	sole := SoleSpec{Left: -3, Top: -2, Right: 3, Bottom: 0}
	for _, tt := range []struct {
		name string
		edit func(*TownSpec)
		box  image.Rectangle
		want string
	}{
		{"normal", nil, image.Rectangle{}, ""},
		{"flush grass-side fence", nil, image.Rect(160, 96, 176, 100), ""},
		{"one pixel of a boundary inside", nil, image.Rect(160, 95, 176, 100), "obstructs"},
		{"bay of later grass", func(z *TownSpec) { z.Ground = append(z.Ground, TownPatch{Kind: "grass", Rect: [4]int{3, 6, 1, 1}}) }, image.Rectangle{}, "missing paved"},
		{"later plaza intentionally joins", func(z *TownSpec) { z.Ground = append(z.Ground, TownPatch{Kind: "plaza", Rect: [4]int{3, 6, 1, 1}}) }, image.Rectangle{}, ""},
		{"narrow bypass", func(z *TownSpec) { z.ClearLanes[0].Rect[2] = 3 }, image.Rectangle{}, "width"},
		{"duplicate IDs", func(z *TownSpec) { z.ClearLanes = append(z.ClearLanes, z.ClearLanes[0]) }, image.Rectangle{}, "unique"},
		{"malformed extent", func(z *TownSpec) { z.ClearLanes[0].Rect[0] = -1 }, image.Rectangle{}, "bounds"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			z := base()
			ttBoxes := []image.Rectangle{}
			if tt.edit != nil {
				tt.edit(&z)
			}
			if !tt.box.Empty() {
				ttBoxes = append(ttBoxes, tt.box)
			}
			e := validateTownLanes(&z, sole, ttBoxes, nil)
			if tt.want == "" && e != nil || tt.want != "" && (e == nil || !strings.Contains(e.Error(), tt.want)) {
				t.Fatalf("expected %q, got %v", tt.want, e)
			}
		})
	}
	// A small foot rectangle on an adjacent grass tile can still catch
	// custom soles crossing the outermost line of cell centers.
	z := base()
	sole.Left = -10
	if e := validateTownLanes(&z, sole, []image.Rectangle{image.Rect(30, 40, 31, 45)}, nil); e == nil {
		t.Fatal("ignored registered sole reach")
	}
}

func TestRoadsideSpriteFootRatherThanCellOrSpriteBounds(t *testing.T) {
	town := TownSpec{Rows: 8, Cols: 8, Ground: []TownPatch{{Kind: "road", Rect: [4]int{1, 3, 6, 3}}}, RoadsideSprites: []string{"bench"}, Fixtures: []TownFixture{{ID: "seat", Sprite: "bench", Cell: [2]int{2, 2}, Solid: [4]int{-4, 0, 9, 4}}}}
	check := func() error {
		return validateTownLanes(&town, SoleSpec{Left: -3, Right: 3, Top: -2}, nil, map[string]SpriteSpec{"bench": {ID: "bench"}})
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), "[2,3]") {
		t.Fatal("a 1px spill from a grass anchor must be rejected", err)
	}
	town.Fixtures[0].Solid[2] = 8
	if err := check(); err != nil {
		t.Fatal("flush edge incorrectly blocked", err)
	}
	town.Fixtures[0].Solid[2] = 9
	town.Ground = append(town.Ground, TownPatch{Kind: "plaza", Rect: [4]int{2, 3, 1, 1}})
	if err := check(); err != nil {
		t.Fatal("later seating alcove was not used as final material", err)
	}
	town.RoadsideSprites = []string{"unregistered"}
	if err := check(); err == nil {
		t.Fatal("unknown roadside sprite")
	}
}
