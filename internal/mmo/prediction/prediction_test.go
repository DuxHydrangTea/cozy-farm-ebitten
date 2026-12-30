package prediction

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

var t0 = time.Unix(1000, 0)
var start = world.Vec{X: 100, Y: 100}
var farmScope = Scope{Epoch: 1, Generation: 2, Geometry: 3, Revision: 4, Mode: Farm}

func open(a, b world.Vec) bool { return axis(a, b) && finite(a) && finite(b) }
func idle(scope Scope, tick, ack, limit uint64, pos world.Vec, now time.Time) Observation {
	return Observation{Scope: scope, Tick: tick, Received: now, Position: pos, Facing: protocol.DirectionDown, Boundary: Boundary{Verified: true, AcceptedSeq: ack, EffectiveSeq: ack, EffectiveTick: tick, SentThrough: limit, EffectiveDirection: protocol.DirectionStop, Disposition: Idle}}
}
func moved(scope Scope, tick, ack, effective, limit uint64, d protocol.Direction, pos world.Vec, now time.Time) Observation {
	o := idle(scope, tick, ack, limit, pos, now)
	o.Moving = true
	o.Facing = protocol.FacingDirection(d)
	o.Boundary.EffectiveSeq = effective
	o.Boundary.EffectiveDirection = d
	o.Boundary.Disposition = Moved
	return o
}
func neutral() Control {
	return Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}
}
func held(d protocol.Direction) Control { return Control{Allowed: true, Direction: d} }
func seed(t *testing.T, s Scope, pos world.Vec, sw Sweep) *Predictor {
	t.Helper()
	p := &Predictor{}
	if !p.Observe(s, idle(s, 10, 0, 0, pos, t0), t0, sw) {
		t.Fatal("initial anchor rejected")
	}
	if !p.Status().NeedsNeutral {
		t.Fatal("initial pose bypassed neutral latch")
	}
	p.Advance(s, t0, neutral(), sw)
	if p.Status().NeedsNeutral {
		t.Fatal("physical neutral not recognized")
	}
	return p
}
func sample(t *testing.T, p *Predictor, s Scope, now time.Time, sw Sweep) Visual {
	t.Helper()
	v, ok := p.Sample(s, now, sw)
	if !ok {
		t.Fatalf("prediction unexpectedly inactive: %+v", p.Status())
	}
	return v
}
func inactive(t *testing.T, p *Predictor, s Scope, now time.Time, sw Sweep) {
	t.Helper()
	if v, ok := p.Sample(s, now, sw); ok {
		t.Fatalf("unexpected active prediction %+v, %+v", v, p.Status())
	}
}
func eq(t *testing.T, a, b world.Vec) {
	t.Helper()
	if world.Dist2(a, b) > 1e-12 {
		t.Fatalf("position %v want %v", a, b)
	}
}
func at(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
func bind(t *testing.T, p *Predictor, s Scope, i Intent, seq uint64) {
	t.Helper()
	if !p.RecordSent(Sent{s, i.ID, seq, i.Direction}) {
		t.Fatalf("actual send binding rejected id=%d seq=%d", i.ID, seq)
	}
}

func TestImmediateEdgeAnd20HzInterpolate(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	if i.ID == 0 || i.Direction != protocol.DirectionRight {
		t.Fatal(i)
	}
	eq(t, sample(t, p, farmScope, t0, open).Position, start)
	v := sample(t, p, farmScope, at(17), open)
	eq(t, v.Position, start.Add(world.Vec{X: StepPixels * 17 / 50}))
	if !v.Moving || v.Facing != i.Direction {
		t.Fatalf("visual facing/moving %+v", v)
	}
	// Draw is read-only. No sends, no history/tick advances at display rate.
	before := p.Status()
	for ms := 17; ms < 50; ms++ {
		sample(t, p, farmScope, at(ms), open)
	}
	if p.Status() != before {
		t.Fatal("draw mutated state")
	}
	p.Advance(farmScope, at(50), held(i.Direction), open)
	eq(t, sample(t, p, farmScope, at(50), open).Position, start.Add(world.Vec{X: StepPixels}))
	if p.Status().PendingSteps != 1 || p.Status().UsedSteps != 2 || p.Status().LastCompletedStep != 1 {
		t.Fatalf("%+v", p.Status())
	}
	eq(t, sample(t, p, farmScope, at(75), open).Position, start.Add(world.Vec{X: 1.5 * StepPixels}))
}

func TestPendingReplayThenEffectiveAckDoesNotCountTicks(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1000)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	bind(t, p, farmScope, i, 1001)
	bind(t, p, farmScope, i, 1002) // keepalives, not steps
	if p.RecordSent(Sent{farmScope, i.ID, 1001, i.Direction}) {
		t.Fatal("stale keepalive accepted")
	}
	if !p.Observe(farmScope, idle(farmScope, 12, 0, 1002, start, at(100)), at(100), open) {
		t.Fatal("unaccepted anchor")
	}
	eq(t, sample(t, p, farmScope, at(100), open).Position, start.Add(world.Vec{X: 2 * StepPixels}))
	if p.Status().PendingSteps != 2 || p.Status().UsedSteps != 2 {
		t.Fatal("pending replay count", p.Status())
	}
	// Repeat with a newer unaccepted anchor: replay from the new anchor,
	// never add the same history to a previously predicted position.
	if !p.Observe(farmScope, idle(farmScope, 13, 0, 1002, start, at(110)), at(110), open) {
		t.Fatal("repeat anchor")
	}
	eq(t, sample(t, p, farmScope, at(110), open).Position, start.Add(world.Vec{X: 2 * StepPixels}))
	// Peer acknowledged 1002, but sampled only the latest held direction at
	// this tick. Correct to authoritative position; do NOT replay 1002, 3,
	// or the two ambiguous old visual steps as a server movement count.
	anchor := start.Add(world.Vec{X: StepPixels})
	if !p.Observe(farmScope, moved(farmScope, 14, 1002, 1002, 1002, i.Direction, anchor, at(120)), at(120), open) {
		t.Fatal("effective anchor")
	}
	if p.Status().PendingSteps != 0 || p.Status().UsedSteps != 0 || p.sim != anchor {
		t.Fatalf("old history replayed on ack: %+v", p.Status())
	}
	eq(t, sample(t, p, farmScope, at(120), open).Position, start.Add(world.Vec{X: 2 * StepPixels})) // small correction continuous
	p.Advance(farmScope, at(120), held(i.Direction), open)
	p.Advance(farmScope, at(170), held(i.Direction), open)
	p.Advance(farmScope, at(220), held(i.Direction), open)
	eq(t, sample(t, p, farmScope, at(220), open).Position, anchor.Add(world.Vec{X: 2 * StepPixels}))
}

