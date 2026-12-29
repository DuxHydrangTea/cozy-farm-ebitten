//go:build !js

package desktop

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type predictionTownDialMock struct {
	client.TownAPI
	calls []string
	err   error
}

func (m *predictionTownDialMock) DialTown(context.Context, string, protocol.JoinResponse) (*client.TownConnection, error) {
	m.calls = append(m.calls, "base")
	return nil, m.err
}
func (m *predictionTownDialMock) DialTownFishing(context.Context, string, protocol.JoinResponse) (*client.TownConnection, error) {
	m.calls = append(m.calls, "fish")
	return nil, m.err
}
func (m *predictionTownDialMock) DialTownPrediction(context.Context, string, protocol.JoinResponse) (*client.TownConnection, error) {
	m.calls = append(m.calls, "predict")
	return nil, m.err
}

type predictionTownLegacyMock struct{ client.TownAPI }

func (m predictionTownLegacyMock) DialTown(ctx context.Context, token string, j protocol.JoinResponse) (*client.TownConnection, error) {
	return m.TownAPI.DialTown(ctx, token, j)
}

func TestMMOTownPredictionExplicitDialNoDowngrade(t *testing.T) {
	sentinel := errors.New("negotiation rejected")
	for _, tc := range []struct {
		enabled, legacy bool
		want            string
	}{{false, false, "fish"}, {true, false, "predict"}, {true, true, "base"}, {false, true, "base"}} {
		mock := &predictionTownDialMock{err: sentinel}
		var api client.TownAPI = mock
		if tc.legacy {
			api = predictionTownLegacyMock{mock}
		}
		if _, err := dialMMOTownMovement(context.Background(), api, "", protocol.JoinResponse{}, tc.enabled); !errors.Is(err, sentinel) {
			t.Fatal(err)
		}
		if len(mock.calls) != 1 || mock.calls[0] != tc.want {
			t.Fatalf("wrong negotiation or downgrade: %v", mock.calls)
		}
	}
}

func predictionTownAdapter() *mmoTownPrediction {
	return &mmoTownPrediction{scope: prediction.Scope{Epoch: 1, Generation: 77, Geometry: 1, Mode: prediction.Town, Channel: "town-001"}, stream: 7, actor: "self"}
}
func townPredictionPair(t *testing.T, p *mmoTownPrediction, q world.Vec, seq, tick uint64, now time.Time, d protocol.Direction, gate protocol.MovementGate, accepted, processed, processedTick uint64) (client.TownFrame, client.TownPredictionObservation) {
	t.Helper()
	f := visualTownFrame(q, seq, tick, now)
	f.Generation = p.stream
	f.Snapshot.ChannelID = p.scope.Channel
	f.Self.PublicActorID = p.actor
	f.HasPrediction = true
	f.Prediction = protocol.MovementSelf{
		Generation: p.scope.Generation, AcceptedSeq: accepted, ProcessedSeq: processed, ProcessedTick: processedTick,
		ActorStep: processedTick, EffectiveSinceTick: processedTick, EffectiveDirection: d, Gate: gate,
	}
	f.Self.Motion = protocol.MotionIdle
	if d != protocol.DirectionStop {
		f.Self.Facing = d
		if gate == protocol.MovementReady {
			f.Self.Motion = protocol.MotionWalk
		}
	}
	if !f.Prediction.Valid(tick, f.Self.Motion == protocol.MotionWalk) {
		t.Fatal("invalid fixture")
	}
	o := client.TownPredictionObservation{Pose: f.Self, Self: f.Prediction, Generation: p.stream, Lease: p.scope.Generation,
		Sequence: seq, ServerTick: tick, ChannelID: p.scope.Channel, Received: now, SentThrough: accepted}
	return f, o
}

