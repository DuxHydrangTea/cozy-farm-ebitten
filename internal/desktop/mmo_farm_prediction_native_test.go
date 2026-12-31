//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func farmPredictionTestContext(t *testing.T) (mmoFarmPredictionContext, world.Vec, time.Time) {
	t.Helper()
	s := r.New()
	// Use real collision geometry; no permissive fake sweep, map changes
	// or movement authority. Find a free cardinal corridor.
	var start world.Vec
	for row := 38; row < 80 && start == (world.Vec{}); row++ {
		for col := 62; col < 120; col++ {
			p := r.At(row, col).Center()
			if s.FarmSweepClear(p, p.Add(world.Vec{X: 32})) && s.FarmSweepClear(p, p.Add(world.Vec{X: -32})) {
				start = p
				break
			}
		}
	}
	if start == (world.Vec{}) {
		t.Fatal("missing walkable fixture")
	}
	owner := mmoCommandOwner{account: "qa-account", farm: "qa-farm"}
	c := mmoFarmPredictionContext{owner: owner, session: 3, socket: &client.FarmSocket{}, state: s, registry: rc.Active(), revision: 7,
		lease: client.CadenceLease{AccountID: owner.account, FarmID: owner.farm, Connection: 8, Generation: 9}}
	return c, start, time.Now()
}

func farmPredictionTestFrame(c mmoFarmPredictionContext, p world.Vec, tick, ack, sent uint64, d protocol.Direction, gate protocol.MovementGate, received time.Time) client.FarmPredictionObservation {
	facing := d
	if facing == protocol.DirectionStop {
		facing = protocol.DirectionDown
	}
	moving := gate == protocol.MovementReady && d != protocol.DirectionStop
	return client.FarmPredictionObservation{
		Pose: client.FarmPose{Type: "farm_pose", Generation: c.lease.Generation, Revision: c.revision, ServerTick: tick,
			AckSeq: ack, X: p.X, Y: p.Y, Facing: facing, Moving: moving},
		Self: protocol.MovementSelf{Generation: c.lease.Generation, AcceptedSeq: ack, ProcessedSeq: ack, ProcessedTick: tick,
			ActorStep: tick, EffectiveDirection: d, EffectiveSinceTick: tick, Gate: gate},
		Lease: c.lease, Received: received, SentThrough: sent,
	}
}

func farmPredictionTestAdvance(a *mmoFarmPrediction, c mmoFarmPredictionContext, wf client.FarmPredictionObservation, frame int, now time.Time, d protocol.Direction, allowed, neutral bool) mmoFarmBinding {
	return a.advance(c, wf.Pose, wf, true, frame, now, prediction.Control{Allowed: allowed, PhysicalNeutral: neutral, Direction: d})
}

func farmPredictionStart(t *testing.T) (*mmoFarmPrediction, mmoFarmPredictionContext, world.Vec, time.Time, client.FarmPredictionObservation, mmoFarmBinding) {
	t.Helper()
	c, pos, at := farmPredictionTestContext(t)
	a := &mmoFarmPrediction{}
	anchor := farmPredictionTestFrame(c, pos, 100, 0, 0, protocol.DirectionStop, protocol.MovementReady, at)
	if bind := farmPredictionTestAdvance(a, c, anchor, 1, at, protocol.DirectionStop, true, true); bind != (mmoFarmBinding{}) {
		t.Fatal("neutral should not bind movement", bind)
	}
	bind := farmPredictionTestAdvance(a, c, anchor, 2, at.Add(16*time.Millisecond), protocol.DirectionRight, true, false)
	if bind.epoch == 0 || bind.intent == 0 {
		t.Fatal("healthy physical edge lacks exact local binding", bind)
	}
	v, ok := a.sample(c, 2, at.Add(24*time.Millisecond), true)
	if !ok || !v.Moving || v.Facing != protocol.DirectionRight || v.Position.X <= pos.X || v.Position.Y != pos.Y {
		t.Fatalf("first Update+Draw displacement absent: %#v, %v", v, ok)
	}
	return a, c, pos, at, anchor, bind
}

