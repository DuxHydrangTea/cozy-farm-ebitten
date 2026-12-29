//go:build !js

package desktop

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestLiuiMove01StrideWitness(t *testing.T) {
	p := predictionTownAdapter()
	// Choose sufficient straight terrain for two server steps and one local leg.
	cols, rows := r.TownDimensions()
	var a world.Vec
	found := false
	for row := 2; row < rows-2 && !found; row++ {
		for col := 2; col < cols-2; col++ {
			q := r.At(row, col).Center()
			if r.TownSweepClear(q, q.Add(world.Vec{X: 21})) {
				a = q
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no clear test corridor")
	}
	now := time.Unix(100, 0)
	f, o := townPredictionPair(t, p, a, 1, 100, now, protocol.DirectionStop, protocol.MovementReady, 0, 0, 100)
	p.advance(1, now, f, o, true, protocol.DirectionStop, protocol.DirectionStop)
	edgeAt := now.Add(time.Millisecond)
	edge := p.advance(2, edgeAt, f, o, true, protocol.DirectionRight, protocol.DirectionRight)
	if edge.ID == 0 {
		t.Fatal("missing edge")
	}
	// An authoritative snapshot two server ticks later can arrive while the
	// bounded visual leg is still partially complete (delivery jitter).
	at := edgeAt.Add(32 * time.Millisecond)
	b := a.Add(world.Vec{X: 10.5})
	next, obs := townPredictionPair(t, p, b, 2, 102, at, protocol.DirectionRight, protocol.MovementReady, 1, 1, 102)
	obs.Inputs.Count = 1
	obs.Inputs.Samples[0] = client.MovementInputSample{Seq: 1, BindingEpoch: p.scope.Epoch, IntentID: edge.ID, Direction: edge.Direction, SentAt: edgeAt, CompletedAt: edgeAt.Add(time.Millisecond)}
	p.advance(3, at, next, obs, true, protocol.DirectionRight, protocol.DirectionRight)
	// Select a legal existing stride phase. The exact production Draw formula
	// adds absolute distance from authoritative feet, rather than actual
	// observed visual displacement. This is independent of sprite assets.
	serverStride := 7.875
	lastX := -math.MaxFloat64
	lastPhase := math.MaxFloat64
	lastFixed := -math.MaxFloat64
	reversals := 0
	for i := 0; i <= 3; i++ {
		v, ok := p.sample(3, at.Add(time.Duration(i)*16*time.Millisecond), true)
		if !ok || !v.Moving {
			t.Fatalf("sample %d not active %+v %t", i, v, ok)
		}
		phase := math.Mod(serverStride+math.Sqrt(world.Dist2(b, v.Position)), 63)
		fixed := townPredictedStride(serverStride, b, v)
		t.Logf("sample %d visualX=%0.3f serverX=%0.3f old=%0.3f fixed=%0.3f", i, v.Position.X, b.X, phase, fixed)
		if i > 0 && v.Position.X > lastX && fixed < lastFixed {
			t.Fatal("fixed stride moved backwards")
		}
		lastFixed = fixed
		if i > 0 && v.Position.X > lastX && phase < lastPhase {
			reversals++
		}
		lastX, lastPhase = v.Position.X, phase
	}
	if reversals == 0 {
		t.Fatal("fixture did not reproduce backwards animation phase")
	}
	t.Logf("confirmed %d declining stride transitions while displayed feet moved forward", reversals)
}

func TestLiuiMove01SignedStrideDirections(t *testing.T) {
	a := world.Vec{X: 100, Y: 100}
	for _, tc := range []struct {
		d protocol.Direction
		v world.Vec
	}{
		{protocol.DirectionRight, world.Vec{X: 1}},
		{protocol.DirectionLeft, world.Vec{X: -1}},
		{protocol.DirectionUp, world.Vec{Y: -1}},
		{protocol.DirectionDown, world.Vec{Y: 1}},
	} {
		for _, off := range []float64{-5, 0, 5} {
			v := prediction.Visual{Position: a.Add(tc.v.Scale(off)), Facing: tc.d, Moving: true}
			if got := townPredictedStride(10, a, v); got != 10+off {
				t.Fatalf("%s offset %v got %v", tc.d, off, got)
			}
			// Advance the authoritative pose and stride, hold actual visual
			// feet fixed. There must be no extra animation step.
			if got := townPredictedStride(15, a.Add(tc.v.Scale(5)), v); got != 10+off {
				t.Fatalf("%s anchor rebased phase %v", tc.d, got)
			}
			if got := townPredictedStride(1, a, v); got != math.Mod(64+off, 63) {
				t.Fatalf("%s wrap phase %v", tc.d, got)
			}
		}
	}
}
