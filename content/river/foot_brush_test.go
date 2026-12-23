package rivercontent

import "testing"

func TestFootBrushContentIsOptionalValidatedAndDigested(t *testing.T) {
	a, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	b := a.Terrain.FootBrush
	if b == nil || !b.Enabled {
		t.Fatal("missing shipped profiles")
	}
	d := a.Digest()
	b.Flower.Tip = 2
	d2, e := a.contentDigest()
	if e != nil || d2 == d {
		t.Fatal("brush changes missing from digest")
	}
	b.Flower.Tip = 8
	if b.validate() == nil {
		t.Fatal("unbounded bend")
	}
	b.Flower.Tip = 3
	b.TownFlowers = []string{"x", "x"}
	if b.validate() == nil {
		t.Fatal("duplicate registration")
	}
	a.Terrain.FootBrush = nil
	if e := validateTerrain(&a.Terrain); e != nil {
		t.Fatalf("legacy pack failed: %v", e)
	}
}