func TestMMOFarmPredictionFirstVisualAndImmutableAuthority(t *testing.T) {
	a, c, pos, at, anchor, _ := farmPredictionStart(t)
	initial, _ := json.Marshal(c.state)
	status := a.core.Status()
	for _, n := range []time.Duration{25 * time.Millisecond, 48 * time.Millisecond, 63 * time.Millisecond} {
		v, ok := a.sample(c, 2, at.Add(n), true)
		if !ok || v.Position.X <= pos.X || world.Dist2(v.Position, pos) > prediction.MaxAheadPixels*prediction.MaxAheadPixels {
			t.Fatal("invalid bounded visual sample", v, ok)
		}
	}
	if a.core.Status() != status {
		t.Fatal("Draw advanced predictor")
	}
	if after, _ := json.Marshal(c.state); !bytes.Equal(initial, after) {
		t.Fatal("visual sample changed farm bytes")
	}
	// Prediction's local motion never replaces the immutable accepted
	// wire pose. Wrong frame (skipped Update), closed gate and wrong
	// geometry must suppress Sample without changing transport evidence.
	if _, ok := a.sample(c, 3, at.Add(60*time.Millisecond), true); ok {
		t.Fatal("Draw extrapolated across skipped Update")
	}
	if _, ok := a.sample(c, 2, at.Add(60*time.Millisecond), false); ok {
		t.Fatal("closed gate sampled visual")
	}
	c2 := c
	copy := *c.state
	c2.state = &copy
	if _, ok := a.sample(c2, 2, at.Add(60*time.Millisecond), true); ok {
		t.Fatal("foreign geometry sampled visual")
	}
	if anchor.Pose.Moving || anchor.Pose.X != pos.X || anchor.Pose.Y != pos.Y {
		t.Fatal("changed authoritative pose")
	}
}

func TestMMOFarmPredictionExactWriteBindingAndReplay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(*client.MovementInputSample)
		proven bool
	}{
		{"exact", func(*client.MovementInputSample) {}, true},
		{"unbound", func(w *client.MovementInputSample) { w.BindingEpoch, w.IntentID = 0, 0 }, false},
		{"old-epoch", func(w *client.MovementInputSample) { w.BindingEpoch++ }, false},
		{"old-same-direction-edge", func(w *client.MovementInputSample) { w.IntentID++ }, false},
		{"wrong-direction", func(w *client.MovementInputSample) { w.Direction = protocol.DirectionLeft }, false},
		{"in-flight-or-failed", func(w *client.MovementInputSample) { w.CompletedAt = time.Time{} }, false},
		{"ack-before-write-return", func(w *client.MovementInputSample) { w.CompletedAt = w.SentAt.Add(100 * time.Millisecond) }, false},
		{"after-frozen-sent-ceiling", func(w *client.MovementInputSample) { w.Seq = 2 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, c, pos, at, anchor, bind := farmPredictionStart(t)
			// Keep held movement for a completed 50ms planned leg before
			// the next anchor; no new send is fabricated by these updates.
			for i, ms := range []int{32, 48, 64, 80} {
				b := farmPredictionTestAdvance(a, c, anchor, i+3, at.Add(time.Duration(ms)*time.Millisecond), protocol.DirectionRight, true, false)
				if b != bind {
					t.Fatalf("same local edge changed ID: %#v, %#v", b, bind)
				}
			}
			// Actual server pose still stopped, accepted seq=0. The only
			// replayable interval is one tied to a completed exact write
			// above 0; do not treat ack or ActorStep as a displacement count.
			raw := farmPredictionTestFrame(c, pos, 102, 0, 1, protocol.DirectionStop, protocol.MovementReady, at.Add(95*time.Millisecond))
			w := client.MovementInputSample{Seq: 1, BindingEpoch: bind.epoch, IntentID: bind.intent, Direction: protocol.DirectionRight,
				SentAt: at.Add(19 * time.Millisecond), CompletedAt: at.Add(22 * time.Millisecond)}
			tc.edit(&w)
			raw.Inputs.Count = 1
			raw.Inputs.Samples[0] = w
			farmPredictionTestAdvance(a, c, raw, 7, at.Add(96*time.Millisecond), protocol.DirectionRight, true, false)
			v, ok := a.sample(c, 7, at.Add(99*time.Millisecond), true)
			if tc.proven {
				if !ok || a.core.Status().PendingSteps != 1 || v.Position.X <= pos.X {
					t.Fatal("exact pending write did not replay one unrepresented interval", v, ok, a.core.Status())
				}
			} else if ok || a.core.Status().PendingSteps != 0 {
				t.Fatal("unproven send replayed or predicted a matching boundary", v, ok, a.core.Status())
			}
		})
	}
}