func TestExactOptionalCoverageOnlyDropsProvenPrefix(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionDown), open)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	p.Advance(farmScope, at(100), held(i.Direction), open)
	// Adapter-proven exact local coverage: first interval represented, second
	// still pending although same edge accepted. Third leg is partial (0%)
	// and MUST NOT be replayed as a whole step.
	o := moved(farmScope, 12, 1, 1, 1, i.Direction, start.Add(world.Vec{Y: StepPixels}), at(110))
	o.Boundary.Coverage = Coverage{Known: true, Through: 1}
	if !p.Observe(farmScope, o, at(110), open) {
		t.Fatal("proof rejected")
	}
	if p.Status().PendingSteps != 1 || p.Status().UsedSteps != 1 || p.sim != start.Add(world.Vec{Y: 2 * StepPixels}) {
		t.Fatalf("wrong covered prefix: %+v %v", p.Status(), p.sim)
	}
	// A future or backwards coverage is not accepted, nor does it refresh.
	o.Tick = 13
	o.Boundary.EffectiveTick = 13
	o.Received = at(120)
	o.Boundary.Coverage.Through = 999
	if p.Observe(farmScope, o, at(120), open) {
		t.Fatal("future local coverage accepted")
	}
	o.Boundary.Coverage.Through = 0
	if p.Observe(farmScope, o, at(120), open) {
		t.Fatal("backwards proof accepted")
	}
	if p.Status().ServerTick != 12 {
		t.Fatal("invalid proof advanced tick")
	}
}

func TestNoReplayFromProvisionalOrAcceptedButUnsampled(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	// No proven transport binding: never assume this interval is pending.
	if !p.Observe(farmScope, idle(farmScope, 11, 0, 0, start, at(55)), at(55), open) {
		t.Fatal("anchor")
	}
	inactive(t, p, farmScope, at(55), open)
	bind(t, p, farmScope, i, 7)
	o := idle(farmScope, 12, 7, 7, start, at(70))
	o.Boundary.EffectiveSeq = 0
	if !p.Observe(farmScope, o, at(70), open) {
		t.Fatal("accepted but not sampled anchor")
	}
	p.Advance(farmScope, at(71), held(i.Direction), open)
	inactive(t, p, farmScope, at(71), open)
	if !p.Observe(farmScope, moved(farmScope, 13, 7, 7, 7, i.Direction, start.Add(world.Vec{X: StepPixels}), at(100)), at(100), open) {
		t.Fatal("effective anchor")
	}
	p.Advance(farmScope, at(100), held(i.Direction), open)
	eq(t, sample(t, p, farmScope, at(110), open).Position, start.Add(world.Vec{X: 1.2 * StepPixels}))
}

