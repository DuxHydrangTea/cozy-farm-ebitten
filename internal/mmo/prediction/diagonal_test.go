package prediction

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestDiagonalMovementSpeedAndWallSlidingParity(t *testing.T) {
	p := &Predictor{}
	t0 := time.Unix(1_700_000_000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	// Axis-aligned wall along y < 99 (so moving up_right slides smoothly along +X).
	wallTop := func(a, b world.Vec) bool {
		if a.X != b.X && a.Y != b.Y {
			return false
		}
		return a.Y >= 99 && b.Y >= 99
	}
	openAxis := func(a, b world.Vec) bool {
		return a.X == b.X || a.Y == b.Y
	}

	start := world.Vec{X: 100, Y: 100}
	obs := Observation{
		Scope:    farmScope,
		Tick:     1,
		Received: at(0),
		Position: start,
		Facing:   protocol.DirectionDown,
		Moving:   false,
		Boundary: Boundary{
			Verified:           true,
			AcceptedSeq:        0,
			EffectiveSeq:       0,
			EffectiveTick:      1,
			SentThrough:        0,
			EffectiveDirection: protocol.DirectionStop,
			Disposition:        Idle,
		},
	}
	if !p.Observe(farmScope, obs, at(0), openAxis) {
		t.Fatal("failed to observe initial anchor")
	}
	p.Advance(farmScope, at(0), Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}, openAxis)

	// 1. Open diagonal up_right step must normalize speed to StepPixels (1/sqrt(2) per axis).
	p.Advance(farmScope, at(16), Control{Allowed: true, Direction: protocol.DirectionUpRight}, openAxis)
	v, ok := p.Sample(farmScope, at(66), openAxis)
	if !ok {
		t.Fatal("expected active diagonal visual sample")
	}
	wantDx, wantDy := protocol.DirectionUpRight.StepDelta(StepPixels)
	if math.Abs((v.Position.X-start.X)-wantDx) > 1e-6 || math.Abs((v.Position.Y-start.Y)-wantDy) > 1e-6 {
		t.Fatalf("diagonal delta = (%f, %f), want (%f, %f)", v.Position.X-start.X, v.Position.Y-start.Y, wantDx, wantDy)
	}
	if math.Abs(math.Hypot(v.Position.X-start.X, v.Position.Y-start.Y)-StepPixels) > 1e-6 {
		t.Fatalf("diagonal speed not normalized to %f: got %f", StepPixels, math.Hypot(v.Position.X-start.X, v.Position.Y-start.Y))
	}
	if v.Facing != protocol.DirectionUpRight {
		t.Fatalf("facing = %q, want %q", v.Facing, protocol.DirectionUpRight)
	}
	// Crossing leg.end by a few milliseconds before next Update must not drop Moving to false.
	if !v.Moving {
		t.Fatal("expected Moving=true right at 50ms leg boundary while still holding key")
	}
	vAfter, ok := p.Sample(farmScope, at(74), openAxis)
	if !ok || !vAfter.Moving {
		t.Fatalf("expected Moving=true 8ms past leg boundary before next Update, got ok=%v moving=%v", ok, vAfter.Moving)
	}

	// 2. Diagonal wall-sliding must match river.StepMMOAxisSeparated identically.
	p2 := &Predictor{}
	if !p2.Observe(farmScope, obs, at(0), wallTop) {
		t.Fatal("failed to observe wallTop anchor")
	}
	p2.Advance(farmScope, at(0), Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}, wallTop)
	intent2 := p2.Advance(farmScope, at(16), Control{Allowed: true, Direction: protocol.DirectionUpRight}, wallTop)
	if !p2.RecordSent(Sent{Scope: farmScope, IntentID: intent2.ID, Sequence: 1, Direction: protocol.DirectionUpRight}) {
		t.Fatal("failed to record sent diagonal intent")
	}
	slideVis, ok := p2.Sample(farmScope, at(66), wallTop)
	if !ok {
		t.Fatal("expected wall-sliding diagonal sample")
	}
	serverNext, serverMoved := r.StepMMOAxisSeparated(start, wantDx, wantDy, wallTop)
	if !serverMoved {
		t.Fatal("expected server axis-separated slide to move")
	}
	if slideVis.Position != serverNext {
		t.Fatalf("prediction slide %v != server StepMMOAxisSeparated %v", slideVis.Position, serverNext)
	}

	// 3. Corner-hugging diagonal step where straight chord midpoint clips the
	// obstacle corner (x < 101.8 && y < 99.8 blocked), while X-then-Y
	// (100,100) -> (103.71,100) -> (103.71,96.29) is completely clear.
	cornerObstacle := func(a, b world.Vec) bool {
		if a.X != b.X && a.Y != b.Y {
			return false
		}
		minX, maxX := math.Min(a.X, b.X), math.Max(a.X, b.X)
		minY, maxY := math.Min(a.Y, b.Y), math.Max(a.Y, b.Y)
		// Obstacle occupies x < 102.2, y < 99.5: chord midpoint (~101.85, 98.14) is inside!
		if minX < 102.2 && minY < 99.5 && maxX > 90 && maxY > 90 {
			return false
		}
		return true
	}
	p3 := &Predictor{}
	if !p3.Observe(farmScope, obs, at(0), cornerObstacle) {
		t.Fatal("failed to observe corner anchor")
	}
	p3.Advance(farmScope, at(0), Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}, cornerObstacle)
	p3.Advance(farmScope, at(16), Control{Allowed: true, Direction: protocol.DirectionUpRight}, cornerObstacle)
	// Sample across the entire 50ms leg (including midpoint at(41) where chord clips corner):
	// Sample must stay active (ok=true) without rubber-banding back to start.
	for _, ms := range []int{24, 33, 41, 50, 58, 66} {
		cv, ok := p3.Sample(farmScope, at(ms), cornerObstacle)
		if !ok {
			t.Fatalf("corner diagonal sample rubber-banded at %dms", ms)
		}
		if !cornerObstacle(cv.Position, cv.Position) {
			t.Fatalf("corner diagonal sample entered obstacle at %dms: %v", ms, cv.Position)
		}
	}

	// 4. 2D sub-tick correction while holding diagonal blends smoothly over 100ms
	// rather than snapping when error vector is axis-aligned (from wall-slide).
	obsSlide := Observation{
		Scope:    farmScope,
		Tick:     2,
		Received: at(66),
		Position: world.Vec{X: start.X + wantDx - 2.0, Y: start.Y},
		Facing:   protocol.DirectionUpRight,
		Moving:   true,
		Boundary: Boundary{
			Verified:           true,
			AcceptedSeq:        1,
			EffectiveSeq:       1,
			EffectiveTick:      2,
			SentThrough:        1,
			EffectiveDirection: protocol.DirectionUpRight,
			Disposition:        Moved,
		},
	}
	beforeCorr, ok := p2.Sample(farmScope, at(66), wallTop)
	if !ok {
		t.Fatal("expected active sample before correction")
	}
	if !p2.Observe(farmScope, obsSlide, at(66), wallTop) {
		t.Fatal("failed to observe wall-slide correction")
	}
	p2.Advance(farmScope, at(66), Control{Allowed: true, Direction: protocol.DirectionUpRight}, wallTop)
	afterCorr, ok := p2.Sample(farmScope, at(66), wallTop)
	if !ok {
		t.Fatal("expected active sample after correction")
	}
	if world.Dist2(beforeCorr.Position, afterCorr.Position) > 0.01 {
		t.Fatalf("2D wall-slide correction snapped instead of smoothing: before=%v after=%v", beforeCorr.Position, afterCorr.Position)
	}
}
