package river

import "testing"

func TestLegacyPathsStayWalkableButCannotBeBuilt(t *testing.T) {
	s := New()
	if s.Stock[Path] != 0 || QuickConstruction(Path) != QuickEmpty {
		t.Fatal("paths offered to new farm")
	}
	// Recreate an existing farm with remaining stock and a placed path.
	s.Stock[Path] = 12
	pos := Locate(s.Player)
	o := Object{Kind: Path, Foot: pos}
	i := len(s.Objects)
	s.Objects = append(s.Objects, o)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if !s.Walkable(pos) || s.Index(pos) != i {
		t.Fatal("legacy path lost")
	}
	stock, wood, coins := s.Stock, s.Wood, s.Coins
	s.Acquire(Path, true)
	s.Acquire(Path, false)
	for _, commit := range []bool{false, true} {
		for _, moving := range []int{-1, i} {
			if s.Place(Object{Kind: Path, Foot: At(55, 92)}, moving, commit) == "" {
				t.Fatal("accepted path", moving, commit)
			}
		}
	}
	if s.Stock != stock || s.Wood != wood || s.Coins != coins || s.Index(pos) != i || len(s.Objects) != i+1 {
		t.Fatal("path action changed farm")
	}
}