func TestLocalAndAuthoritativeBlockNoReplayAndReversal(t *testing.T) {
	wall := func(a, b world.Vec) bool { return open(a, b) && max(a.X, b.X) <= start.X+2 }
	p := seed(t, farmScope, start, wall)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), wall)
	eq(t, sample(t, p, farmScope, at(17), wall).Position, start) // no partial step against blocked endpoint
	if sample(t, p, farmScope, at(17), wall).Moving {
		t.Fatal("blocked motion animated")
	}
	bind(t, p, farmScope, i, 1)
	o := moved(farmScope, 11, 1, 1, 1, i.Direction, start, at(50))
	o.Moving = false
	o.Boundary.Disposition = Blocked
	if !p.Observe(farmScope, o, at(50), wall) {
		t.Fatal("blocked anchor")
	}
	p.Advance(farmScope, at(50), held(i.Direction), wall)
	inactive(t, p, farmScope, at(51), wall)
	j := p.Advance(farmScope, at(52), held(protocol.DirectionLeft), wall)
	if j.ID == i.ID {
		t.Fatal("direction change same intent")
	}
	eq(t, sample(t, p, farmScope, at(69), wall).Position, start.Add(world.Vec{X: -StepPixels * 17 / 50}))
	// Old sent events cannot be rebound to a newer intent.
	if p.RecordSent(Sent{farmScope, i.ID, 2, i.Direction}) {
		t.Fatal("stale direction rebound")
	}
}

func TestRapidReversalPartialHistoryRetiredAndBounded(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	before := sample(t, p, farmScope, at(16), open).Position
	j := p.Advance(farmScope, at(16), held(protocol.DirectionLeft), open)
	if i.ID == j.ID || p.Status().PendingSteps != 0 || p.Status().UsedSteps != 2 {
		t.Fatal("superseded partial leg not retired", p.Status())
	}
	eq(t, sample(t, p, farmScope, at(16), open).Position, before)
	eq(t, sample(t, p, farmScope, at(32), open).Position, start)
	for n := 0; n < 10; n++ {
		d := protocol.DirectionRight
		if n%2 == 1 {
			d = protocol.DirectionLeft
		}
		p.Advance(farmScope, at(33+n), held(d), open)
		if p.Status().UsedSteps > MaxSteps || p.Status().PendingSteps > MaxSteps {
			t.Fatal("unbounded edge spam")
		}
	}
	inactive(t, p, farmScope, at(44), open)
	if !p.Status().NeedsNeutral || !p.Status().NeedsFresh {
		t.Fatal("exhausted budget not interrupted")
	}
}

func TestBusyLegacyTimeoutAndPhysicalNeutralLatch(t *testing.T) {
	for _, disp := range []Disposition{Busy, TimedOut, Skipped, Suspended, Unknown} {
		t.Run(fmt.Sprint(disp), func(t *testing.T) {
			p := seed(t, farmScope, start, open)
			i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
			bind(t, p, farmScope, i, 99)
			p.Advance(farmScope, at(50), held(i.Direction), open)
			o := idle(farmScope, 11, 99, 99, start, at(60))
			o.Boundary.Disposition = disp
			if !p.Observe(farmScope, o, at(60), open) {
				t.Fatal("busy sample")
			}
			inactive(t, p, farmScope, at(60), open)
			if p.Status().PendingSteps != 0 || !p.Status().NeedsNeutral || !p.Status().NeedsFresh {
				t.Fatal("busy history/latch", p.Status())
			}
			if !p.Observe(farmScope, idle(farmScope, 12, 99, 99, start, at(80)), at(80), open) {
				t.Fatal("fresh recovery")
			}
			p.Advance(farmScope, at(80), Control{Allowed: true, Direction: protocol.DirectionStop}, open) // synthetic stop isn't neutral
			p.Advance(farmScope, at(81), held(i.Direction), open)
			inactive(t, p, farmScope, at(82), open)
			if !p.Status().NeedsNeutral {
				t.Fatal("synthetic Stop released latch")
			}
			p.Advance(farmScope, at(90), neutral(), open)
			p.Advance(farmScope, at(91), held(i.Direction), open)
			inactive(t, p, farmScope, at(92), open) // synthetic stop also demands a fresh pose
			p.Advance(farmScope, at(95), neutral(), open)
			if !p.Observe(farmScope, idle(farmScope, 13, 99, 99, start, at(100)), at(100), open) {
				t.Fatal("fresh")
			}
			p.Advance(farmScope, at(100), held(i.Direction), open)
			if !sample(t, p, farmScope, at(117), open).Moving {
				t.Fatal("real neutral never recovered")
			}
		})
	}
	p := &Predictor{}
	o := idle(farmScope, 1, 0, 0, start, t0)
	o.Boundary = Boundary{}
	if !p.Observe(farmScope, o, t0, open) {
		t.Fatal("legacy anchor rejected")
	}
	p.Advance(farmScope, t0, neutral(), open)
	p.Advance(farmScope, t0, held(protocol.DirectionUp), open)
	inactive(t, p, farmScope, at(17), open)
}

