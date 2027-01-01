package river

import (
	"bytes"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"testing"
)

func TestRouteWitnessExactGeometryAndPose(t *testing.T) {
	s := New()
	if err := s.ValidateLoadedWithRouteWitness(nil); err != nil {
		t.Fatal(err)
	}
	w := s.RouteWitness()
	if !w.matches(s, true) {
		t.Fatal("starter strong witness missing")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var clone, cold State
	if err = json.Unmarshal(raw, &clone); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &cold); err != nil {
		t.Fatal(err)
	}
	if err = clone.ValidateLoadedWithRouteWitness(w); err != nil {
		t.Fatal(err)
	}
	if err = cold.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(clone)
	b, _ := json.Marshal(cold)
	if !bytes.Equal(a, b) || clone.RouteWitness() != w {
		t.Fatal("loaded bytes or memo mismatch")
	}
	// Non-topology economy/clock and plot changes cannot alter the graph.
	clone.Coins++
	if !w.matches(&clone, true) {
		t.Fatal("economy retired route proof")
	}
	// Exact feet are required even in the same tile.
	clone.Player = clone.Player.Add(world.Vec{X: 0.25})
	if w.matches(&clone, false) {
		t.Fatal("accepted changed fractional feet")
	}
	clone.Player = s.Player
	// Direct public object geometry changes may bypass structureEpoch.
	clone.Objects[0].Foot.Col++
	if w.matches(&clone, false) {
		t.Fatal("accepted shifted building")
	}
	clone.Objects[0].Foot.Col--
	clone.Objects[0].SubCol++
	if w.matches(&clone, false) {
		t.Fatal("accepted translated prop")
	}
	clone.Objects[0].SubCol--
	clone.ResourceNodeDeltas = append(clone.ResourceNodeDeltas, ResourceNodeState{ID: "test-only"})
	if w.matches(&clone, false) {
		t.Fatal("accepted altered surface resources")
	}
}

func TestRouteWitnessRejectClosedFenceSameEpoch(t *testing.T) {
	s := New()
	// Seed a valid snapshot in the exact spot before adding ring geometry.
	center := At(38, 100)
	for i := len(s.Objects) - 1; i >= 3; i-- {
		o := s.Objects[i]
		if abs(o.Foot.Row-center.Row) <= 3 && abs(o.Foot.Col-center.Col) <= 3 && o.Kind.Natural() {
			s.detachObject(i)
		}
	}
	s.Player = center.Center().Add(world.Vec{X: 1.25, Y: 2.5})
	if err := s.ValidateLoadedWithRouteWitness(nil); err != nil {
		t.Fatal(err)
	}
	w := s.RouteWitness()
	if !w.matches(s, true) {
		t.Fatal("valid witness missing")
	}
	epoch := s.structureEpoch
	// Inject the closed ring through Objects, keeping the old epoch. Validation
	// must still recompute and reject; never use the witness as a blanket bool.
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			p := center.Add(dr, dc)
			if s.Index(p) >= 0 || Land(p) != Grass {
				t.Fatalf("fixture collision %v", p)
			}
			s.Objects = append(s.Objects, Object{Kind: Fence, Foot: p})
			s.mark(len(s.Objects) - 1)
		}
	}
	if s.structureEpoch != epoch || !s.Fits(s.Player) || w.matches(s, false) {
		t.Fatal("bad closed-ring witness fixture")
	}
	if got := s.Routes(); got == "" {
		t.Fatal("closed ring not rejected by oracle")
	}
	if err := s.Validate(); err == nil {
		t.Fatal("route witness blessed closed ring")
	}
}

func TestRouteWitnessRejectDifferentValidFeetSameTopology(t *testing.T) {
	s := New()
	center := At(38, 100)
	for i := len(s.Objects) - 1; i >= 3; i-- {
		o := s.Objects[i]
		if abs(o.Foot.Row-center.Row) <= 3 && abs(o.Foot.Col-center.Col) <= 3 && o.Kind.Natural() {
			s.detachObject(i)
		}
	}
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			p := center.Add(dr, dc)
			if s.Index(p) >= 0 || Land(p) != Grass {
				t.Fatalf("fixture collision %v", p)
			}
			s.Objects = append(s.Objects, Object{Kind: Fence, Foot: p})
			s.mark(len(s.Objects) - 1)
		}
	}
	// Exterior starts outside the ring with all doors reachable. The same
	// topology cannot prove a route from inside the closed ring.
	if err := s.ValidateLoadedWithRouteWitness(nil); err != nil {
		t.Fatal(err)
	}
	w := s.RouteWitness()
	if w == nil || !w.matches(s, true) {
		t.Fatal("strong witness missing")
	}
	s.Player = center.Center().Add(world.Vec{X: 1.25, Y: 2.5})
	if !s.Fits(s.Player) || w.matches(s, false) {
		t.Fatal("same topology, wrong feet")
	}
	if err := s.Validate(); err == nil {
		t.Fatal("witness authorized route across closed rail")
	}
}

func TestRouteWitnessBoundAndZones(t *testing.T) {
	s := New()
	if err := s.ValidateLoadedWithRouteWitness(nil); err != nil {
		t.Fatal(err)
	}
	w := s.RouteWitness()
	s.TownVisit = &TownVisit{}
	if w.matches(s, false) {
		t.Fatal("town used farm witness")
	}
	s.TownVisit = nil
	s.Objects = make([]Object, maxRouteWitnessObjects+1)
	if s.captureRouteWitness(false) != nil {
		t.Fatal("unbounded witness")
	}
}
