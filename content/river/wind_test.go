package rivercontent

import "testing"

func TestWindProfilesCompatibilityValidationAndDigest(t *testing.T) {
	s, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	w := s.Terrain.Wind
	if w == nil || w.Strength <= 0 || w.validate() != nil {
		t.Fatal(w)
	}
	old := s.Digest()
	w.Strength = .3
	d, _ := s.contentDigest()
	if d == old {
		t.Fatal("undigested wind")
	}
	w.Leaves.Max = 99
	if w.validate() == nil {
		t.Fatal("unbounded particles")
	}
	w.Leaves.Max = 3
	w.Town["oak"] = "bad"
	if w.validate() == nil {
		t.Fatal("unknown response")
	}
	s.Terrain.Wind = nil
	if err = validateTerrain(&s.Terrain); err != nil {
		t.Fatal("legacy pack", err)
	}
}