func TestStaleForeignMalformedAndRevisionScope(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	base := moved(farmScope, 11, 1, 1, 1, i.Direction, start.Add(world.Vec{X: StepPixels}), at(60))
	if !p.Observe(farmScope, base, at(60), open) {
		t.Fatal("anchor")
	}
	for j, f := range []func(*Observation){
		func(o *Observation) { o.Tick = 11 }, func(o *Observation) { o.Tick = 9 }, func(o *Observation) { o.Scope.Generation-- }, func(o *Observation) { o.Scope.Revision-- }, func(o *Observation) { o.Received = at(59) }, func(o *Observation) { o.Received = at(100) }, func(o *Observation) { o.Position.X = math.NaN() }, func(o *Observation) { o.Boundary.AcceptedSeq = 2 }, func(o *Observation) { o.Boundary.EffectiveSeq = 2 }, func(o *Observation) { o.Boundary.EffectiveTick++ }, func(o *Observation) { o.Boundary.EffectiveDirection = protocol.DirectionStop }, func(o *Observation) { o.Boundary.AcceptedSeq = 0; o.Boundary.EffectiveSeq = 0 },
	} {
		o := base
		o.Tick = 12
		o.Boundary.EffectiveTick = 12
		o.Received = at(70)
		f(&o)
		if p.Observe(farmScope, o, at(75), open) {
			t.Fatalf("malformed observation %d accepted", j)
		}
	}
	if p.Status().ServerTick != 11 || !p.anchor.Received.Equal(at(60)) {
		t.Fatal("reordered frame refreshed anchor")
	}
	// Switch active scope: old socket's delayed observations cannot replace
	// new geometry or release the new mode/session's physical neutral latch.
	next := farmScope
	next.Revision++
	p.Advance(next, at(80), held(i.Direction), open)
	inactive(t, p, next, at(80), open)
	if p.Observe(next, base, at(80), open) {
		t.Fatal("foreign revision accepted")
	}
	if !p.Observe(next, idle(next, 20, 0, 0, start, at(85)), at(85), open) {
		t.Fatal("new scope anchor")
	}
	p.Advance(next, at(86), held(i.Direction), open)
	inactive(t, p, next, at(87), open)
	p.Advance(next, at(90), neutral(), open)
	p.Advance(next, at(91), held(i.Direction), open)
	sample(t, p, next, at(100), open)
	// Town/other account/connection epoch uses entirely new scope, even if
	// the numerical server tick/generation happen to repeat.
	city := Scope{Epoch: next.Epoch + 1, Generation: next.Generation, Geometry: next.Geometry + 1, Mode: Town, Channel: "c2"}
	if !p.Observe(city, idle(city, 1, 0, 0, start, at(110)), at(110), open) {
		t.Fatal("new town anchor")
	}
	inactive(t, p, city, at(111), open)
	if p.RecordSent(Sent{next, i.ID, 22, i.Direction}) {
		t.Fatal("old binding crossed epoch")
	}
}

