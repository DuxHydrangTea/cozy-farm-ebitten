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

func TestMMODiagonalKeyboardDirectionsAndNeutral(t *testing.T) {
	// Bits: W, S, A, D. Arrow aliases are OR'd at the same physical read.
	want := [...]protocol.Direction{
		protocol.DirectionStop, protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionStop,
		protocol.DirectionLeft, protocol.DirectionUpLeft, protocol.DirectionDownLeft, protocol.DirectionLeft,
		protocol.DirectionRight, protocol.DirectionUpRight, protocol.DirectionDownRight, protocol.DirectionRight,
		protocol.DirectionStop, protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionStop,
	}
	for mask, direction := range want {
		keys := mmoMovementKeys{mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0}
		if got := keys.direction(); got != direction || keys.neutral() != (mask == 0) {
			t.Fatalf("mask=%04b direction=%q want=%q neutral=%t", mask, got, direction, keys.neutral())
		}
	}
	// A cancelled axis does not impersonate genuine neutral on modal exit.
	neutral := true
	cancelled := mmoMovementKeys{up: true, down: true}
	if got := townInputEdgePhysical(cancelled.direction(), cancelled.neutral(), true, false, &neutral); got != protocol.DirectionStop || !neutral {
		t.Fatal("opposing keys released physical-neutral latch")
	}
	if got := townInputEdgePhysical(protocol.DirectionDownRight, false, true, false, &neutral); got != protocol.DirectionStop || !neutral {
		t.Fatal("still held movement should remain blocked")
	}
	if got := townInputEdgePhysical(protocol.DirectionStop, true, true, false, &neutral); got != protocol.DirectionStop || neutral {
		t.Fatal("all released keys should release latch")
	}
	if got := townInputEdgePhysical(protocol.DirectionDownRight, false, true, false, &neutral); got != protocol.DirectionDownRight {
		t.Fatal("fresh diagonal input not admitted")
	}
}

func TestMMODiagonalSoftProjectionAndStop(t *testing.T) {
	dir := protocol.DirectionDownRight
	facing := protocol.DirectionDown
	start := world.Vec{X: 100, Y: 100}
	dx, dy := protocol.DirectionVector(dir)
	step := world.Vec{X: dx * prediction.StepPixels, Y: dy * prediction.StepPixels}
	forward := start.Add(step)
	sweep := func(a, b world.Vec) bool { return softAligned(dir, a, b) }
	if !softAuthorityEdge(dir, start, forward, 1, 2, sweep) ||
		softAuthorityEdge(dir, forward, start, 1, 2, sweep) ||
		softAuthorityEdge(dir, start, forward.Add(step), 1, 2, sweep) ||
		softAuthorityEdge(dir, start, forward.Add(world.Vec{X: .1}), 1, 2, sweep) {
		t.Fatal("diagonal edge proof did not enforce axis, forward direction and step budget")
	}
	at := time.Unix(100, 0)
	var h mmoSoftPresentation
	h.begin(dir)
	last := prediction.Visual{Position: start.Add(step.Scale(.8)), Facing: facing, Moving: true}
	if _, ok := h.sample(at, last, true, sweep); !ok {
		t.Fatal("missing initial visual")
	}
	h.begin(dir)
	if !h.proveMotion(start, start, 1, 1, sweep) || !h.prepare(at.Add(16*time.Millisecond), start, start, at, true, sweep) {
		t.Fatal("diagonal facing rejected exact same-axis hold")
	}
	if held, ok := h.sample(at.Add(16*time.Millisecond), prediction.Visual{}, false, sweep); !ok || held.Position != last.Position || held.Moving || held.Facing != facing {
		t.Fatal("diagonal hold must retain cardinal facing and exact previous feet", held, ok)
	}
	h.begin(protocol.DirectionDownLeft)
	if h.have || h.ready || h.dir != protocol.DirectionDownLeft {
		t.Fatal("diagonal change sharing sprite facing did not clear old proof")
	}
	var stop mmoFarmStopPresentation
	now := at.Add(32 * time.Millisecond)
	stop.begin(last, dir, at.Add(16*time.Millisecond), now, start, 1, at, dir, sweep)
	if !stop.ready {
		t.Fatal("diagonal Stop failed despite valid cardinal facing and 8-way intent")
	}
	if held, ok := stop.sample(now, sweep); !ok || held.Position != last.Position || held.Facing != facing || held.Moving {
		t.Fatal("diagonal release moved or exposed diagonal sprite row", held, ok)
	}
	stop.advance(now.Add(32*time.Millisecond), forward, 2, now.Add(32*time.Millisecond), protocol.DirectionStop, sweep)
	if settled, ok := stop.sample(now.Add(64*time.Millisecond), sweep); !ok || settled.Position != forward || settled.Moving || settled.Facing != facing {
		t.Fatal("diagonal Stop did not settle to exact authority", settled, ok)
	}
}

