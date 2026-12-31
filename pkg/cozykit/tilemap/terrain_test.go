package tilemap

import (
	"image"
	"testing"
)

func terrainFixture() (*Layer, *Brush) {
	s, _ := NewSet([]Tile{{ID: 1, Name: "base", Terrain: "A"}, {ID: 2, Name: "east", Terrain: "A", Atlas: 1}, {ID: 3, Name: "west", Terrain: "A", Atlas: 2}, {ID: 4, Name: "other", Terrain: "B", Atlas: 3}})
	m, _ := New(s, image.Rect(0, 0, 8, 8), 16, 4, "base")
	b, _ := NewBrush(s, []Rule{{1, map[uint8]ID{East: 2, West: 3}}, {Base: 4}})
	return m.Layer("base"), b
}

func TestTerrain(t *testing.T) {
	seen := map[uint8]bool{}
	for i := range 256 {
		bits := Normalize(uint8(i))
		seen[bits] = true
		if Normalize(bits) != bits || bits&15 != uint8(i)&15 {
			t.Fatal(i)
		}
	}
	if len(seen) != 47 || Normalize(NorthEast|East) != East || Normalize(19) != 19 {
		t.Fatal(seen)
	}
	l, b := terrainFixture()
	p, q := image.Pt(3, 2), image.Pt(4, 2)
	if b.Paint(l, p, "A") != nil || b.Paint(l, q, "A") != nil || l.At(p) != 2 || l.At(q) != 3 {
		t.Fatal("join")
	}
	if b.Paint(l, q, "unknown") == nil || l.At(q) != 3 || b.Paint(l, q, "B") != nil || l.At(p) != 1 || l.At(q) != 4 {
		t.Fatal("replace")
	}
	if b.Paint(l, q, "") != nil || l.At(q) != 0 {
		t.Fatal("erase")
	}
	if _, err := NewBrush(b.set, []Rule{{1, map[uint8]ID{East: 4}}}); err == nil {
		t.Fatal("wrong terrain")
	}
}

func BenchmarkE15(b *testing.B) {
	l, brush := terrainFixture()
	p := image.Pt(3, 3)
	_ = brush.Paint(l, image.Pt(4, 3), "A")
	for i := 0; b.Loop(); i++ {
		brush.Paint(l, p, [2]string{"A", "B"}[i%2])
	}
}
