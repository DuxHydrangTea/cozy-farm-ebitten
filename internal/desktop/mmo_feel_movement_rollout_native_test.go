//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
)

type feelMovementLegacyAdapter struct {
	client.API
	client.FarmMovementAPI
	client.TownAPI
}

func TestFEEL01MovementRolloutConfiguration(t *testing.T) {
	api, err := client.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, env string
		api       client.API
		want      bool
	}{
		{"desktop-default", "", api, true},
		{"explicit-legacy", "1", api, false},
		{"legacy-adapter", "", feelMovementLegacyAdapter{api, api, api}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COZY_MMO_MOVEMENT_V1", tc.env)
			g := &mmoShell{
				mmoNetwork:          mmoNetwork{api: tc.api},
				mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			}
			g.configureMMOMovementRollout()
			if g.farmPredictionEnabled != tc.want || g.townPredictionEnabled != tc.want {
				t.Fatalf("farm/town = %t/%t, want %t", g.farmPredictionEnabled, g.townPredictionEnabled, tc.want)
			}
			g.closeFarmMovement()
			g.resetMMOTown()
			if g.farmPredictionEnabled != tc.want || g.townPredictionEnabled != tc.want {
				t.Fatal("rollout flags lost on mode/session retirement")
			}
		})
	}
}

// Real TCP, with controlled latency/jitter at the accepted connection's read
// and write boundaries. This is not network packet loss or physical input.
// Delay is activated only after auth/bootstrap and a warm neutral frame.
type feelMovementDelayListener struct {
	net.Listener
	delay atomic.Bool
}
type feelMovementDelayConn struct {
	net.Conn
	active        *atomic.Bool
	reads, writes atomic.Uint64
}

func (l *feelMovementDelayListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &feelMovementDelayConn{Conn: c, active: &l.delay}, nil
}
func (c *feelMovementDelayConn) pause(counter *atomic.Uint64) {
	if c.active.Load() {
		// 40/60ms alternation on each independent direction.
		time.Sleep(time.Duration(40+20*(counter.Add(1)%2)) * time.Millisecond)
	}
}
func (c *feelMovementDelayConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.pause(&c.reads)
	}
	return n, err
}
func (c *feelMovementDelayConn) Write(p []byte) (int, error) {
	c.pause(&c.writes)
	return c.Conn.Write(p)
}

func feelMovementLoopback(t *testing.T) (*client.HTTP, *feelMovementDelayListener) {
	t.Helper()
	old := rc.Active()
	pack, err := rc.LoadDir("../../content/river")
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(pack); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rc.Activate(old); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	clock := realtime.NewFakeClock(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	h, err := server.NewCadenceTownHTTP(ctx, newTownWireMemory(), clock, auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		cancel()
		h.Close()
		t.Skip("loopback unavailable")
	}
	d := &feelMovementDelayListener{Listener: ln}
	srv := server.HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(d) }()
	t.Cleanup(func() {
		d.delay.Store(false)
		cancel()
		_ = srv.Close()
		h.Close()
		<-done
	})
	api, err := client.New("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return api, d
}

func feelMovementBootstrap(t *testing.T, api *client.HTTP, name string, legacy bool) *mmoShell {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	a, err := api.Register(ctx, name, "qa-feel-movement-only-123!")
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadMMO(ctx, api, a)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		mmoPresentation:     mmoPresentation{ui: &Game{riverMetrics: &riverTextMetrics{}}},
	}
	t.Setenv("COZY_MMO_MOVEMENT_V1", "")
	if legacy {
		t.Setenv("COZY_MMO_MOVEMENT_V1", "1")
	}
	g.configureMMOMovementRollout()
	g.cachedPreview = &riverGame{s: loaded.state, ui: g.ui}
	if !g.installMMOSnapshot(loaded.loaded, loaded.state) {
		t.Fatal(g.notice)
	}
	t.Cleanup(func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement() })
	g.openFarmMovement()
	return g
}