func TestMMOFarmPredictionProcessedBoundaryRebasesWithoutAckReplay(t *testing.T) {
	a, c, pos, at, anchor, bind := farmPredictionStart(t)
	for i, ms := range []int{32, 48, 64, 80} {
		farmPredictionTestAdvance(a, c, anchor, i+3, at.Add(time.Duration(ms)*time.Millisecond), protocol.DirectionRight, true, false)
	}
	server := pos.Add(world.Vec{X: prediction.StepPixels})
	raw := farmPredictionTestFrame(c, server, 104, 1, 2, protocol.DirectionRight, protocol.MovementReady, at.Add(96*time.Millisecond))
	// EffectiveSince is NOT a step boundary; the processed tick is 104.
	raw.Self.EffectiveSinceTick = 103
	raw.Inputs.Count = 2
	for i := range 2 {
		raw.Inputs.Samples[i] = client.MovementInputSample{Seq: uint64(i + 1), BindingEpoch: bind.epoch, IntentID: bind.intent,
			Direction: protocol.DirectionRight, SentAt: at.Add(time.Duration(19+i*4) * time.Millisecond), CompletedAt: at.Add(time.Duration(21+i*4) * time.Millisecond)}
	}
	o, ok := mmoFarmObservation(a.scope, raw)
	if !ok || o.Boundary.EffectiveTick != 104 || o.Boundary.Coverage.Known || o.Boundary.SentThrough != 2 {
		t.Fatal("incorrect effective step boundary", o, ok)
	}
	farmPredictionTestAdvance(a, c, raw, 7, at.Add(97*time.Millisecond), protocol.DirectionRight, true, false)
	if a.core.Status().PendingSteps != 0 {
		t.Fatal("effectively sampled old interval replayed from ACK count", a.core.Status())
	}
	// The prediction envelope cannot replace the already accepted real
	// transport pose, even if everything else is valid.
	a.advance(c, anchor.Pose, raw, true, 8, at.Add(112*time.Millisecond),
		prediction.Control{Allowed: true, Direction: protocol.DirectionRight})
	if _, ok := a.sample(c, 8, at.Add(116*time.Millisecond), true); ok {
		t.Fatal("newer prediction envelope overrode real LatestPose")
	}
}

