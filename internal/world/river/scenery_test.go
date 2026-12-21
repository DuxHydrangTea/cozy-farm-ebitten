package river

import "testing"

func TestRiverLandscapeClearance(t *testing.T) {
	s := New()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	var trees []Cell
	for _, o := range s.Objects {
		for p := range o.Cells {
			if o.Solid() && Land(p) == Road {
				t.Errorf("%s on trail %v", Catalog[o.Kind].Name, p)
			}
		}
		if o.Kind >= Oak && o.Kind <= Spruce {
			for _, p := range trees {
				if sq(p.Row-o.Foot.Row)+sq(p.Col-o.Foot.Col) < 9 {
					t.Fatalf("overcrowding %v %v", p, o.Foot)
				}
			}
			trees = append(trees, o.Foot)
			if s.Walkable(o.Foot) {
				t.Fatal("missing trunk")
			}
		}
	}
	// Flood only along terrain corridors, excluding field and meadow shortcuts.
	seen := map[Cell]bool{}
	todo := []Cell{Locate(s.Player)}
	for len(todo) > 0 {
		p := todo[0]
		todo = todo[1:]
		if seen[p] || !p.Valid() || !s.Fits(p.Center()) {
			continue
		}
		switch Land(p) {
		case Road, Bridge, Dock:
		default:
			continue
		}
		seen[p] = true
		for _, d := range []Cell{{1, 0}, {-1, 0}, {0, -1}, {0, 1}} {
			todo = append(todo, p.Add(d.Row, d.Col))
		}
	}
	for _, p := range []Cell{At(35, 46), At(56, 184), At(95, 147), At(127, 92), At(50, 92), At(52, 100), At(52, 85)} {
		if !seen[p] {
			t.Errorf("cannot reach %v from home", p)
		}
	}
}
func TestRiverPropsReturn(t *testing.T) {
	s := New()
	for _, k := range []Kind{Picnic, Sign, Scarecrow, Barrel, Planter, Hay} {
		for i, o := range s.Objects {
			if o.Kind == k {
				n := s.Stock[k]
				if !s.Remove(i) || s.Stock[k] != n+1 {
					t.Fatal("reclaim", k)
				}
				if msg := s.Place(o, -1, true); msg != "" {
					t.Fatal(k, msg)
				}
				break
			}
		}
	}
}