func TestMMODiagonalFarmPredictionVisual(t *testing.T) {
	c, _, at := farmPredictionTestContext(t)
	dir := protocol.DirectionDownRight
	dx, dy := protocol.DirectionVector(dir)
	delta := world.Vec{X: dx * 20, Y: dy * 20}
	var pos world.Vec
	for row := 38; row < 80 && pos == (world.Vec{}); row++ {
		for col := 62; col < 120; col++ {
			p := r.At(row, col).Center()
			if c.state.FarmSweepClear(p, p.Add(delta)) {
				pos = p
				break
			}
		}
	}
	if pos == (world.Vec{}) {
		t.Fatal("missing real diagonal farm path")
	}
	a := &mmoFarmPrediction{}
	anchor := farmPredictionTestFrame(c, pos, 100, 0, 0, protocol.DirectionStop, protocol.MovementReady, at)
	farmPredictionTestAdvance(a, c, anchor, 1, at, protocol.DirectionStop, true, true)
	edgeAt := at.Add(time.Millisecond)
	binding := farmPredictionTestAdvance(a, c, anchor, 2, edgeAt, dir, true, false)
	if binding.epoch == 0 || binding.intent == 0 {
		t.Fatal("diagonal physical edge unbound")
	}
	visual, ok := a.sample(c, 2, edgeAt.Add(16*time.Millisecond), true)
	d := visual.Position.Sub(pos)
	if !ok || !visual.Moving || visual.Facing != protocol.DirectionDown || d.X <= 0 || d.Y <= 0 ||
		math.Abs(d.X-d.Y) > 1e-6 || math.Hypot(d.X, d.Y) > prediction.StepPixels+1e-6 {
		t.Fatalf("diagonal local visual invalid: %+v, ok=%t, delta=%+v", visual, ok, d)
	}
	// An immediate diagonal Stop before ACK is presentation-only and
	// does not invent another motion step or expose a diagonal facing.
	stopAt := edgeAt.Add(17 * time.Millisecond)
	farmPredictionTestAdvance(a, c, anchor, 3, stopAt, protocol.DirectionStop, true, true)
	v, ok := a.sample(c, 3, stopAt, true)
	if !ok || v.Moving || v.Facing != protocol.DirectionDown || a.core.Status().Active || world.Dist2(v.Position, pos) > world.Dist2(visual.Position, pos)+1e-6 {
		t.Fatalf("unsafe diagonal stop: %+v, ok=%t", v, ok)
	}
}

func TestMMODiagonalDisplayHandoff(t *testing.T) {
	at := time.Unix(100, 0)
	d := protocol.DirectionDownRight
	facing := protocol.DirectionDown
	x, y := protocol.DirectionVector(d)
	step := world.Vec{X: x * prediction.StepPixels, Y: y * prediction.StepPixels}
	start := world.Vec{X: 100, Y: 100}
	auth := start.Add(step.Scale(2))
	position := start.Add(step)
	pair := func(tick uint64, pos world.Vec, direction protocol.Direction, when time.Time) client.FarmPredictionObservation {
		p := displayTestPair(tick, pos.X, when)
		p.Pose.Y, p.Pose.Facing = pos.Y, facing
		p.Self.EffectiveDirection = direction
		return p
	}
	prev := pair(100, start, d, at)
	next := pair(102, auth, d, at.Add(100*time.Millisecond))
	scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
	last := prediction.Visual{Position: position, Facing: facing, Moving: true}
	legacy := prediction.Visual{Position: start, Facing: facing, Moving: true}
	var m mmoMovementUI
	var h mmoFarmDisplayHandoff
	sweep := func(a, b world.Vec) bool { return softAligned(d, a, b) }
	h.apply(&m, scope, prev, last, true, at.Add(90*time.Millisecond), sweep)
	if got := h.apply(&m, scope, next, legacy, false, at.Add(107*time.Millisecond), sweep); got.Position != position || got.Facing != facing || m.to != auth {
		t.Fatal("healthy diagonal fallback did not preserve already-surpassed feet", got)
	}
	h.reset()
	m = mmoMovementUI{}
	h.apply(&m, scope, prev, last, true, at.Add(90*time.Millisecond), sweep)
	next.Self.EffectiveDirection = protocol.DirectionDownLeft // same sprite row but different movement direction
	if got := h.apply(&m, scope, next, legacy, false, at.Add(107*time.Millisecond), sweep); got != legacy || !m.at.IsZero() {
		t.Fatal("distinct diagonal direction reused stale handoff", got)
	}
}

func TestMMODiagonalTownPredictionVisual(t *testing.T) {
	p := predictionTownAdapter()
	dir := protocol.DirectionUpRight
	x, y := protocol.DirectionVector(dir)
	delta := world.Vec{X: x * 20, Y: y * 20}
	cols, rows := r.TownDimensions()
	var pos world.Vec
	for row := 2; row < rows-2 && pos == (world.Vec{}); row++ {
		for col := 2; col < cols-2; col++ {
			candidate := r.At(row, col).Center()
			if r.TownSweepClear(candidate, candidate.Add(delta)) {
				pos = candidate
				break
			}
		}
	}
	if pos == (world.Vec{}) {
		t.Fatal("no real diagonal town path")
	}
	at := time.Unix(100, 0)
	f, obs := townPredictionPair(t, p, pos, 1, 100, at, protocol.DirectionStop, protocol.MovementReady, 0, 0, 100)
	p.advancePhysical(1, at, f, obs, true, protocol.DirectionStop, protocol.DirectionStop, true)
	now := at.Add(time.Millisecond)
	intent := p.advancePhysical(2, now, f, obs, true, dir, dir, false)
	v, ok := p.sample(2, now.Add(16*time.Millisecond), true)
	d := v.Position.Sub(pos)
	if intent.ID == 0 || intent.Direction != dir || !ok || !v.Moving || v.Facing != protocol.DirectionUp ||
		d.X <= 0 || d.Y >= 0 || math.Abs(d.X+d.Y) > 1e-6 || math.Hypot(d.X, d.Y) > prediction.StepPixels+1e-6 {
		t.Fatalf("town diagonal prediction invalid: %+v %+v %t", intent, v, ok)
	}
}