func TestUnsafeCorrectionSnapsAndFocusLossStopsImmediately(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	// Authoritative displacement beyond small correction: no interpolation
	// through a diagonal/teleport.
	target := world.Vec{X: 80, Y: 120}
	if !p.Observe(farmScope, moved(farmScope, 11, 1, 1, 1, i.Direction, target, at(60)), at(60), open) {
		t.Fatal("teleport anchor")
	}
	eq(t, sample(t, p, farmScope, at(60), open).Position, target)
	p.Advance(farmScope, at(60), held(i.Direction), open)
	sample(t, p, farmScope, at(70), open)
	p.Advance(farmScope, at(71), Control{Allowed: false, Direction: protocol.DirectionStop}, open)
	inactive(t, p, farmScope, at(71), open)
	if p.Status().PendingSteps != 0 || !p.Status().NeedsNeutral {
		t.Fatal("focus loss not immediate")
	}
}

func TestSyntheticObservationDelaysNotNetworkRTT(t *testing.T) {
	for _, delay := range []int{0, 50, 100, 200, 400} {
		t.Run(fmt.Sprintf("delay_%dms", delay), func(t *testing.T) {
			p := seed(t, farmScope, start, open)
			i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
			bind(t, p, farmScope, i, 1)
			first := sample(t, p, farmScope, at(16), open)
			if first.Position.X <= start.X || first.Position.X-start.X > StepPixels {
				t.Fatalf("no immediate bounded motion: %+v", first)
			}
			for ms := 16; ms < delay; ms += 16 {
				p.Advance(farmScope, at(ms), held(i.Direction), open)
				if v, ok := p.Sample(farmScope, at(ms), open); ok && world.Dist2(v.Position, start) > MaxAheadPixels*MaxAheadPixels+1e-8 {
					t.Fatal("horizon exceeded", v)
				}
			}
			// One authoritative effective step arrives at an artificially chosen
			// local delay. RTT is NOT being measured or converted to step count.
			o := moved(farmScope, 11, 1, 1, 1, i.Direction, start.Add(world.Vec{X: StepPixels}), at(delay))
			if !p.Observe(farmScope, o, at(delay), open) {
				t.Fatal("delayed observation rejected")
			}
			if delay >= 400 {
				inactive(t, p, farmScope, at(delay), open)
				if !p.Status().NeedsNeutral {
					t.Fatal("loss horizon resumption without neutral")
				}
			} else {
				v := sample(t, p, farmScope, at(delay), open)
				if world.Dist2(v.Position, o.Position) > MaxCorrectionPixels*MaxCorrectionPixels+1e-8 {
					t.Fatal("correction distance exceeded")
				}
			}
		})
	}
}

func TestNoMissedTickBurstAndReadOnlyGeometry(t *testing.T) {
	p := seed(t, farmScope, start, open)
	p.Advance(farmScope, t0, held(protocol.DirectionDown), open)
	p.Advance(farmScope, at(149), held(protocol.DirectionDown), open)
	inactive(t, p, farmScope, at(149), open)
	if p.Status().LocalStep != 1 {
		t.Fatal("catch-up burst")
	}
	for _, rate := range []struct {
		pixels float64
		tick   time.Duration
	}{{farmservice.MovementStepPixels, time.Second / farmservice.MovementTickHz}, {town.StepPixels, time.Second / town.TickHz}} {
		if StepPixels != rate.pixels || StepDuration != rate.tick {
			t.Fatal("server step constants drifted", rate)
		}
	}
	s := r.New()
	before, _ := json.Marshal(s)
	for _, spec := range []struct {
		s   Scope
		pos world.Vec
		sw  Sweep
	}{{farmScope, s.Player, s.FarmSweepClear}, {Scope{Epoch: 2, Generation: 1, Geometry: 1, Mode: Town, Channel: "room"}, town.RiverNavigator{}.Spawn(), r.TownSweepClear}} {
		var d protocol.Direction
		for _, x := range []protocol.Direction{protocol.DirectionDown, protocol.DirectionUp, protocol.DirectionLeft, protocol.DirectionRight} {
			if spec.sw(spec.pos, spec.pos.Add(offset(x))) {
				d = x
				break
			}
		}
		if !cardinal(d) {
			t.Fatal("no clear actual River step")
		}
		p := seed(t, spec.s, spec.pos, spec.sw)
		p.Advance(spec.s, t0, held(d), spec.sw)
		p.Advance(spec.s, at(50), held(d), spec.sw)
		eq(t, sample(t, p, spec.s, at(50), spec.sw).Position, spec.pos.Add(offset(d)))
	}
	after, _ := json.Marshal(s)
	if string(before) != string(after) {
		t.Fatal("predictor changed snapshot geometry")
	}
}

