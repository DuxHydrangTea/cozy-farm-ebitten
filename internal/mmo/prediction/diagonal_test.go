package prediction

import (
	"encoding/json"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func open8(a, b world.Vec) bool {
	if !finite(a) || !finite(b) {
		return false
	}
	delta := b.Sub(a)
	return axis(a, b) || math.Abs(math.Abs(delta.X)-math.Abs(delta.Y)) <= 1e-9
}

func TestDiagonalNormalizedPredictionAndEffectiveFacing(t *testing.T) {
	const unit = StepPixels / math.Sqrt2
	townScope := Scope{Epoch: 2, Generation: 1, Geometry: 1, Mode: Town, Channel: "room"}
	for _, scope := range []Scope{farmScope, townScope} {
		for _, tc := range []struct {
			d, face protocol.Direction
			x, y    float64
		}{
			{protocol.DirectionUpLeft, protocol.DirectionUp, -unit, -unit},
			{protocol.DirectionUpRight, protocol.DirectionUp, unit, -unit},
			{protocol.DirectionDownLeft, protocol.DirectionDown, -unit, unit},
			{protocol.DirectionDownRight, protocol.DirectionDown, unit, unit},
		} {
			t.Run(string(tc.d), func(t *testing.T) {
				p := seed(t, scope, start, open8)
				i := p.Advance(scope, t0, held(tc.d), open8)
				bind(t, p, scope, i, 1)
				delta := world.Vec{X: tc.x, Y: tc.y}
				v := sample(t, p, scope, at(25), open8)
				eq(t, v.Position, start.Add(delta.Scale(.5)))
				if !v.Moving || v.Facing != tc.face {
					t.Fatalf("wrong render facing/motion: %+v", v)
				}
				p.Advance(scope, at(50), held(tc.d), open8)
				v = sample(t, p, scope, at(50), open8)
				eq(t, v.Position, start.Add(delta))
				if math.Abs(world.Dist2(v.Position, start)-StepPixels*StepPixels) > 1e-9 {
					t.Fatal("diagonal gains speed", v)
				}
				// Accepted direction is eight-way but pose facing stays cardinal.
				o := moved(scope, 11, 1, 1, 1, tc.d, start.Add(delta), at(50))
				if !p.Observe(scope, o, at(50), open8) {
					t.Fatal("diagonal effective boundary rejected")
				}
				p.Advance(scope, at(50), held(tc.d), open8)
				eq(t, sample(t, p, scope, at(75), open8).Position, start.Add(delta.Scale(1.5)))
				bad := moved(scope, 12, 1, 1, 1, tc.d, start.Add(delta.Scale(2)), at(100))
				bad.Facing = tc.d // never expose diagonal facing on the public pose
				if p.Observe(scope, bad, at(100), open8) {
					t.Fatal("malformed diagonal public facing accepted")
				}
				inactive(t, p, scope, at(100), open8)
				if !p.Status().NeedsNeutral || !p.Status().NeedsFresh {
					t.Fatal("malformed boundary did not fail closed")
				}
			})
		}
	}
}

func TestDiagonalCornerBlockedNoPartialOrReplay(t *testing.T) {
	// The installed authority-compatible oracle rejects a diagonal that
	// would cross a corner even when the final pose itself is walkable.
	diagonalSweeps := 0
	wall := func(a, b world.Vec) bool {
		if !open8(a, b) {
			return false
		}
		if !axis(a, b) {
			diagonalSweeps++
			return false
		}
		return true
	}
	p := seed(t, farmScope, start, wall)
	i := p.Advance(farmScope, t0, held(protocol.DirectionUpRight), wall)
	bind(t, p, farmScope, i, 1)
	v := sample(t, p, farmScope, at(17), wall)
	eq(t, v.Position, start)
	if v.Moving || diagonalSweeps == 0 || p.Status().UsedSteps != 0 {
		t.Fatal("corner rejection ignored", v, p.Status(), diagonalSweeps)
	}
	o := moved(farmScope, 11, 1, 1, 1, i.Direction, start, at(50))
	o.Moving = false
	o.Boundary.Disposition = Blocked
	if !p.Observe(farmScope, o, at(50), wall) {
		t.Fatal("blocked diagonal anchor rejected")
	}
	p.Advance(farmScope, at(50), held(i.Direction), wall)
	inactive(t, p, farmScope, at(51), wall)
	j := p.Advance(farmScope, at(52), held(protocol.DirectionLeft), wall)
	if j.ID == i.ID {
		t.Fatal("new edge retained blocked intent")
	}
	eq(t, sample(t, p, farmScope, at(69), wall).Position, start.Add(world.Vec{X: -StepPixels * 17 / 50}))
}

func TestDiagonalReversalAndStopRetirePartialLeg(t *testing.T) {
	p := seed(t, farmScope, start, open8)
	i := p.Advance(farmScope, t0, held(protocol.DirectionDownRight), open8)
	bind(t, p, farmScope, i, 1)
	v := sample(t, p, farmScope, at(16), open8)
	j := p.Advance(farmScope, at(16), held(protocol.DirectionUpLeft), open8)
	if j.ID == i.ID || p.Status().PendingSteps != 0 || p.Status().UsedSteps != 2 {
		t.Fatal("superseded leg not retired", p.Status())
	}
	eq(t, sample(t, p, farmScope, at(16), open8).Position, v.Position)
	eq(t, sample(t, p, farmScope, at(32), open8).Position, start)
	p.Advance(farmScope, at(32), neutral(), open8)
	inactive(t, p, farmScope, at(33), open8)
	if p.Status().PendingSteps != 0 || p.Status().NeedsNeutral {
		t.Fatal("physical stop did not retire leg", p.Status())
	}
}

func TestDiagonalCorrectionOnlyCollinear(t *testing.T) {
	const unit = StepPixels / math.Sqrt2
	p := seed(t, farmScope, start, open8)
	d := protocol.DirectionDownRight
	i := p.Advance(farmScope, t0, held(d), open8)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(d), open8)
	v := sample(t, p, farmScope, at(60), open8)
	if !p.Observe(farmScope, moved(farmScope, 11, 1, 1, 1, d, start, at(60)), at(60), open8) {
		t.Fatal("anchor")
	}
	eq(t, sample(t, p, farmScope, at(60), open8).Position, v.Position)
	if p.corr.start.IsZero() {
		t.Fatal("collinear correction was lost")
	}
	// An orthogonal correction must snap instead of blending across axes.
	other := start.Add(world.Vec{X: unit, Y: -unit})
	p.startCorrection(other, at(60), open8)
	if !p.corr.start.IsZero() {
		t.Fatal("non-collinear correction accepted")
	}
}

