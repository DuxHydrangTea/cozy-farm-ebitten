package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
	"reflect"
	"testing"
)

func startWood(t *testing.T, id string) (*State, Object) {
	t.Helper()
	s := New()
	for _, o := range s.Objects {
		if o.TypeID == id {
			s.Player = o.Foot.Add(1, 0).Center()
			return s, o
		}
	}
	t.Fatal("no matching generated tree", id)
	return nil, Object{}
}
func TestWoodRealSpeciesAndDeferredLedger(t *testing.T) {
	for _, tt := range []struct {
		id          string
		hits, yield int
	}{{"tree.oak", 3, 2}, {"tree.spruce", 3, 2}, {"tree.birch", 3, 2}, {"tree.fruit", 3, 2}, {"tree.oak-young", 1, 1}} {
		t.Run(tt.id, func(t *testing.T) {
			s, o := startWood(t, tt.id)
			hit := func() int { return s.Use(Clear, o.Foot, At(0, 1), 0) }
			s.Player = o.Anchor().Add(world.Vec{X: 48})
			if hit() != 0 {
				t.Fatal("remote axe")
			}
			s.Player = o.Door().Center()
			w := s.Wood
			for i := 1; i <= tt.hits; i++ {
				if hit() != 1 || s.Wood != w {
					t.Fatal("axe directly credited material")
				}
				if i < tt.hits {
					j := s.Index(o.Foot)
					if j < 0 || s.Objects[j].ChopDamage != i || len(s.WoodDrops) != 0 {
						t.Fatal("premature fell", i)
					}
				}
			}
			if s.Index(o.Foot) >= 0 || hit() != 0 || len(s.WoodDrops) != tt.yield {
				t.Fatal("final hit", s.WoodDrops)
			}
			s.Player = o.Anchor().Add(world.Vec{X: 80})
			for range 70 {
				s.StepWoodDrops()
			}
			for _, v := range s.WoodDrops {
				if v.Pos != v.Landing || v.Age != woodSettle || v.Height() != 0 {
					t.Fatal("drop did not land")
				}
			}
			if s.Wood != w {
				t.Fatal("pickup from far")
			}
			s.Player = o.Anchor()
			s.Wood = math.MaxInt
			landed := append([]WoodDrop(nil), s.WoodDrops...)
			for range 12 {
				s.StepWoodDrops()
			}
			if !reflect.DeepEqual(landed, s.WoodDrops) || s.Wood != math.MaxInt {
				t.Fatal("full material ledger lost wood")
			}
			s.Wood = w
			for range 70 {
				s.StepWoodDrops()
			}
			if s.Wood != w+tt.yield || len(s.WoodDrops) != 0 {
				t.Fatal("ledger", s.Wood)
			}
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestWoodDropsRejectCorruption(t *testing.T) {
	s, o := startWood(t, "tree.oak-young")
	s.Use(Clear, o.Foot, At(1, 0), 0)
	d := s.WoodDrops[0]
	for _, mut := range []func(*WoodDrop){func(v *WoodDrop) { v.ID = 0 }, func(v *WoodDrop) { v.ID++ }, func(v *WoodDrop) { v.Pos.X = math.NaN() }, func(v *WoodDrop) { v.Landing.Y = -1 }, func(v *WoodDrop) { v.Radius = 0 }, func(v *WoodDrop) { v.Age = 31 }} {
		s.WoodDrops = []WoodDrop{d}
		mut(&s.WoodDrops[0])
		if s.Validate() == nil {
			t.Fatal("accepted malformed drop", s.WoodDrops)
		}
	}
	s.WoodDrops = []WoodDrop{d, d}
	if s.Validate() == nil {
		t.Fatal("duplicate")
	}
}
