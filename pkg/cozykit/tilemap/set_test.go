package tilemap

import "testing"

func sampleSet() *Set {
	s, err := NewSet([]Tile{{ID: 1, Name: "a"}, {ID: 2, Name: "b", Solid: true, Atlas: 1}})
	if err != nil {
		panic(err)
	}
	return s
}

func TestSet(t *testing.T) {
	a := Tile{ID: 3, Name: "a", Properties: map[string]string{"key": "old"}}
	for _, v := range []Tile{{}, {ID: 3, Name: "b"}, {ID: 4, Name: "a"}, {ID: 1, Name: "c", Atlas: -1}} {
		if _, err := NewSet([]Tile{a, v}); err == nil {
			t.Fatal(v)
		}
	}
	s, err := NewSet([]Tile{a})
	if err != nil {
		t.Fatal(err)
	}
	a.Properties["key"] = "changed"
	v, _ := s.Tile(3)
	v.Properties["key"] = "changed"
	v, ok := s.Tile(s.ID("a"))
	if !ok || v.Properties["key"] != "old" || s.Atlas(0) != -1 {
		t.Fatal(v)
	}
}

func BenchmarkE13(b *testing.B) {
	s := sampleSet()
	for b.Loop() {
		s.Atlas(s.ID("b"))
	}
}