func TestMMOTownPredictionImmediateDetachedVisual(t *testing.T) {
	p := predictionTownAdapter()
	a, _ := visualTownSegment(t)
	now := time.Unix(100, 0)
	f, obs := townPredictionPair(t, p, a, 1, 100, now, protocol.DirectionStop, protocol.MovementReady, 0, 0, 100)
	p.advance(1, now, f, obs, true, protocol.DirectionStop, protocol.DirectionStop)
	edgeAt := now.Add(time.Millisecond)
	edge := p.advance(2, edgeAt, f, obs, true, protocol.DirectionRight, protocol.DirectionRight)
	if edge.ID == 0 || edge.Direction != protocol.DirectionRight {
		t.Fatalf("actual edge was not bound: %+v", edge)
	}
	v, ok := p.sample(2, edgeAt.Add(16*time.Millisecond), true)
	if !ok || !v.Moving || v.Facing != protocol.DirectionRight || v.Position.X <= a.X || v.Position.X > a.X+prediction.StepPixels || v.Position.Y != a.Y {
		t.Fatalf("no immediate bounded detached visual: %+v %t", v, ok)
	}
	farm := r.New()
	farm.Player = r.FarmTownGate().Center()
	cp, valid := mmoTownProjection(farm, f)
	if !valid || cp.Player != a || farm.InTown() {
		t.Fatal("authority not preserved")
	}
	render := &riverGame{s: cp, mmoTown: &riverMMOTown{}}
	before := r.TownPortalReach(cp.Player)
	render.townRenderPosition = &v.Position
	cam := render.townCamera()
	if cam.px == int(a.X*2) || cp.Player != a || r.TownPortalReach(cp.Player) != before || farm.Player != r.FarmTownGate().Center() {
		t.Fatal("visual camera contaminated portal/farm state")
	}
	// A consumed/non-movement update has no visual even in the same 50ms leg.
	if _, ok := p.sample(3, edgeAt.Add(17*time.Millisecond), true); ok {
		t.Fatal("visual survived early return (help/modal/recovery)")
	}
	if _, ok := p.sample(2, edgeAt.Add(17*time.Millisecond), false); ok {
		t.Fatal("visual survived focus/modal block")
	}
}

func TestMMOTownPredictionObservationBoundaries(t *testing.T) {
	p := predictionTownAdapter()
	a, _ := visualTownSegment(t)
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		name          string
		dir           protocol.Direction
		gate          protocol.MovementGate
		processedTick uint64
		verified      bool
		disposition   prediction.Disposition
	}{
		{"idle", protocol.DirectionStop, protocol.MovementReady, 100, true, prediction.Idle},
		{"move", protocol.DirectionRight, protocol.MovementReady, 100, true, prediction.Moved},
		{"block", protocol.DirectionRight, protocol.MovementBlocked, 100, true, prediction.Blocked},
		{"busy", protocol.DirectionStop, protocol.MovementBusy, 100, true, prediction.Busy},
		{"timeout", protocol.DirectionStop, protocol.MovementTimeout, 100, true, prediction.TimedOut},
		{"suspend", protocol.DirectionStop, protocol.MovementSuspended, 100, true, prediction.Suspended},
		{"skipped still moving", protocol.DirectionRight, protocol.MovementReady, 99, false, prediction.Skipped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, o := townPredictionPair(t, p, a, 1, 100, now, tc.dir, tc.gate, 2, 1, tc.processedTick)
			got, ok := p.observation(f, o)
			if !ok || got.Boundary.Verified != tc.verified || got.Boundary.Disposition != tc.disposition || got.Boundary.Coverage.Known ||
				got.Tick != 100 || got.Received != f.Received || got.Moving != (f.Self.Motion == protocol.MotionWalk) {
				t.Fatalf("bad mapping: %+v %t", got, ok)
			}
			for _, change := range []func(*client.TownPredictionObservation){
				func(v *client.TownPredictionObservation) { v.Sequence++ },
				func(v *client.TownPredictionObservation) { v.ServerTick++ },
				func(v *client.TownPredictionObservation) { v.Received = v.Received.Add(time.Nanosecond) },
				func(v *client.TownPredictionObservation) { v.Lease++ },
				func(v *client.TownPredictionObservation) { v.Generation++ },
				func(v *client.TownPredictionObservation) { v.ChannelID = "town-002" },
				func(v *client.TownPredictionObservation) { v.Pose.X++ },
				func(v *client.TownPredictionObservation) { v.Self.AcceptedSeq++ },
				func(v *client.TownPredictionObservation) { v.SentThrough = 0 },
			} {
				bad := o
				change(&bad)
				if _, ok := p.observation(f, bad); ok {
					t.Fatal("foreign/mismatched private observation accepted")
				}
			}
			f.HasPrediction = false
			if _, ok := p.observation(f, o); ok {
				t.Fatal("legacy accepted as private proof")
			}
		})
	}
}

