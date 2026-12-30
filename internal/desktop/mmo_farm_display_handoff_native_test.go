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

func displayTestPair(tick uint64, x float64, at time.Time) client.FarmPredictionObservation {
	p := client.FarmPose{Type: "farm_pose", Generation: 9, Revision: 7, X: x, Y: 100, ServerTick: tick, AckSeq: 1, Facing: protocol.DirectionLeft, Moving: true}
	return client.FarmPredictionObservation{Pose: p, Self: protocol.MovementSelf{Generation: 9, AcceptedSeq: 1, ProcessedSeq: 1, ProcessedTick: tick, ActorStep: tick, EffectiveDirection: protocol.DirectionLeft, EffectiveSinceTick: 100, Gate: protocol.MovementReady}, Lease: client.CadenceLease{AccountID: "qa", FarmID: "qa", Connection: 1, Generation: 9}, Received: at, SentThrough: 1}
}

func TestMMOFarmDisplayHandoffHealthyFallback(t *testing.T) {
	at := time.Now()
	scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
	// Witness: server moves left 10.5 pixels, private sprite was ahead
	// of old pose, legacy fallback would move it right again.
	prev := displayTestPair(100, 596.64, at)
	next := displayTestPair(102, 586.14, at.Add(100*time.Millisecond))
	last := prediction.Visual{Position: world.Vec{X: 591.69, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	legacy := prediction.Visual{Position: world.Vec{X: 596.25, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	sweep := func(a, b world.Vec) bool { return a.Y == b.Y }
	var m mmoMovementUI
	var h mmoFarmDisplayHandoff
	h.apply(&m, scope, prev, last, true, at.Add(90*time.Millisecond), sweep)
	m.pose = next.Pose
	now := at.Add(107 * time.Millisecond)
	v := h.apply(&m, scope, next, legacy, false, now, sweep)
	if v.Position != last.Position || m.from != last.Position || m.to != (world.Vec{X: next.Pose.X, Y: next.Pose.Y}) || m.pose != next.Pose {
		t.Fatalf("fallback did not preserve proven already-surpassed feet: %+v %+v", v, m.pose)
	}
	if mid := m.visualAt(now.Add(50 * time.Millisecond)); !(mid.X < last.Position.X && mid.X > next.Pose.X) {
		t.Fatal("fallback failed to interpolate to current authority", mid)
	}
	// If server has NOT passed private feet, hard fallback must not
	// retain the unconfirmed lead; snap to accepted server feet, not
	// a second (100ms stale) presentation anchor.
	var h2 mmoFarmDisplayHandoff
	ahead := prediction.Visual{Position: world.Vec{X: 580, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	h2.apply(&m, scope, prev, ahead, true, at.Add(90*time.Millisecond), sweep)
	got := h2.apply(&m, scope, next, legacy, false, now, sweep)
	if got.Position != (world.Vec{X: next.Pose.X, Y: next.Pose.Y}) || m.from != m.to {
		t.Fatal("hard fallback retained ahead-of-authority feet", got)
	}
}

func TestMMOFarmDisplayHandoffEntryBound(t *testing.T) {
	at := time.Now()
	scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
	pair := displayTestPair(100, 590, at)
	legacy := prediction.Visual{Position: world.Vec{X: 600.5, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	private := prediction.Visual{Position: world.Vec{X: 590, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	sweep := func(a, b world.Vec) bool { return a.Y == b.Y }
	var m mmoMovementUI
	var h mmoFarmDisplayHandoff
	last := h.apply(&m, scope, pair, legacy, false, at, sweep)
	for n := 1; n <= 7; n++ {
		now := at.Add(time.Duration(n) * 16 * time.Millisecond)
		v := h.apply(&m, scope, pair, private, true, now, sweep)
		if distance := math.Abs(v.Position.X - last.Position.X); distance > 3.361 || v.Position.X < private.Position.X || v.Position.X > last.Position.X {
			t.Fatalf("entry frame=%d previous %+v current %+v", n, last, v)
		}
		last = v
	}
	if last.Position != private.Position || h.entering {
		t.Fatal("entry never reached the approved private sample", last)
	}
}

func TestMMOFarmDisplayHandoffInvalidProof(t *testing.T) {
	for _, name := range []string{"scope", "lease", "busy", "stale", "actor-step", "wall", "turn", "mutated-repeat"} {
		t.Run(name, func(t *testing.T) {
			at := time.Now()
			scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
			prev := displayTestPair(100, 596.64, at)
			next := displayTestPair(102, 586.14, at.Add(100*time.Millisecond))
			last := prediction.Visual{Position: world.Vec{X: 591.69, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
			legacy := prediction.Visual{Position: world.Vec{X: 596.25, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
			sweep := prediction.Sweep(func(a, b world.Vec) bool { return a.Y == b.Y })
			var m mmoMovementUI
			var h mmoFarmDisplayHandoff
			h.apply(&m, scope, prev, last, true, at.Add(90*time.Millisecond), sweep)
			now := at.Add(107 * time.Millisecond)
			switch name {
			case "scope":
				scope.Geometry++
			case "lease":
				next.Lease.Connection++
			case "busy":
				next.Self.Gate = protocol.MovementBusy
			case "stale":
				now = next.Received.Add(prediction.MaxHorizon)
			case "actor-step":
				next.Self.ActorStep = prev.Self.ActorStep
			case "wall":
				sweep = func(a, b world.Vec) bool { return a == b }
			case "turn":
				legacy.Facing = protocol.DirectionUp
			case "mutated-repeat":
				next.Pose.ServerTick = prev.Pose.ServerTick
			}
			if v := h.apply(&m, scope, next, legacy, false, now, sweep); v != legacy || !m.at.IsZero() {
				t.Fatalf("invalid proof rebased fallback: %+v", v)
			}
		})
	}
}

func TestMMOFarmDisplayHandoffCheckpointAuthorityOnly(t *testing.T) {
	at := time.Now()
	scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
	old := displayTestPair(572, 596.64, at)
	newer := displayTestPair(576, 575.64, at.Add(200*time.Millisecond))
	newer.Pose.Revision++
	last := prediction.Visual{Position: world.Vec{X: 586, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	sweep := func(a, b world.Vec) bool { return a.Y == b.Y }
	for _, name := range []string{"exact", "owner", "socket", "session", "same-revision", "regress-tick", "stale", "busy"} {
		t.Run(name, func(t *testing.T) {
			var h mmoFarmDisplayHandoff
			var m mmoMovementUI
			socket := &client.FarmSocket{}
			h.apply(&m, scope, old, last, true, at.Add(190*time.Millisecond), sweep)
			h.socket, h.session = socket, 3
			p, session, now := newer, uint64(3), at.Add(201*time.Millisecond)
			switch name {
			case "owner":
				p.Lease.AccountID = "other"
			case "socket":
				socket = &client.FarmSocket{}
			case "session":
				session++
			case "same-revision":
				p.Pose.Revision = old.Pose.Revision
			case "regress-tick":
				p.Pose.ServerTick = 570
			case "stale":
				now = at.Add(501 * time.Millisecond)
			case "busy":
				p.Self.Gate = protocol.MovementBusy
			}
			m.pose = p.Pose
			v, ok := h.checkpoint(&m, p, now, socket, session, mmoFarmCheckpointView{})
			if name == "exact" {
				if !ok || v.Position != (world.Vec{X: p.Pose.X, Y: p.Pose.Y}) || m.from != m.to ||
					m.pose != p.Pose || h.have {
					t.Fatal("checkpoint must discard old visual and use exact new authority", v, ok)
				}
			} else if ok || !m.at.IsZero() || m.pose != p.Pose {
				t.Fatalf("invalid checkpoint accepted %s %+v", name, v)
			}
		})
	}
}

// Exact 6.86-pixel authority-behind witness. The last rendered feet are
// ahead of the new accepted server pose. Old geometry may only be drawn
// at that frozen location; no sweep until matching new geometry arrives.
func checkpointBehindFixture(t *testing.T) (*mmoFarmDisplayHandoff, *mmoMovementUI, client.FarmPredictionObservation, time.Time, *r.State, *r.State, *client.FarmSocket) {
	t.Helper()
	at := time.Now()
	scope := prediction.Scope{Epoch: 1, Generation: 9, Geometry: 1, Revision: 7, Mode: prediction.Farm}
	old := displayTestPair(570, 600, at)
	newer := displayTestPair(574, 589.5, at.Add(200*time.Millisecond))
	newer.Pose.Revision++
	last := prediction.Visual{Position: world.Vec{X: 582.64, Y: 100}, Facing: protocol.DirectionLeft, Moving: true}
	sweep := func(a, b world.Vec) bool { return a.Y == b.Y }
	h, m := &mmoFarmDisplayHandoff{}, &mmoMovementUI{}
	socket := &client.FarmSocket{}
	oldState, newState := &r.State{}, &r.State{}
	h.apply(m, scope, old, last, true, at.Add(190*time.Millisecond), sweep)
	h.socket, h.session, h.state = socket, 3, oldState
	m.pose = newer.Pose
	return h, m, newer, at.Add(201 * time.Millisecond), oldState, newState, socket
}

func TestMMOFarmDisplayHandoffCheckpointBehindHoldAndSettle(t *testing.T) {
	h, m, p, start, old, newState, socket := checkpointBehindFixture(t)
	frozen := h.last.Position
	oldFrom, oldTo, oldAt := m.from, m.to, m.at
	for _, n := range []int{0, 16, 32, 48, 64, 80} {
		now := start.Add(time.Duration(n) * time.Millisecond)
		v, ok := h.checkpoint(m, p, now, socket, 3, mmoFarmCheckpointView{pendingOld: true, state: old})
		if !ok || v.Position != frozen || v.Moving || !h.checkpointActive() || !h.checkpointStarted.Equal(start) || m.pose != p.Pose || m.from != oldFrom || m.to != oldTo || m.at != oldAt {
			t.Fatalf("hold advanced or altered authority at %d: %+v %t", n, v, ok)
		}
	}
	// On the newly installed revision, all coverage is from its geometry.
	// Record each requested segment; reject cross-axis movement.
	var checks int
	sweep := func(a, b world.Vec) bool { checks++; return a.Y == b.Y }
	last := frozen
	var maxStep float64
	for _, n := range []int{96, 112, 128, 144} {
		now := start.Add(time.Duration(n) * time.Millisecond)
		v, ok := h.checkpoint(m, p, now, socket, 3, mmoFarmCheckpointView{state: newState, sweep: sweep})
		step := math.Abs(v.Position.X - last.X)
		maxStep = math.Max(maxStep, step)
		if !ok || step > 3.361 || v.Position.X+1e-6 < last.X || v.Position.X > p.Pose.X+1e-6 || m.pose != p.Pose {
			t.Fatalf("unsafe settle at %d: %v -> %v, ok=%t", n, last, v, ok)
		}
		last = v.Position
	}
	if last != (world.Vec{X: p.Pose.X, Y: p.Pose.Y}) || h.checkpointActive() || m.from != m.to || checks == 0 {
		t.Fatal("did not converge to exact authority", last, checks)
	}
	t.Logf("authority-behind 6.86px: hold 96ms, settle max %.3fpx/16ms, final error 0", maxStep)
}
func TestMMOFarmDisplayHandoffCheckpointDeadlineAndUnsafeGeometry(t *testing.T) {
	for _, name := range []string{"fresh-pose-timeout", "superseding-revision", "blocked-new-foot", "changed-old-snapshot", "read-ended", "settle-replaced", "settle-timeout"} {
		t.Run(name, func(t *testing.T) {
			h, m, p, start, old, newState, socket := checkpointBehindFixture(t)
			oldView := mmoFarmCheckpointView{pendingOld: true, state: old}
			if _, ok := h.checkpoint(m, p, start, socket, 3, oldView); !ok || !h.checkpointActive() {
				t.Fatal("no hold")
			}
			now := start.Add(40 * time.Millisecond)
			view := oldView
			switch name {
			case "fresh-pose-timeout":
				for _, n := range []int{100, 200} {
					p.Received = start.Add(time.Duration(n) * time.Millisecond)
					p.Pose.ServerTick += 2
					p.Self.ProcessedTick = p.Pose.ServerTick
					p.Self.ActorStep += 2
					p.Pose.X -= 5.25
					v, ok := h.checkpoint(m, p, p.Received, socket, 3, oldView)
					if !ok || !h.checkpointActive() || !h.checkpointStarted.Equal(start) || v.Position != h.last.Position {
						t.Fatal("hold renewed or lost", v, ok)
					}
				}
				now = start.Add(prediction.MaxHorizon)
			case "superseding-revision":
				p.Pose.Revision++
				p.Pose.ServerTick += 2
				p.Self.ProcessedTick = p.Pose.ServerTick
				p.Self.ActorStep += 2
				p.Received = now
			case "blocked-new-foot":
				view = mmoFarmCheckpointView{state: newState, sweep: func(a, b world.Vec) bool { return a == b }}
			case "changed-old-snapshot":
				view = mmoFarmCheckpointView{pendingOld: true, state: newState}
			case "read-ended":
				view = mmoFarmCheckpointView{}
			case "settle-replaced", "settle-timeout":
				view = mmoFarmCheckpointView{state: newState, sweep: func(a, b world.Vec) bool { return true }}
				if _, ok := h.checkpoint(m, p, now, socket, 3, view); !ok || h.checkpointSettling.IsZero() {
					t.Fatal("no settle")
				}
				now = now.Add(16 * time.Millisecond)
				if name == "settle-replaced" {
					view.state = &r.State{}
				} else {
					now = h.checkpointSettling.Add(prediction.MaxHorizon)
					p.Received = now
					p.Pose.ServerTick += 6
					p.Self.ProcessedTick = p.Pose.ServerTick
					p.Self.ActorStep += 6
				}
			}
			m.pose = p.Pose
			v, ok := h.checkpoint(m, p, now, socket, 3, view)
			if !ok || v.Position != (world.Vec{X: p.Pose.X, Y: p.Pose.Y}) || h.checkpointActive() || m.pose != p.Pose || m.from != m.to {
				t.Fatalf("unsafe hold did not snap: %+v %t", v, ok)
			}
		})
	}
}
