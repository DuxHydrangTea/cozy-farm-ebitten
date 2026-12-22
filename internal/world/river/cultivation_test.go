package river

import "testing"

func TestCultivationLimits(t *testing.T) {
	s := New()
	d := At(1, 0)
	blocked := func(p Cell) {
		t.Helper()
		for stage, tool := range []Tool{Hoe, Hoe, Sow} {
			delete(s.Fields, p.ID())
			if stage > 0 {
				s.Fields[p.ID()] = Plot{Bare: stage == 1}
			}
			if s.Targets(tool, p, d, 0)[0].Status != Invalid || s.Use(tool, p, d, 0) != 0 {
				t.Fatalf("allowed %v stage %d", p, stage)
			}
			f, ok := s.Fields[p.ID()]
			if ok != (stage > 0) || f.Bare != (stage == 1) || f.Planted {
				t.Fatal("blocked plot changed")
			}
		}
		delete(s.Fields, p.ID())
	}
	for _, p := range []Cell{At(56, 92), At(52, 170), At(56, 170), At(2, 174), At(95, 145)} {
		if Land(p) == Grass {
			t.Fatal("fixture is grass", p)
		}
		blocked(p)
	}
	// Top-left diagonal, side and front of the five-by-three farmhouse.
	for _, p := range []Cell{At(46, 89), At(48, 95), At(50, 94), At(50, 84)} {
		if Land(p) != Grass || s.Index(p) >= 0 {
			t.Fatal("not open grass", p)
		}
		blocked(p)
	}
	p := At(46, 89)
	s.Fields[p.ID()] = Plot{Planted: true, Growth: 1}
	if s.Use(Reap, p, d, 0) != 1 || s.Use(Sow, p, d, 0) != 0 {
		t.Fatal("legacy crop harvest or replant")
	}
}
func TestCultivationBorderFollowsBuildings(t *testing.T) {
	s := &State{Fields: map[int]Plot{}}
	b := Object{Kind: Barn, Foot: At(48, 92)}
	s.Objects = []Object{b}
	s.mark(0)
	for _, p := range []Cell{At(40, 87), At(40, 97), At(49, 87), At(49, 97), At(44, 97)} {
		if Land(p) != Grass || s.CanCultivate(p) {
			t.Fatal("barn border", p)
		}
	}
	if !s.CanCultivate(At(44, 98)) {
		t.Fatal("second tile blocked")
	}
	s.Objects[0].Kind = Fence
	s.grid = [Size]int{}
	s.mark(0)
	if !s.CanCultivate(At(48, 93)) {
		t.Fatal("fence should not reserve neighbors")
	}
}
