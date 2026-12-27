package river

import (
	"encoding/json"
	"math"
	"testing"
)

func TestGarden(t *testing.T) {
	s := New()
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	s.Remaining = 3000
	p := At(59, 94)
	s.Fields[p.ID()] = Plot{Moist: 100, Planted: true}
	s.Advance(Day)
	f := s.Fields[p.ID()]
	if math.Abs(f.Moist-60) > 1e-8 || math.Abs(f.Growth-1.0/3) > 1e-8 || GrowthRate(0) != .25 {
		t.Fatal(f)
	}
	s.Level = 2
	s.Can = 4
	s.Player = At(58, 95).Center()
	if s.Use(Pour, At(59, 95), At(1, 0), 2) != 4 || s.Can != 0 || s.Fields[At(60, 95).ID()].Moist != 100 || s.Fields[At(61, 95).ID()].Moist == 100 {
		t.Fatal("nearest")
	}
	s.Can = 20
	if s.Use(Pour, At(59, 95), At(1, 0), 2) != 5 || s.Can != 15 {
		t.Fatal("full cells")
	}
}
func TestPlacement(t *testing.T) {
	s := New()
	s.Stock[Barn] = 1
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if o.Kind.Natural() && o.Foot.Col >= 108 && o.Foot.Col <= 117 {
			s.Remove(i)
		}
	}
	try := func(k Kind, p Cell, move int) string { return s.Place(Object{Kind: k, Foot: p}, move, true) }
	if try(Fence, s.Objects[0].Door(), -1) == "" || s.Stock[Fence] != 14 {
		t.Fatal("door")
	}
	if try(Fence, Locate(s.Player), -1) == "" {
		t.Fatal("player")
	}
	if m := try(Barn, At(53, 112), -1); m != "" {
		t.Fatal(m)
	}
	i := len(s.Objects) - 1
	s.Objects[i].Herd = []Animal{{ID: 1, Goods: 2}, {ID: 2, Goods: 1}, {ID: 3}, {ID: 4}}
	if m := try(Barn, At(62, 113), i); m != "" {
		t.Fatal(m)
	}
	data, _ := json.Marshal(s)
	var b State
	if e := json.Unmarshal(data, &b); e != nil {
		t.Fatal(e)
	}
	if e := b.Validate(); e != nil || b.Objects[i].Herd[0].Goods != 2 {
		t.Fatal(e)
	}
}