// Scripted inputs use the same writer, atomic mailbox, exact consumed pair,
// and Sample used by the native shell. No Ebitengine window or physical key.
func feelMovementFrame(g *mmoShell, d protocol.Direction) (prediction.Visual, bool) {
	g.poll()
	m := &g.movement
	if m.socket == nil {
		return prediction.Visual{}, false
	}
	if _, ok := g.pollFarmMovementPose(); !ok {
		return prediction.Visual{}, false
	}
	g.frame++
	allowed := g.farmPredictionAllowed(true)
	g.writeFarmDirection(d, allowed, allowed && d == protocol.DirectionStop, time.Now())
	if allowed && g.farmPredictionEnabled {
		if c, ok := g.farmPredictionContext(); ok {
			if v, ok := m.prediction.sample(c, g.frame, time.Now(), true); ok {
				return v, true
			}
		}
	}
	return prediction.Visual{Position: m.visualAt(time.Now()), Facing: m.pose.Facing, Moving: m.pose.Moving}, false
}

func feelMovementUntil(t *testing.T, label string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatal("timeout", label)
}

func TestFEEL01FarmRolloutLoopbackMotion(t *testing.T) {
	// Wall-clock latency gates belong in the deliberate feel run, not a
	// potentially oversubscribed hosted PR worker. Deterministic capability,
	// collision/authority and portal regressions remain ordinary tests.
	if os.Getenv("COZY_MMO_FEEL_TIMING") != "1" {
		t.Skip("set COZY_MMO_FEEL_TIMING=1 for scripted real-TCP timing")
	}
	for _, jitter := range []bool{false, true} {
		t.Run(fmt.Sprintf("jitter_%t", jitter), func(t *testing.T) {
			api, link := feelMovementLoopback(t)
			v2 := feelMovementBootstrap(t, api, "qa_feel_v2", false)
			v1 := feelMovementBootstrap(t, api, "qa_feel_v1", true)
			ready := func() bool {
				feelMovementFrame(v2, protocol.DirectionStop)
				feelMovementFrame(v1, protocol.DirectionStop)
				if !v2.farmMovementReady() || !v1.farmMovementReady() {
					return false
				}
				s := v2.movement.prediction.core.Status()
				_, negotiated := v2.movement.socket.LatestFarmPrediction()
				_, legacyNegotiated := v1.movement.socket.LatestFarmPrediction()
				if !negotiated || legacyNegotiated {
					t.Fatal("wrong wire capability")
				}
				return s.ServerTick > 0 && !s.NeedsFresh && !s.NeedsNeutral
			}
			feelMovementUntil(t, "neutral ready", ready)
			link.delay.Store(jitter)
			// Receive several fresh delayed frames before the same input edge.
			if jitter {
				until := time.Now().Add(450 * time.Millisecond)
				for time.Now().Before(until) {
					ready()
					time.Sleep(16 * time.Millisecond)
				}
				feelMovementUntil(t, "delayed neutral ready", ready)
			}
			origin := world.Vec{X: v2.movement.pose.X, Y: v2.movement.pose.Y}
			if origin != (world.Vec{X: v1.movement.pose.X, Y: v1.movement.pose.Y}) {
				t.Fatal("unequal start poses")
			}
			dir := protocol.DirectionStop
			for _, d := range []struct {
				direction protocol.Direction
				offset    world.Vec
			}{
				{protocol.DirectionRight, world.Vec{X: 26.25}},
				{protocol.DirectionLeft, world.Vec{X: -26.25}},
				{protocol.DirectionUp, world.Vec{Y: -26.25}},
				{protocol.DirectionDown, world.Vec{Y: 26.25}},
			} {
				if v2.preview.s.FarmSweepClear(origin, origin.Add(d.offset)) && v1.preview.s.FarmSweepClear(origin, origin.Add(d.offset)) {
					dir = d.direction
					break
				}
			}
			if dir == protocol.DirectionStop {
				t.Fatal("no legal departure")
			}
			before, err := json.Marshal(v2.preview.s)
			if err != nil {
				t.Fatal(err)
			}
			// Marshalling the large fixture is setup, not part of the UI
			// frame cadence. Rewarm after it, especially under -race.
			feelMovementUntil(t, "post-fixture neutral", ready)
			start := time.Now()
			var fast, slow time.Duration
			var firstPrivate bool
			for time.Since(start) < 800*time.Millisecond && (fast == 0 || slow == 0) {
				p, private := feelMovementFrame(v2, dir)
				q, legacy := feelMovementFrame(v1, dir)
				if legacy {
					t.Fatal("V1 predicted")
				}
				if fast == 0 && world.Dist2(p.Position, origin) > .01 {
					fast = time.Since(start)
					firstPrivate = private && v2.movement.pose.X == origin.X && v2.movement.pose.Y == origin.Y
				}
				if slow == 0 && world.Dist2(q.Position, origin) > .01 {
					slow = time.Since(start)
				}
				if private && world.Dist2(p.Position, world.Vec{X: v2.movement.pose.X, Y: v2.movement.pose.Y}) > prediction.MaxAheadPixels*prediction.MaxAheadPixels {
					t.Fatal("prediction exceeded proven cap")
				}
				time.Sleep(16 * time.Millisecond)
			}
			t.Logf("scripted input→first visual sample: V2=%v V1=%v private-before-authority=%t (jitter=%t)", fast, slow, firstPrivate, jitter)
			if fast == 0 || slow == 0 || !firstPrivate || fast > 80*time.Millisecond || (jitter && fast >= slow) {
				t.Fatal("no bounded early local response")
			}
			if after, err := json.Marshal(v2.preview.s); err != nil || !bytes.Equal(before, after) {
				t.Fatal("prediction mutated installed snapshot", err)
			}
			// Stop both actual writers, then retire V2 connection. Its prior
			// scope/receipt is not usable after close.
			feelMovementUntil(t, "stop", func() bool {
				feelMovementFrame(v2, protocol.DirectionStop)
				feelMovementFrame(v1, protocol.DirectionStop)
				_, _, a := v2.movement.socket.StoppedWitness()
				_, _, b := v1.movement.socket.StoppedWitness()
				return a && b
			})
			old := v2.movement.socket
			oldLease, _ := old.CadenceLease()
			old.Close()
			<-old.Done()
			link.delay.Store(false)
			// Actual Update recovery path: retire stale presentation, reload
			// the owned checkpoint and negotiate a fresh socket with bounded
			// backoff, rather than a single optimistic manual dial.
			if !v2.tickMMORecovery(time.Now()) || v2.preview != nil ||
				v2.movement.socket != nil || !v2.recovery.active {
				t.Fatal("closed connection not quarantined")
			}
			if _, ok := old.LatestFarmPrediction(); ok || v2.movement.prediction.drawReady {
				t.Fatal("closed scope renderable")
			}
			deadline := time.Now().Add(12 * time.Second)
			for time.Now().Before(deadline) {
				v2.poll()
				busy := v2.tickMMORecovery(time.Now())
				if !busy && v2.farmMovementReady() {
					l, ok := v2.movement.socket.CadenceLease()
					o, pred := v2.movement.socket.LatestFarmPrediction()
					if ok && pred && l.Connection != oldLease.Connection && o.Lease == l {
						if !v2.farmNeutral || !v2.inputFocusBlocked {
							t.Fatal("recovery did not require fresh physical neutral")
						}
						return
					}
				}
				time.Sleep(16 * time.Millisecond)
			}
			t.Fatalf("fresh reconnect timeout: notice=%q recovery=%+v", v2.notice, v2.recovery)

		})
	}
}

// Drive the real UI selector, channel switch, stale refresh/reconnect and
// portal return on default V2 shells. Existing fixture checks exact
// authoritative owner/checkpoint and no gameplay mutation.
func TestFEEL01DefaultV2TownPortalRealTCP(t *testing.T) {
	t.Setenv("COZY_MMO_MOVEMENT_V1", "")
	f := newTownWireFixture(t)
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	for _, g := range q.shells {
		g.configureMMOMovementRollout()
	}
	for q.err == nil && q.phase != 15 {
		q.step()
		if q.phase == 3 {
			for _, g := range q.shells {
				if townWireModeReady(g, "town-001") && !g.town.frame.HasPrediction {
					t.Fatal("town default not V2")
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
	if _, ok := q.shells[1].movement.socket.LatestFarmPrediction(); !ok {
		t.Fatal("returned farm not V2")
	}
	if !q.shells[0].town.frame.HasPrediction {
		t.Fatal("town survivor not V2")
	}
	// No predicted feet authorize a portal; q.step uses townCanReturn.
}