func TestMMOTownPredictionSuppressionAndNeutralRecovery(t *testing.T) {
	for _, test := range []struct {
		name     string
		gate     protocol.MovementGate
		dir      protocol.Direction
		tickGap  bool
		mismatch bool
	}{
		{"busy", protocol.MovementBusy, protocol.DirectionStop, false, false},
		{"blocked", protocol.MovementBlocked, protocol.DirectionRight, false, false},
		{"skipped", protocol.MovementReady, protocol.DirectionRight, true, false},
		{"mailbox ahead", protocol.MovementReady, protocol.DirectionRight, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := predictionTownAdapter()
			a, _ := visualTownSegment(t)
			now := time.Unix(101, 0)
			f0, o0 := townPredictionPair(t, p, a, 1, 100, now, protocol.DirectionStop, protocol.MovementReady, 0, 0, 100)
			p.advance(1, now, f0, o0, true, protocol.DirectionStop, protocol.DirectionStop)
			edge := p.advance(2, now.Add(time.Millisecond), f0, o0, true, protocol.DirectionRight, protocol.DirectionRight)
			if edge.ID == 0 {
				t.Fatal("fixture did not start")
			}
			pt := uint64(102)
			if test.tickGap {
				pt--
			}
			f, o := townPredictionPair(t, p, a, 2, 102, now.Add(60*time.Millisecond), test.dir, test.gate, 1, 1, pt)
			o.Inputs.Count = 1
			o.Inputs.Samples[0] = client.MovementInputSample{Seq: 1, BindingEpoch: p.scope.Epoch, IntentID: edge.ID,
				Direction: edge.Direction, SentAt: now.Add(2 * time.Millisecond), CompletedAt: now.Add(3 * time.Millisecond)}
			if test.mismatch {
				o.Sequence++
			}
			p.advance(3, f.Received, f, o, true, protocol.DirectionRight, protocol.DirectionRight)
			if v, ok := p.sample(3, f.Received.Add(16*time.Millisecond), true); ok && (v.Moving || v.Position != a) {
				t.Fatalf("suppressed proof replayed movement: %+v", v)
			}
			// Modal interruption and missed frame require neutral before the
			// next real direction edge, even if a new healthy pose arrived.
			newAt := now.Add(120 * time.Millisecond)
			f2, o2 := townPredictionPair(t, p, a, 3, 104, newAt, protocol.DirectionStop, protocol.MovementReady, 2, 2, 104)
			p.advance(5, newAt, f2, o2, true, protocol.DirectionRight, protocol.DirectionRight)
			if _, ok := p.sample(5, newAt.Add(time.Millisecond), true); ok {
				t.Fatal("held movement revived across skipped Update")
			}
			p.advance(6, newAt.Add(2*time.Millisecond), f2, o2, true, protocol.DirectionStop, protocol.DirectionStop)
			p.advance(7, newAt.Add(3*time.Millisecond), f2, o2, true, protocol.DirectionRight, protocol.DirectionRight)
			if v, ok := p.sample(7, newAt.Add(18*time.Millisecond), true); !ok || !v.Moving {
				t.Fatalf("fresh neutral recovery failed: %+v %t", v, ok)
			}
		})
	}
}

func TestMMOTownPredictionBindingAtomic(t *testing.T) {
	p := &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}
	p.setBound(protocol.DirectionRight, 1, 10)
	d, epoch, id := p.directionForWrite()
	if d != protocol.DirectionRight || epoch != 1 || id != 10 {
		t.Fatal("wrong tuple")
	}
	<-p.changed
	p.setBound(protocol.DirectionRight, 1, 10)
	select {
	case <-p.changed:
		t.Fatal("same direction binding changed original cadence")
	default:
	}
	p.setBound(protocol.DirectionLeft, 1, 11)
	// Coalesced writes can only carry the tuple actually selected by the pump.
	p.setBound(protocol.DirectionRight, 1, 12)
	if d, epoch, id := p.directionForWrite(); d != protocol.DirectionRight || epoch != 1 || id != 12 {
		t.Fatal("coalesced edge was misbound")
	}
	p.set(protocol.DirectionStop)
	if d, epoch, id := p.directionForWrite(); d != protocol.DirectionStop || epoch != 0 || id != 0 {
		t.Fatal("ordinary stop retained previous binding")
	}
	// Concurrent read/write proves the exact tuple remains atomic.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 1000 {
			p.setBound(protocol.DirectionRight, 1, 12)
			p.setBound(protocol.DirectionLeft, 1, 11)
			p.set(protocol.DirectionStop)
		}
	}()
	go func() {
		defer wg.Done()
		for range 1000 {
			d, epoch, id := p.directionForWrite()
			switch d {
			case protocol.DirectionStop:
				if epoch == 0 && id == 0 {
					continue
				}
			case protocol.DirectionRight:
				if epoch == 1 && id == 12 {
					continue
				}
			case protocol.DirectionLeft:
				if epoch == 1 && id == 11 {
					continue
				}
			}
			t.Errorf("torn binding tuple: %s %d %d", d, epoch, id)
		}
	}()
	wg.Wait()
}

