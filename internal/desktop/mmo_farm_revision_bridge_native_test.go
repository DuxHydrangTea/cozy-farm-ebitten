//go:build !js

package desktop

import (
	"context"
	"os"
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

// Real shell poll/refresh/install/writer and scene selection over actual
// TCP/WS, scripted focused direction only (not a physical keyboard or FPS).
// UTC catch-up is triggered by a separate synthetic-fixture owner GET.
func TestMMOFarmRevisionBridgeActualUTCWire(t *testing.T) {
	// Existing Windows CI runs this short behavioral witness. Local
	// timing runs remain opt-in; the separate 28s test stays opt-in.
	if os.Getenv("COZY_MMO_REBIND_TIMING") != "1" && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("shell TCP revision timing (also run by Windows CI)")
	}
	strict := os.Getenv("COZY_MMO_REBIND_TIMING") == "1"
	t.Setenv("COZY_MMO_REBIND_REVISION", "1")
	api, link := feelMovementLoopback(t)
	g := feelMovementBootstrap(t, api, "qa_rebind_utc", false)
	if !g.movement.revisionRebind {
		t.Fatal("explicit rebind rollout disabled")
	}
	feelMovementUntil(t, "neutral ready", func() bool {
		feelMovementFrame(g, protocol.DirectionStop)
		s := g.movement.prediction.core.Status()
		return g.farmMovementReady() && s.ServerTick > 0 && !s.NeedsFresh && !s.NeedsNeutral
	})
	m := &g.movement
	start := world.Vec{X: m.pose.X, Y: m.pose.Y}
	dir := protocol.DirectionStop
	for _, d := range []struct {
		dir   protocol.Direction
		delta world.Vec
	}{{protocol.DirectionRight, world.Vec{X: 80}}, {protocol.DirectionLeft, world.Vec{X: -80}}, {protocol.DirectionDown, world.Vec{Y: 80}}, {protocol.DirectionUp, world.Vec{Y: -80}}} {
		if g.preview.s.FarmSweepClear(start, start.Add(d.delta)) {
			dir = d.dir
			break
		}
	}
	if dir == protocol.DirectionStop {
		t.Fatal("no fixture departure corridor")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var trigger chan error
	var old prediction.Scope
	var intent uint64
	var mismatch time.Time
	var sawRead bool
	for ctx.Err() == nil {
		g.poll()
		if m.socket == nil {
			t.Fatal("socket retired", g.notice)
		}
		p, ok := g.pollFarmMovementPose()
		if !ok {
			t.Fatal("missing wire pose", m.socket.Err())
		}
		g.frame++
		now := time.Now()
		allowed := g.farmPredictionAllowed(true)
		g.writeFarmDirection(dir, allowed, false, now, g.farmPredictionRevisionWaitAllowed(true))
		g.maybeReadFarmMovementRevision(p, time.Now())
		v, private := g.farmSceneVisual(time.Now(), true)
		s := m.prediction.core.Status()
		if trigger == nil && private && p.Moving && s.Active && !s.NeedsFresh && !s.NeedsNeutral && p.AckSeq > 0 &&
			m.prediction.lastWire.Pose.Moving && m.prediction.lastWire.Self.EffectiveDirection == dir {
			old = s.Scope
			intent = s.IntentID
			trigger = make(chan error, 1)
			link.clock.Advance(time.Minute)
			token := g.auth.AccessToken
			go func() {
				var err error
				for range 4 {
					_, err = api.Farm(ctx, token)
					if err == nil {
						break
					}
					time.Sleep(15 * time.Millisecond)
				}
				trigger <- err
			}()
		}
		if trigger != nil {
			select {
			case err := <-trigger:
				if err != nil {
					t.Fatal("UTC trigger", err)
				}
			default:
			}
			if p.Revision > old.Revision && mismatch.IsZero() {
				mismatch = now
			}
			if p.Revision != g.loaded.Farm.Revision && private {
				t.Fatal("private projection on uninstalled geometry", v)
			}
			sawRead = sawRead || m.reading
			if g.loaded.Farm.Revision > old.Revision && s.Scope.Revision == g.loaded.Farm.Revision && private {
				if mismatch.IsZero() || !sawRead || s.Scope.Epoch != old.Epoch || s.Scope.Generation != old.Generation || s.IntentID != intent ||
					s.NeedsNeutral || s.NeedsFresh || !g.farmMovementReady() || world.Dist2(v.Position, world.Vec{X: p.X, Y: p.Y}) > prediction.MaxAheadPixels*prediction.MaxAheadPixels {
					t.Fatal("held intent/authority did not survive exact install", old, s, v, sawRead)
				}
				t.Logf("shell UTC mismatch→first private draw %.3fms, revision %d→%d, epoch %d, intent %d", float64(time.Since(mismatch))/float64(time.Millisecond), old.Revision, s.Scope.Revision, s.Scope.Epoch, s.IntentID)
				return
			}
			// A timing-sensitive refresh may legitimately fail the original
			// horizon/gate. CI proves either fast continuation OR a safe
			// old-gate fallback with an actual fresh physical neutral.
			// The explicit timing run still requires fast continuation.
			if !mismatch.IsZero() && sawRead && g.loaded.Farm.Revision > old.Revision && s.Scope.Revision == g.loaded.Farm.Revision &&
				!private && s.NeedsNeutral && !m.reading && g.pending == nil && g.farmMovementReady() {
				reason := m.prediction.revisionReject
				if s.Scope.Epoch == old.Epoch || s.Scope.Generation != old.Generation || reason == "" {
					t.Fatal("unexplained or non-isolated fallback", s, reason)
				}
				if strict {
					t.Fatal("timing witness took safe fallback", reason, time.Since(mismatch), s)
				}
				t.Logf("safe old-gate fallback (not fast rebind): %s, %.3fms", reason, float64(time.Since(mismatch))/float64(time.Millisecond))
				feelMovementUntil(t, "fallback physical neutral returns", func() bool {
					feelMovementFrame(g, protocol.DirectionStop)
					st := m.prediction.core.Status()
					return g.farmMovementReady() && !st.NeedsNeutral && !st.NeedsFresh
				})
				return
			}
		}
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatal("shell did not resume private sample after revision", g.loaded.Farm.Revision, m.pose, m.prediction.core.Status(), sawRead, g.notice, m.prediction.revisionReject)
}

func TestMMOFarmRevisionBridgeRolloutDefaultOff(t *testing.T) {
	api, err := client.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	g := &mmoShell{api: api, movement: mmoMovementUI{enabled: true}}
	t.Setenv("COZY_MMO_MOVEMENT_V1", "")
	t.Setenv("COZY_MMO_REBIND_REVISION", "")
	g.configureMMOMovementRollout()
	if !g.farmPredictionEnabled || g.movement.revisionRebind {
		t.Fatal("default changed")
	}
	t.Setenv("COZY_MMO_REBIND_REVISION", "1")
	g.configureMMOMovementRollout()
	if !g.movement.revisionRebind {
		t.Fatal("opt-in ignored")
	}
	g.closeFarmMovement()
	if !g.movement.revisionRebind {
		t.Fatal("rollout lost at reconnect")
	}
	t.Setenv("COZY_MMO_MOVEMENT_V1", "1")
	g.configureMMOMovementRollout()
	if g.movement.revisionRebind {
		t.Fatal("V1 opted into rebind")
	}
}
