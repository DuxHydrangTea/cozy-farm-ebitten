package rivercontent

import (
	"image"
	"strings"
	"testing"
)

func TestLocalTownArtUsesSharedCompoundSolidsAndDepth(t *testing.T) {
	p := TownArt{ID: "town.test-stand", Asset: "Outdoor decoration/Signs.png", Source: [4]int{0, 0, 32, 24}, Solids: [][4]int{{-12, -8, -9, 7}, {9, -8, 12, 7}}, SortY: 4}
	r, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	// Minimal independent town so shipped districts and fixture ordering can change.
	center := [2]int{13, 10}
	shop, sale := [2]int{7, 5}, [2]int{7, 15}
	town := TownSpec{Version: 1, ID: "qa.town", Name: "QA",
		Rows: 20, Cols: 20, Art: []TownArt{p}, Portal: TownPortal{FarmCell: [2]int{56, 98}, FarmArrival: [2]int{56, 97}, TownCell: [2]int{17, 10}, TownArrival: [2]int{15, 10}},
		Ground: []TownPatch{{Kind: "road", Rect: [4]int{7, 1, 2, 18}}},
		Fixtures: []TownFixture{
			{ID: "a", Name: "A", Sprite: "stall", Cell: [2]int{6, 5}, Service: "seed_shop", Approach: &shop},
			{ID: "b", Name: "B", Sprite: "stall", Cell: [2]int{6, 15}, Service: "produce_market", Approach: &sale},
			{ID: "p", Name: "P", Sprite: p.ID, Cell: center, Service: "none"},
		},
		Residents: []TownResident{{ID: "ka", Name: "A", Line: "A", Cell: [2]int{7, 4}, Skin: 0, Venue: "a"}, {ID: "kb", Name: "B", Line: "B", Cell: [2]int{7, 16}, Skin: 1, Venue: "b"}},
	}
	if e := validateTown(&town, &r.Objects, r.Terrain.PlayerSole); e != nil {
		t.Fatal(e)
	}
	if y := town.SortedGroundY(town.Fixtures[2]); y != center[0]*16+8+4 {
		t.Fatalf("authored ground pivot = %d", y)
	}
	c := townPoint(center)
	i := 0
	for b := range town.CollisionRects {
		if b != image.Rect(p.Solids[i][0], p.Solids[i][1], p.Solids[i][2], p.Solids[i][3]).Add(c) {
			t.Fatalf("F8 source contains wrong geometry: %v", b)
		}
		if c.In(b) {
			t.Fatal("open center spuriously blocked")
		}
		i++
	}
	if i != 2 {
		t.Fatal("should emit only two posts, not the sprite envelope", i)
	}
	for name, change := range map[string]func(*TownSpec){
		"local namespace":          func(s *TownSpec) { s.Art[0].ID = "stall" },
		"duplicate profile":        func(s *TownSpec) { s.Art = append(s.Art, s.Art[0]) },
		"asset path escape":        func(s *TownSpec) { s.Art[0].Asset = "../outside.png" },
		"crop overflow":            func(s *TownSpec) { s.Art[0].Source = [4]int{2040, 0, 32, 24} },
		"outside artwork":          func(s *TownSpec) { s.Art[0].Solids = [][4]int{{-200, 0, 16, 8}} },
		"depth out of bounds":      func(s *TownSpec) { s.Art[0].SortY = 10000 },
		"cut-off roof at map edge": func(s *TownSpec) { s.Fixtures[2].Cell = [2]int{0, 0} },
		"two sources of truth":     func(s *TownSpec) { s.Fixtures[2].Solid = [4]int{-1, -1, 1, 1} },
	} {
		t.Run(name, func(t *testing.T) {
			v := town
			v.Art = append([]TownArt{}, town.Art...)
			v.Fixtures = append([]TownFixture{}, town.Fixtures...)
			change(&v)
			if e := validateTown(&v, &r.Objects, r.Terrain.PlayerSole); e == nil || !strings.Contains(e.Error(), "town.") {
				t.Fatalf("invalid profile was accepted or not identified: %v", e)
			}
		})
	}
}