func TestUnsafeSameAxisCorrectionDoesNotCrossWall(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	// Anchor shifts to opposite side of a wall. A stale visual position
	// might be independently walkable, but connecting it is not. Geometry
	// should normally change scope; this is the defensive same-scope oracle.
	wall := func(a, b world.Vec) bool { return open(a, b) && (a.X > 104 && b.X > 104 || a.X < 104 && b.X < 104) }
	if !p.Observe(farmScope, moved(farmScope, 11, 1, 1, 1, i.Direction, start, at(60)), at(60), wall) {
		t.Fatal("anchor")
	}
	eq(t, sample(t, p, farmScope, at(60), wall).Position, start)
	p.Advance(farmScope, at(60), held(i.Direction), wall)
	eq(t, sample(t, p, farmScope, at(77), wall).Position, start)
}

func TestMalformedNewerCurrentScopeStopsOldPrediction(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	// An impossible new tick must not renew authority nor leave old motion
	// extrapolating. Duplicate/foreign frames are separate no-op cases.
	bad := moved(farmScope, 11, 2, 2, 1, i.Direction, start, at(50))
	if p.Observe(farmScope, bad, at(50), open) {
		t.Fatal("future ack")
	}
	inactive(t, p, farmScope, at(50), open)
	if p.Status().ServerTick != 10 || !p.Status().NeedsNeutral || !p.Status().NeedsFresh {
		t.Fatal("malformed current frame did not fail closed")
	}
}

func TestContinuousHeldNoUnboundedHistory(t *testing.T) {
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	var nextSeq uint64 = 1
	for frame := 1; frame <= 1200; frame++ {
		now := t0.Add(time.Duration(frame) * time.Second / 60)
		if frame%6 == 0 {
			if frame%30 == 0 {
				nextSeq++
				bind(t, p, farmScope, i, nextSeq)
			}
			// Synthetic exact server movement at 20 Hz. Snapshot sequence
			// and keepalive seq are unrelated to movement count.
			tick := uint64(10 + frame/3)
			anchor := start.Add(world.Vec{X: float64(frame/3) * StepPixels})
			if !p.Observe(farmScope, moved(farmScope, tick, nextSeq, nextSeq, nextSeq, i.Direction, anchor, now), now, open) {
				t.Fatalf("frame %d observation rejected", frame)
			}
		}
		cur := p.Advance(farmScope, now, held(i.Direction), open)
		if cur.ID != i.ID {
			t.Fatalf("held keepalive changed intent at %d: %+v", frame, cur)
		}
		v := sample(t, p, farmScope, now, open)
		if !p.bounded(v.Position) || p.Status().PendingSteps > MaxSteps || p.Status().UsedSteps > MaxSteps {
			t.Fatal("unbounded continuous movement")
		}
	}
}

func TestAcceptedAndSampledStopCannotReplayHeldMovement(t *testing.T) {
	for _, proof := range []bool{false, true} {
		t.Run(fmt.Sprintf("coverage_%v", proof), func(t *testing.T) {
			p := seed(t, farmScope, start, open)
			i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
			bind(t, p, farmScope, i, 77)
			p.Advance(farmScope, at(50), held(i.Direction), open)
			// This particular accepted sequence is already effective, but the
			// server explicitly stopped instead of moving the held direction.
			// Even caller-proven pending local intervals do not hide that stop.
			o := idle(farmScope, 11, 77, 77, start, at(60))
			o.Boundary.Coverage = Coverage{Known: proof, Through: 0}
			if !p.Observe(farmScope, o, at(60), open) {
				t.Fatal("stopped anchor")
			}
			inactive(t, p, farmScope, at(60), open)
			if p.Status().PendingSteps != 0 || p.Status().UsedSteps != 0 {
				t.Fatal("stopped anchor retained motion")
			}
			bind(t, p, farmScope, i, 78) // keepalive cannot move while stopped proof persists
			p.Advance(farmScope, at(61), held(i.Direction), open)
			inactive(t, p, farmScope, at(62), open)
			if !p.Observe(farmScope, moved(farmScope, 12, 78, 78, 78, i.Direction, start.Add(world.Vec{X: StepPixels}), at(100)), at(100), open) {
				t.Fatal("later actual effective move")
			}
			p.Advance(farmScope, at(100), held(i.Direction), open)
			if !sample(t, p, farmScope, at(117), open).Moving {
				t.Fatal("valid later proof not resumed")
			}
		})
	}
}