func TestMMOFarmPredictionNeutralBarrierAndScopeChanges(t *testing.T) {
	a, c, pos, at, anchor, first := farmPredictionStart(t)
	a.advance(c, anchor.Pose, anchor, true, 3, at.Add(32*time.Millisecond), prediction.Control{Allowed: false, Direction: protocol.DirectionStop})
	if _, ok := a.sample(c, 3, at.Add(34*time.Millisecond), true); ok {
		t.Fatal("modal synthetic Stop left prediction alive")
	}
	newAnchor := farmPredictionTestFrame(c, pos, 102, 0, 0, protocol.DirectionStop, protocol.MovementReady, at.Add(96*time.Millisecond))
	farmPredictionTestAdvance(a, c, newAnchor, 4, at.Add(97*time.Millisecond), protocol.DirectionRight, true, false)
	if _, ok := a.sample(c, 4, at.Add(99*time.Millisecond), true); ok {
		t.Fatal("held direction resumed without actual neutral")
	}
	farmPredictionTestAdvance(a, c, newAnchor, 5, at.Add(112*time.Millisecond), protocol.DirectionStop, true, true)
	second := farmPredictionTestAdvance(a, c, newAnchor, 6, at.Add(128*time.Millisecond), protocol.DirectionRight, true, false)
	if second.epoch != first.epoch || second.intent == 0 || second.intent == first.intent {
		t.Fatal("neutral rearm should use a new local edge", first, second)
	}
	if _, ok := a.sample(c, 6, at.Add(136*time.Millisecond), true); !ok {
		t.Fatal("fresh pose and neutral failed to rearm")
	}
	// Same local socket but replaced installed geometry: change binding
	// epoch, require new observation and neutral; old samples cannot alias.
	nextC := c
	replacement := *c.state
	nextC.state = &replacement
	farmPredictionTestAdvance(a, nextC, newAnchor, 7, at.Add(144*time.Millisecond), protocol.DirectionStop, true, true)
	if a.bindingEpoch == first.epoch {
		t.Fatal("scope change reused binding epoch")
	}
	if _, ok := a.sample(nextC, 7, at.Add(151*time.Millisecond), true); ok {
		t.Fatal("snapshot replacement reused old visual")
	}
	newest := farmPredictionTestFrame(nextC, pos, 104, 0, 0, protocol.DirectionStop, protocol.MovementReady, at.Add(196*time.Millisecond))
	farmPredictionTestAdvance(a, nextC, newest, 8, at.Add(197*time.Millisecond), protocol.DirectionStop, true, true)
	third := farmPredictionTestAdvance(a, nextC, newest, 9, at.Add(213*time.Millisecond), protocol.DirectionRight, true, false)
	if third.epoch != a.bindingEpoch || third.epoch == second.epoch {
		t.Fatal("replacement did not use new scope binding", third)
	}
	// A current active lease is independently chosen. An old wire packet
	// cannot pick the new connection/account/generation/revision.
	foreign := nextC
	foreign.lease.Generation++
	foreign.lease.Connection++
	foreign.socket = &client.FarmSocket{}
	farmPredictionTestAdvance(a, foreign, newest, 10, at.Add(229*time.Millisecond), protocol.DirectionRight, true, false)
	if _, ok := a.sample(foreign, 10, at.Add(231*time.Millisecond), true); ok {
		t.Fatal("old frame enabled new lease")
	}
	// New lease but old durable geometry revision also fails closed.
	foreign.revision++
	farmPredictionTestAdvance(a, foreign, newest, 11, at.Add(245*time.Millisecond), protocol.DirectionStop, true, true)
	if _, ok := a.sample(foreign, 11, at.Add(248*time.Millisecond), true); ok {
		t.Fatal("foreign revision enabled prediction")
	}
}

