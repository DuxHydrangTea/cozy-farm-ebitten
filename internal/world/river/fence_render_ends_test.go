package river

import (
	"encoding/json"
	"testing"
)

func TestFenceGateEndsAllHingeTopologies(t *testing.T) {
	dirs := [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}}
	for mask := 0; mask < 16; mask++ {
		s := new(State)
		gate := At(58, 122)
		s.Objects = []Object{{Kind: Gate, Foot: gate}}
		s.mark(0)
		for n, d := range dirs {
			if mask&(1<<n) != 0 {
				s.Objects = append(s.Objects, Object{Kind: Fence, Foot: gate.Add(d.Row, d.Col)})
				s.mark(len(s.Objects) - 1)
			}
		}
		before, _ := json.Marshal(s)
		hinge := s.GateGroundAt(gate)
		for n, d := range dirs {
			if mask&(1<<n) == 0 {
				continue
			}
			p := gate.Add(d.Row, d.Col)
			want := uint8(1 << ((n + 2) % 4))
			if hinge.DrawShift.X*d.Col+hinge.DrawShift.Y*d.Row > 0 {
				want = 0
			}
			if got := s.FenceGateEnds(p); got != want {
				t.Fatalf("mask %04b fence %v: got %04b want %04b hinge=%v", mask, p, got, want, hinge)
			}
		}
		after, _ := json.Marshal(s)
		if string(before) != string(after) || s.GateGroundAt(gate) != hinge {
			t.Fatal("render projection changed save or hinge", mask)
		}
	}
}

func TestFenceGateEndsEmptyAndOrdinaryRails(t *testing.T) {
	s := new(State)
	p := At(0, 0)
	s.Objects = []Object{{Kind: Fence, Foot: p}, {Kind: Fence, Foot: p.Add(0, 1)}, {Kind: Fence, Foot: p.Add(1, 0)}}
	for i := range s.Objects {
		s.mark(i)
	}
	for _, o := range s.Objects {
		if got := s.FenceGateEnds(o.Foot); got != 0 {
			t.Fatal(o.Foot, got)
		}
	}
}