func TestDiagonalRealFarmAndTownSweepParity(t *testing.T) {
	s := r.New()
	before, _ := json.Marshal(s)
	nav := town.RiverNavigator{}
	specs := []struct {
		scope Scope
		pos   world.Vec
		sw    Sweep
	}{
		{farmScope, s.Player, s.FarmSweepClear},
		{Scope{Epoch: 2, Generation: 1, Geometry: 1, Mode: Town, Channel: "room"}, nav.Spawn(), r.TownSweepClear},
	}
	for _, spec := range specs {
		found := 0
		for _, d := range []protocol.Direction{protocol.DirectionUpLeft, protocol.DirectionUpRight, protocol.DirectionDownLeft, protocol.DirectionDownRight} {
			to := spec.pos.Add(offset(d))
			if !spec.sw(spec.pos, to) {
				continue
			}
			found++
			p := seed(t, spec.scope, spec.pos, spec.sw)
			p.Advance(spec.scope, t0, held(d), spec.sw)
			p.Advance(spec.scope, at(50), held(d), spec.sw)
			eq(t, sample(t, p, spec.scope, at(50), spec.sw).Position, to)
			if spec.scope.Mode == Town {
				eq(t, nav.Step(spec.pos, d), to)
			}
		}
		if found == 0 {
			t.Fatalf("no clear actual diagonal at spawn, scope %+v", spec.scope)
		}
	}
	after, _ := json.Marshal(s)
	if string(before) != string(after) {
		t.Fatal("prediction mutated farm geometry")
	}
}