func TestMMOFarmPredictionBusyHorizonAndLegacyFallback(t *testing.T) {
	t.Run("busy", func(t *testing.T) {
		a, c, pos, at, _, _ := farmPredictionStart(t)
		busy := farmPredictionTestFrame(c, pos, 102, 1, 1, protocol.DirectionStop, protocol.MovementBusy, at.Add(93*time.Millisecond))
		farmPredictionTestAdvance(a, c, busy, 3, at.Add(94*time.Millisecond), protocol.DirectionRight, true, false)
		if _, ok := a.sample(c, 3, at.Add(98*time.Millisecond), true); ok || !a.core.Status().NeedsNeutral {
			t.Fatal("busy accepted seq activated local motion")
		}
	})
	t.Run("expired", func(t *testing.T) {
		a, c, _, at, anchor, _ := farmPredictionStart(t)
		if _, ok := a.sample(c, 2, at.Add(250*time.Millisecond), true); ok {
			t.Fatal("stale anchor expanded horizon")
		}
		farmPredictionTestAdvance(a, c, anchor, 3, at.Add(260*time.Millisecond), protocol.DirectionRight, true, false)
		if _, ok := a.sample(c, 3, at.Add(262*time.Millisecond), true); ok {
			t.Fatal("duplicate latest frame renewed freshness")
		}
	})
	t.Run("legacy and opening", func(t *testing.T) {
		a, c, pos, at, anchor, _ := farmPredictionStart(t)
		a.advance(c, anchor.Pose, client.FarmPredictionObservation{}, false, 3, at.Add(32*time.Millisecond),
			prediction.Control{Allowed: true, Direction: protocol.DirectionRight})
		if _, ok := a.sample(c, 3, at.Add(34*time.Millisecond), true); ok {
			t.Fatal("legacy capability continued prediction")
		}
		open := farmPredictionTestFrame(c, pos, 103, 0, 0, protocol.DirectionStop, protocol.MovementReady, at.Add(96*time.Millisecond))
		open.Self.ActorStep, open.Self.ProcessedTick, open.Self.EffectiveSinceTick = 0, 0, 0
		if _, ok := mmoFarmObservation(prediction.Scope{Epoch: 1, Generation: c.lease.Generation, Geometry: 1, Revision: c.revision, Mode: prediction.Farm}, open); ok {
			t.Fatal("opening frame synthesized processed idle")
		}
		farmPredictionTestAdvance(a, c, open, 4, at.Add(97*time.Millisecond), protocol.DirectionRight, true, false)
		if _, ok := a.sample(c, 4, at.Add(99*time.Millisecond), true); ok {
			t.Fatal("opening frame enabled movement")
		}
	})
}

func TestMMOFarmPredictionVisualGateAndActionAuthority(t *testing.T) {
	g, api, _ := makeMMOCommandQA(t)
	if g.farmPredictionEnabled || g.farmPredictionAllowed(true) {
		t.Fatal("farm visual prediction enabled without explicit opt-in")
	}
	g.farmPredictionEnabled = true
	if !g.farmPredictionAllowed(true) {
		t.Fatal("test fixture unexpectedly blocked")
	}
	if g.farmPredictionAllowed(false) {
		t.Fatal("unfocused prediction")
	}
	for _, toggle := range []func(bool){
		func(x bool) { g.inputFocusBlocked = x },
		func(x bool) { g.farmNeutral = x },
		func(x bool) { g.helpUI.open = x },
		func(x bool) { g.recovery.active = x },
		func(x bool) { g.journal.ui.open = x },
		func(x bool) { g.building.open = x },
		func(x bool) { g.shipping.open = x },
		func(x bool) { g.commands.busy = x },
		func(x bool) { g.movement.reading = x },
	} {
		toggle(true)
		if g.farmPredictionAllowed(true) {
			t.Fatal("modal/cadence/refresh blocker ignored")
		}
		toggle(false)
	}
	// Visual projection must restore actual state pointer and bytes, even
	// with a predicted position nearer an action target than the authority.
	g.movement.enabled, g.movement.hasPose = true, true
	p := g.preview.s
	actual := p.Player
	pos := actual.Add(world.Vec{X: 20})
	g.movement.pose = client.FarmPose{Generation: 9, Revision: 7, X: actual.X, Y: actual.Y, Facing: protocol.DirectionDown}
	before, _ := json.Marshal(p)
	g.withFarmProjection(pos, func() {
		if g.preview.s != p || g.preview.renderState() == p || g.preview.renderState().Player != pos {
			t.Fatal("temporary render projection missing")
		}
	})
	if g.preview.s != p || p.Player != actual || g.movement.pose.X != actual.X {
		t.Fatal("predicted projection escaped render scope")
	}
	if after, _ := json.Marshal(p); !bytes.Equal(before, after) {
		t.Fatal("visual projection mutated durable state")
	}
	// Real existing no-lease action admission remains locked even if a
	// prediction object has a valid visual for some independent context.
	a, _, _, _, _, _ := farmPredictionStart(t)
	g.movement.prediction = *a
	g.newFarmCommand(r.Locate(pos))
	if g.pending != nil || len(api.requests) != 0 {
		t.Fatal("visual projection admitted no-lease command")
	}
}
