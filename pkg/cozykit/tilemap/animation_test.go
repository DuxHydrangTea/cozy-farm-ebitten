package tilemap

import "testing"

func TestAnimation(t *testing.T) {
	tile := Tile{ID: 1, Name: "a", Animation: []int{3, 1, 2}}
	if _, err := NewSet([]Tile{tile}); err == nil {
		t.Fatal("duration")
	}
	tile.TicksPerFrame = 2
	s, err := NewSet([]Tile{tile})
	if err != nil {
		t.Fatal(err)
	}
	tile.Animation[0] = 0
	for i, want := range []int{3, 3, 1, 1, 2, 2, 3} {
		if s.Frame(1, uint64(i)) != want {
			t.Fatal(i)
		}
	}
}

func BenchmarkE17(b *testing.B) {
	s, _ := NewSet([]Tile{{ID: 1, Name: "a", Animation: []int{3, 1, 2}, TicksPerFrame: 4}})
	for i := uint64(0); b.Loop(); i++ {
		s.Frame(1, i)
	}
}