// Actual local production auth/HTTP/WS, two synthetic accounts, one opt-in
// one unmodified V1. Existing native shell join/install/pump code is called;
// no real renderer or physical input is claimed. This is not RTT or FPS QA.
func TestMMOTownPredictionNativeShellRealTCP(t *testing.T) {
	f := newTownWireFixture(t)
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	a, b := q.shells[0], q.shells[1]
	a.townPredictionEnabled = true
	for q.err == nil && q.phase < 3 {
		q.step()
		time.Sleep(10 * time.Millisecond)
	}
	if q.err != nil || q.phase != 3 {
		t.Fatal(q.err)
	}
	poll := func() {
		for _, g := range q.shells {
			g.poll()
			g.pollTownStream()
			g.frame++
		}
	}
	until := func(label string, fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(7 * time.Second)
		for time.Now().Before(deadline) {
			poll()
			if fn() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s: mode=%s notice=%s live=%t status=%+v", label, a.town.mode, a.notice, a.townPredictionLive(), a.town.prediction.core.Status())
	}
	advance := func(g *mmoShell, d protocol.Direction) {
		actual := townInputEdge(d, true, false, &g.town.requireNeutral)
		g.advanceTownPrediction(time.Now(), d, actual)
	}
	until("both joined", func() bool {
		if !townWireModeReady(a, "town-001") || !townWireModeReady(b, "town-001") {
			return false
		}
		if !a.town.frame.HasPrediction || b.town.frame.HasPrediction || b.town.prediction.scope.Epoch != 0 {
			t.Fatal("negotiation or legacy leakage")
		}
		advance(a, protocol.DirectionStop)
		advance(b, protocol.DirectionStop)
		st := a.town.prediction.core.Status()
		return a.townPredictionLive() && st.ServerTick > 0 && !st.NeedsNeutral && !st.NeedsFresh
	})
	before, err := townWireSnapshotBytes(a)
	if err != nil {
		t.Fatal(err)
	}
	origin := world.Vec{X: a.town.frame.Self.X, Y: a.town.frame.Self.Y}
	dir := protocol.DirectionStop
	for _, d := range []struct {
		dir protocol.Direction
		v   world.Vec
	}{
		{protocol.DirectionUp, world.Vec{Y: -26.25}}, {protocol.DirectionDown, world.Vec{Y: 26.25}},
		{protocol.DirectionLeft, world.Vec{X: -26.25}}, {protocol.DirectionRight, world.Vec{X: 26.25}},
	} {
		if r.TownSweepClear(origin, origin.Add(d.v)) {
			dir = d.dir
			break
		}
	}
	if dir == protocol.DirectionStop {
		t.Fatal("no legal departure")
	}
	poll() // next distinct Update; no second simulated leg in one Update
	advance(a, dir)
	// Sample on this same Update using actual core and live shell gates.
	// No synthetic input or tick is sent from the sample.
	v, ok := a.sampleTownPrediction(time.Now().Add(16 * time.Millisecond))
	if !ok || !v.Moving || v.Position == origin || world.Dist2(v.Position, origin) > prediction.StepPixels*prediction.StepPixels {
		t.Fatalf("no immediate local visual: %+v %t", v, ok)
	}
	cp, valid := mmoTownProjection(a.preview.s, a.town.frame)
	if !valid || cp.Player != origin {
		t.Fatal("authority changed before server frame")
	}
	first := a.town.prediction.core.Status().IntentID
	until("real server processed bound write", func() bool {
		advance(a, dir)
		o, ok := a.town.conn.LatestTownPrediction()
		if !ok || o.Self.ProcessedSeq == 0 || o.Pose.Motion != protocol.MotionWalk {
			return false
		}
		for _, s := range o.Inputs.Samples[:o.Inputs.Count] {
			if s.IntentID == first && s.BindingEpoch == a.town.prediction.scope.Epoch && s.Direction == dir &&
				!s.CompletedAt.IsZero() && s.Seq <= o.Self.ProcessedSeq {
				return true
			}
		}
		return false
	})
	until("legacy sees only public peer", func() bool {
		// Stop by actual input while waiting for peer update. No movement
		// metadata can leak via a legacy peer snapshot.
		advance(a, protocol.DirectionStop)
		peer, found := townWirePeer(b, a.town.joined.PublicActorID)
		return !b.town.frame.HasPrediction && found && world.Dist2(origin, world.Vec{X: peer.X, Y: peer.Y}) > 0
	})
	until("processed stop", func() bool {
		advance(a, protocol.DirectionStop)
		return a.town.frame.Self.Motion == protocol.MotionIdle && a.town.frame.Prediction.EffectiveDirection == protocol.DirectionStop
	})
	after, err := townWireSnapshotBytes(a)
	if err != nil || string(before) != string(after) {
		t.Fatal("prediction altered durable private view", err)
	}
	old := a.town.conn
	a.closeTownStream()
	if _, ok := a.sampleTownPrediction(time.Now()); ok || a.town.prediction.scope.Epoch != 0 {
		t.Fatal("old session remained renderable")
	}
	if _, ok := old.LatestTownPrediction(); ok {
		t.Fatal("old connection retained private observation")
	}
	t.Log("real shell negotiated self-only, exact pump correlation, legacy peer public only, stop and close preserve authoritative farm")
}
