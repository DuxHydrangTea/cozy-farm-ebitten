//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func revisionBridgeFixture(t *testing.T) (*mmoFarmPrediction, mmoFarmPredictionContext, mmoFarmPredictionContext, client.FarmPredictionObservation, time.Time, mmoFarmBinding) {
	t.Helper()
	a, c, pos, at, _, bind := farmPredictionStart(t)
	moved := farmPredictionTestFrame(c, pos.Add(world.Vec{X: prediction.StepPixels}), 102, 1, 1, protocol.DirectionRight, protocol.MovementReady, at.Add(32*time.Millisecond))
	moved.Inputs.Count = 1
	moved.Inputs.Samples[0] = client.MovementInputSample{Seq: 1, BindingEpoch: bind.epoch, IntentID: bind.intent, Direction: protocol.DirectionRight, SentAt: at.Add(17 * time.Millisecond), CompletedAt: at.Add(18 * time.Millisecond)}
	if got := farmPredictionTestAdvance(a, c, moved, 3, at.Add(32*time.Millisecond), protocol.DirectionRight, true, false); got != bind || !a.core.Status().Active {
		t.Fatal("old bound moving scope", got, a.core.Status())
	}
	next := c
	next.revision++
	next.state = r.New()
	if !next.state.FarmSweepClear(pos, pos.Add(world.Vec{X: 32})) {
		t.Fatal("new fixture sweep")
	}
	changed := farmPredictionTestFrame(next, pos.Add(world.Vec{X: 3 * prediction.StepPixels}), 104, 1, 1, protocol.DirectionRight, protocol.MovementReady, at.Add(48*time.Millisecond))
	return a, c, next, changed, at, bind
}

func TestMMOFarmRevisionBridgeSameHeldScope(t *testing.T) {
	a, c, next, changed, at, bind := revisionBridgeFixture(t)
	waiting, rebound := a.bridgeRevision(c, changed.Pose, changed, changed, 4, at.Add(48*time.Millisecond), protocol.DirectionRight, false)
	if !waiting || rebound || a.drawReady || a.context != c {
		t.Fatal("revision wait promoted geometry", waiting, rebound)
	}
	if _, ok := a.sample(c, 4, at.Add(50*time.Millisecond), true); ok {
		t.Fatal("old geometry rendered private projection")
	}
	waiting, rebound = a.bridgeRevision(c, changed.Pose, changed, changed, 5, at.Add(64*time.Millisecond), protocol.DirectionRight, false)
	if !waiting || rebound {
		t.Fatal("bounded wait failed")
	}
	waiting, rebound = a.bridgeRevision(next, changed.Pose, changed, changed, 6, at.Add(80*time.Millisecond), protocol.DirectionRight, true)
	if waiting || !rebound || !a.revisionWait.started.IsZero() || a.context != next || a.bindingEpoch != bind.epoch || !a.rebindPresentation {
		t.Fatal("exact installed revision did not bridge", waiting, rebound, a.core.Status())
	}
	got := farmPredictionTestAdvance(a, next, changed, 6, at.Add(80*time.Millisecond), protocol.DirectionRight, true, false)
	if got != bind || a.core.Status().NeedsNeutral || a.core.Status().NeedsFresh {
		t.Fatal("continuous held intent reset", got, a.core.Status())
	}
	v, ok := a.sample(next, 6, at.Add(96*time.Millisecond), true)
	if !ok || !v.Moving || world.Dist2(v.Position, world.Vec{X: changed.Pose.X, Y: changed.Pose.Y}) > prediction.MaxAheadPixels*prediction.MaxAheadPixels {
		t.Fatal("no safe resumed visual", v, ok)
	}
	if _, ok := a.sample(c, 6, at.Add(96*time.Millisecond), true); ok {
		t.Fatal("old snapshot still renderable")
	}
}

func TestMMOFarmRevisionBridgeHardBarriers(t *testing.T) {
	for _, name := range []string{"owner", "session", "lease", "foreign-socket", "direction-change", "release", "frame-gap", "hitch", "expired", "superseding-revision", "wrong-gate", "not-installed", "same-state", "interrupt"} {
		t.Run(name, func(t *testing.T) {
			a, c, next, changed, at, _ := revisionBridgeFixture(t)
			if w, _ := a.bridgeRevision(c, changed.Pose, changed, changed, 4, at.Add(48*time.Millisecond), protocol.DirectionRight, false); !w {
				t.Fatal("setup wait")
			}
			frame := 5
			now := at.Add(64 * time.Millisecond)
			dir := protocol.DirectionRight
			full := true
			switch name {
			case "owner":
				next.owner.account = "other"
			case "session":
				next.session++
			case "lease":
				next.lease.Connection++
			case "foreign-socket":
				next.socket = &client.FarmSocket{}
			case "direction-change":
				dir = protocol.DirectionLeft
			case "release":
				dir = protocol.DirectionStop
			case "frame-gap":
				frame++
			case "hitch":
				now = at.Add(180 * time.Millisecond)
			case "expired":
				now = at.Add(350 * time.Millisecond)
			case "superseding-revision":
				next.revision++
				changed.Pose.Revision++
			case "wrong-gate":
				changed.Self.Gate = protocol.MovementBusy
				changed.Self.EffectiveDirection = protocol.DirectionStop
				changed.Pose.Moving = false
			case "not-installed":
				full = false
			case "same-state":
				next.state = c.state
			case "interrupt":
				a.interrupt(at.Add(55 * time.Millisecond))
			}
			if w, b := a.bridgeRevision(next, changed.Pose, changed, changed, frame, now, dir, full); w || b {
				t.Fatal("hard barrier accepted", w, b)
			}
			a.interrupt(now)
			if !a.core.Status().NeedsNeutral || a.drawReady || !a.revisionWait.started.IsZero() {
				t.Fatal("fallback did not hard latch", a.core.Status())
			}
		})
	}
}

func TestMMOFarmRevisionBridgeAuthoritativeEntry(t *testing.T) {
	at := time.Now()
	pair := displayTestPair(104, 600, at)
	pair.Pose.Revision++
	scope := prediction.Scope{Epoch: 1, Geometry: 2, Generation: pair.Pose.Generation, Revision: pair.Pose.Revision, Mode: prediction.Farm}
	sweep := func(a, b world.Vec) bool { return a.Y == b.Y }
	m := mmoMovementUI{pose: pair.Pose, from: world.Vec{X: 620, Y: 100}, to: world.Vec{X: 605, Y: 100}}
	h := mmoFarmDisplayHandoff{have: true, private: true}
	v, ok := h.revisionEntry(&m, scope, pair, at, sweep)
	want := world.Vec{X: 600, Y: 100}
	if !ok || v.Position != want || m.from != want || m.to != want || h.have || m.pose != pair.Pose {
		t.Fatal("new entry not exact authority", v, m.pose)
	}
	v = h.apply(&m, scope, pair, v, false, at, sweep)
	candidate := prediction.Visual{Position: world.Vec{X: 590, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	next := h.apply(&m, scope, pair, candidate, true, at.Add(16*time.Millisecond), sweep)
	if next.Position.X < 596.639 || next.Position.X >= v.Position.X {
		t.Fatal("unbounded first private draw", next)
	}
	if _, ok := h.revisionEntry(&m, scope, pair, at.Add(prediction.MaxHorizon), sweep); ok {
		t.Fatal("stale entry")
	}
}
