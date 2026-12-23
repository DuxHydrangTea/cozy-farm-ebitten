package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

// Drive the game's real swept Move at three shipped walls and their visible
// open ends. Both sides fit separately: the test catches tunneling as well as
// full-cell invisible blocking outside the end of painted art.
func TestTownShippedBoundaryWalkAndVisibleGaps(t *testing.T) {
	s := lifeTown(t)
	town := &c.Active().Town
	for _, test := range []struct {
		id        string
		wall, gap [2]int
	}{
		{"hedge", [2]int{6, 3}, [2]int{6, 6}},
		{"stone", [2]int{12, 47}, [2]int{12, 45}},
		{"wood", [2]int{28, 3}, [2]int{28, 5}},
	} {
		t.Run(test.id, func(t *testing.T) {
			tile, ok := town.BoundaryAt(test.wall)
			if !ok || tile.Profile != test.id || tile.Mask != 10 {
				t.Fatalf("expected an actual horizontal %s at %v: %+v", test.id, test.wall, tile)
			}
			if _, ok := town.BoundaryAt(test.gap); ok {
				t.Fatal("registered tile at visible gap")
			}
			for _, q := range []struct {
				p           [2]int
				shouldCross bool
			}{{test.wall, false}, {test.gap, true}} {
				pos := townCell(q.p).Center()
				a := world.Vec{X: pos.X, Y: pos.Y - 7}
				b := world.Vec{X: pos.X, Y: pos.Y + 10}
				if !s.Fits(a) || !s.Fits(b) {
					t.Fatalf("%s crossing endpoints not valid; choose the actual free shoulders at %v", test.id, q.p)
				}
				s.Player = a
				s.Move(0, b.Y-a.Y)
				if (s.Player == b) != q.shouldCross {
					t.Fatalf("%s unexpected world move across %v from %+v to %+v", test.id, q.p, a, s.Player)
				}
				s.Player = b
				s.Move(0, a.Y-b.Y)
				if (s.Player == a) != q.shouldCross {
					t.Fatalf("%s unexpected reverse crossing at %v", test.id, q.p)
				}
			}
		})
	}
}
