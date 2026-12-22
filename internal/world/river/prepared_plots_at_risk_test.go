package river

import (
	"slices"
	"testing"
)

func TestPreparedPlotsAtRiskEnumeratesExactUniquePerimeter(t *testing.T) {
	s := &State{Fields: make(map[int]Plot)}
	o := Object{Kind: Stall, Foot: At(30, 40)}
	want := []Cell{At(31, 39), At(31, 41), At(31, 42)}
	for _, p := range want {
		if !s.CanCultivate(p) {
			t.Fatalf("prepared fixture %v must be cultivable", p)
		}
		s.Fields[p.ID()] = Plot{}
	}
	// This would already conflict with the footprint, not the clearance
	// warning. Also ignore bare soil, distant fields and unrelated types.
	s.Fields[o.Foot.ID()] = Plot{}
	s.Fields[At(31, 40).ID()] = Plot{Bare: true}
	s.Fields[At(34, 41).ID()] = Plot{}
	read := func(o Object) []Cell {
		var got []Cell
		s.PreparedPlotsAtRisk(o, func(p Cell) bool { got = append(got, p); return true })
		return got
	}
	if got := read(o); !slices.Equal(got, want) {
		t.Fatalf("expected %v, not %v", want, got)
	}
	for _, bad := range []Object{{Kind: Bloom, Foot: o.Foot}, {Kind: -1, Foot: o.Foot}, {Kind: Stall, Foot: At(-1, 85)}} {
		if got := read(bad); len(got) > 0 {
			t.Fatalf("invalid or decorative placement reported %v", got)
		}
	}
	n := 0
	s.PreparedPlotsAtRisk(o, func(Cell) bool { n++; return false })
	if n != 1 {
		t.Fatalf("stop callback visited %d cells", n)
	}
	if a := testing.AllocsPerRun(100, func() {
		count := 0
		s.PreparedPlotsAtRisk(o, func(Cell) bool { count++; return true })
		if count != len(want) {
			panic("wrong count")
		}
	}); a != 0 {
		t.Fatalf("preview iterator allocated %.2f", a)
	}
}
