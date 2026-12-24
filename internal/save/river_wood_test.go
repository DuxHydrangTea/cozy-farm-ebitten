package save

import (
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWoodPartialHitsLootAndAwayReopen(t *testing.T) {
	s := r.New()
	var big, small r.Object
	for _, o := range s.Objects {
		if o.TypeID == "tree.oak" {
			big = o
		}
		if o.TypeID == "tree.oak-young" {
			small = o
		}
		if big.TypeID != "" && small.TypeID != "" {
			break
		}
	}
	path := filepath.Join(t.TempDir(), "test.json")
	wood := s.Wood
	hit := func(o r.Object) {
		t.Helper()
		s.Player = o.Door().Center()
		if s.Use(r.Clear, o.Foot, r.At(-1, 0), 0) != 1 {
			t.Fatal("failed axe", o.TypeID)
		}
	}
	reopen := func() {
		t.Helper()
		if err := SaveRiver(path, s); err != nil {
			t.Fatal(err)
		}
		var err error
		s, err = OpenRiver(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	hit(big)
	hit(big)
	hit(small)
	for range 7 {
		s.StepWoodDrops()
	}
	before := s.WoodDrops[0]
	reopen()
	if i := s.Index(big.Foot); s.Objects[i].ChopDamage != 2 || s.WoodDrops[0] != before || s.Wood != wood {
		t.Fatal("mid-flight/partial not retained")
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town gate")
	}
	reopen()
	for range 60 {
		s.StepWoodDrops()
	}
	if !s.InTown() || s.Use(r.Clear, big.Foot, r.At(1, 0), 0) != 0 || s.WoodDrops[0] != before {
		t.Fatal("farm simulated while in town")
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("farm return")
	}
	hit(big)
	if len(s.WoodDrops) != 3 || s.Wood != wood {
		t.Fatal("fell on hit three")
	}
	pending := append([]r.WoodDrop(nil), s.WoodDrops...)
	reopen()
	if !reflect.DeepEqual(s.WoodDrops, pending) {
		t.Fatal("changed ids/positions")
	}
	for _, tree := range []r.Object{big, small} {
		s.Player = tree.Foot.Center()
		for range 90 {
			s.StepWoodDrops()
		}
	}
	reopen()
	if s.Wood != wood+3 || len(s.WoodDrops) != 0 || s.Index(big.Foot) >= 0 || s.Index(small.Foot) >= 0 {
		t.Fatal("duplicated or lost materials")
	}
}
