//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

type nativeViewWire struct {
	mu                 sync.Mutex
	headers            []string
	f                  client.Farm
	next               *client.Farm
	ready              bool
	bound              bool
	unauthorized       bool
	token, replacement string
	blocked, canceled  chan struct{}
}

func (w *nativeViewWire) count() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.headers) }
func (w *nativeViewWire) serve(dst http.ResponseWriter, req *http.Request) {
	w.mu.Lock()
	token := req.Header.Get(protocol.FarmViewHeader)
	w.headers = append(w.headers, token)
	if w.blocked != nil {
		started, canceled := w.blocked, w.canceled
		w.blocked, w.canceled = nil, nil
		w.mu.Unlock()
		close(started)
		<-req.Context().Done()
		close(canceled)
		return
	}
	defer w.mu.Unlock()
	if w.unauthorized {
		dst.WriteHeader(401)
		return
	}
	if w.next != nil {
		w.f = *w.next
		w.next = nil
		w.token = w.replacement
		dst.Header().Set(protocol.FarmViewHeader, w.token)
		json.NewEncoder(dst).Encode(w.f)
		return
	}
	w.f.ServerTime = w.f.ServerTime.Add(time.Second)
	w.f.NatureReady = w.ready
	w.f.ModeCommandsBound = w.bound
	dst.Header().Set(protocol.FarmViewHeader, w.token)
	if token == w.token {
		json.NewEncoder(dst).Encode(protocol.FarmUnchangedResponse{Unchanged: true, NatureReady: w.ready, ModeCommandsBound: w.bound, FarmID: w.f.FarmID, SchemaVersion: w.f.SchemaVersion, Revision: w.f.Revision, ServerTime: w.f.ServerTime, LastSimulatedAt: w.f.LastSimulatedAt})
	} else {
		json.NewEncoder(dst).Encode(w.f)
	}
}
func nativeViewFixture(t *testing.T) (*mmoShell, *nativeViewWire, time.Time) {
	return nativeViewFixtureWithMovement(t, serveMovementWitness)
}

func nativeViewFixtureWithMovement(t *testing.T, movement func(http.ResponseWriter, *http.Request, *r.State, int64, <-chan struct{})) (*mmoShell, *nativeViewWire, time.Time) {
	t.Helper()
	f := mmoTestSnapshot(t)
	state, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal(err)
	}
	access, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	token, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	a := client.Auth{Account: client.Account{ID: "qa", Username: "tester"}, FarmID: f.FarmID, AccessToken: access, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
	wire := &nativeViewWire{f: f, token: token, replacement: replacement, ready: true}
	disconnect := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteFarm:
			wire.serve(w, req)
		case protocol.RouteFarmWS:
			movement(w, req, state, f.Revision, disconnect)
		default:
			t.Error("unexpected periodic endpoint", req.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	h, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := h.OpenFarmSocket(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(socket.Close)
	preview := &riverGame{s: state}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoWorldView:        mmoWorldView{loaded: client.Loaded{Profile: client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: f}, preview: preview, cachedPreview: preview, lastRevision: f.Revision, hasRevision: true},
		mmoNetwork:          mmoNetwork{api: h},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true, socket: socket}},
	}
	p, ok := socket.LatestPose()
	if !ok {
		t.Fatal("pose")
	}
	g.acceptFarmPose(p)
	return g, wire, time.Now()
}

// The fused native stop witness is stricter than a stationary pose: a
// heartbeat may be outstanding between actual TCP frames. Wait for the real
// STOP ACK in deterministic idle test setup, rather than treating a benign
// in-flight heartbeat as a gameplay regression.
func waitViewTestStopped(g *mmoShell) {
	if g.movement.socket == nil {
		return
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := g.movement.socket.StoppedWitness(); ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
}
func viewTick(g *mmoShell, now time.Time, idle bool) {
	if idle {
		waitViewTestStopped(g)
	}
	// Synthetic monotonic schedule only. Real socket is connected and current;
	// production m.at is updated from each live pose by advanceFarmMovement.
	g.movement.at = now
	g.tickMMOFarmView(now, idle)
}
func viewFinish(t *testing.T, g *mmoShell, now time.Time) {
	t.Helper()
	if g.pending == nil {
		t.Fatal("no view request")
	}
	select {
	case out := <-g.pending.done:
		g.pending.cancel()
		g.pending = nil
		waitViewTestStopped(g)
		g.movement.at = now
		g.finishMMOFarmView(out.(*mmoFarmViewResult), now)
	case <-time.After(4 * time.Second):
		t.Fatal("view timeout")
	}
}
func TestMMOFarmViewIdleScheduleAndImmutableUnchanged(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	original := g.preview.s
	raw := bytes.Clone(g.loaded.Farm.Snapshot)
	stateBytes, _ := json.Marshal(original)
	g.commands.kind = protocol.CommandHarvest
	g.focus = 1
	g.notice = "retained notice"
	// Stable 20 s, no GET on a gesture or merely elapsed wall time before idle.
	viewTick(g, now, true)
	viewTick(g, now.Add(19*time.Second), true)
	viewTick(g, now.Add(20*time.Second), false)
	viewTick(g, now.Add(21*time.Second), true)
	viewTick(g, now.Add(40*time.Second), true)
	if g.pending != nil || w.count() != 0 {
		t.Fatal("premature read")
	}
	first := now.Add(41 * time.Second)
	viewTick(g, first, true)
	viewTick(g, first, true)
	viewFinish(t, g, first)
	if g.farmView.proof == nil || w.count() != 1 || g.preview.s != original || !g.loaded.Farm.NatureReady || g.notice != "retained notice" {
		t.Fatal("full init changed presentation")
	}
	w.mu.Lock()
	w.ready = false
	w.mu.Unlock()
	second := first.Add(mmoFarmViewInterval)
	viewTick(g, second.Add(-time.Millisecond), true)
	if g.pending != nil {
		t.Fatal("early second")
	}
	viewTick(g, second, true)
	viewFinish(t, g, second)
	after, _ := json.Marshal(g.preview.s)
	if w.count() != 2 || g.preview.s != original || !bytes.Equal(raw, g.loaded.Farm.Snapshot) || !bytes.Equal(stateBytes, after) || g.loaded.Farm.NatureReady || g.commands.kind != protocol.CommandHarvest || g.focus != 1 || g.lastRevision != 1 || !g.loaded.Farm.ServerTime.Equal(w.f.ServerTime) || g.farmView.proof == nil {
		t.Fatal("unchanged mutated state, floor or UI")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.headers[0] != "init" || w.headers[1] != w.token {
		t.Fatal("not conditional")
	}
}
func TestMMOFarmViewSameRevisionDriftAndStaleFocus(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	viewTick(g, now, true)
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	old := g.preview.s
	changed := *old
	changed.Coins += 100
	raw, err := json.Marshal(&changed)
	if err != nil {
		t.Fatal(err)
	}
	f := g.loaded.Farm
	f.Snapshot = raw
	f.ServerTime = f.ServerTime.Add(time.Second)
	if _, err := decodeMMOFarm(f); err != nil {
		t.Fatal("drift fixture", err)
	}
	w.mu.Lock()
	w.next = &f
	w.mu.Unlock()
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	if g.preview.s == old || g.preview.s.Coins != changed.Coins || g.loaded.Farm.Revision != f.Revision || g.farmView.proof != nil || g.movement.socket != nil || g.pending == nil {
		t.Fatal("same revision drift ignored or old movement lease reused")
	}
	pollCommandQA(t, g)
	defer g.closeFarmMovement()
	if g.movement.socket == nil {
		t.Fatal("fresh movement lease missing")
	}
	// New lease requires a fresh init after the next 20 seconds.
	viewTick(g, now, true)
	owner := g.preview.s
	clock := g.loaded.Farm.ServerTime
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	// Focus loss before result application invalidates current proof and
	// request identity, even if server already prepared unchanged response.
	g.mmoFocusInput(false, false, false)
	if g.pending != nil {
		t.Fatal("focus did not cancel idle GET")
	}
	g.prePollMMOFarmView(now, false)
	if g.preview.s != owner || !g.loaded.Farm.ServerTime.Equal(clock) || g.farmView.proof != nil {
		t.Fatal("stale focus applied")
	}
	g.inputFocusBlocked = false
	g.acknowledgedFloor = map[mmoCommandOwner]int64{g.commandOwner(): f.Revision + 1}
	viewTick(g, now.Add(30*time.Second), true)
	if g.pending != nil || g.farmView.proof != nil {
		t.Fatal("receipt floor allowed periodic proof")
	}
}
func TestMMOFarmViewUnauthorizedDoesNotRefreshOrRetainProof(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	viewTick(g, now, true)
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	w.mu.Lock()
	w.unauthorized = true
	w.mu.Unlock()
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	if g.preview != nil || g.movement.socket != nil || g.farmView.proof != nil || g.auth.AccessToken == "" || w.count() != 2 {
		t.Fatal("401 recovery not explicit")
	}
	viewTick(g, now.Add(time.Minute), true)
	if g.pending != nil {
		t.Fatal("hidden retry")
	}
}

func TestMMOFarmViewFullDueMinuteAndRaisedFloor(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	viewTick(g, now, true)
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	old := g.preview.s
	f := g.loaded.Farm
	// Real domain catch-up performed by the synthetic server fixture.
	// Native code only receives and installs the validated result.
	observed := f.LastSimulatedAt.Add(time.Minute)
	synced, err := domain.Sync(context.Background(), domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Snapshot}, observed)
	if err != nil || !synced.Changed {
		t.Fatal("server sync fixture", err)
	}
	f.Revision++
	f.LastSimulatedAt = synced.Farm.LastSimulatedAt
	f.ServerTime = observed
	f.Snapshot = synced.Farm.Data
	next, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal("due fixture", err)
	}
	w.mu.Lock()
	w.next = &f
	w.mu.Unlock()
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	if g.preview.s == old || g.preview.s.Coins != next.Coins || g.lastRevision != f.Revision || !g.loaded.Farm.LastSimulatedAt.Equal(f.LastSimulatedAt) || g.farmMovementReady() {
		t.Fatal("due full not installed or stale pose unlocked")
	}
	// Server's live pose does not confirm this revision in this synthetic
	// fixture, so another idle GET must not bypass movement gate.
	viewTick(g, now.Add(time.Minute), true)
	if g.pending != nil || w.count() != 2 {
		t.Fatal("read while waiting for current live pose")
	}
}

func TestMMOFarmViewInFlightNewFloorRejectsUnchanged(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	viewTick(g, now, true)
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	viewFinish(t, g, now)
	clock := g.loaded.Farm.ServerTime
	owner := g.preview.s
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	// A newer authoritative floor observed between request and result cannot
	// be cleared or satisfied by a same-revision unchanged response.
	g.acknowledgedFloor = map[mmoCommandOwner]int64{g.commandOwner(): g.lastRevision + 1}
	viewFinish(t, g, now)
	if g.farmView.proof != nil || g.preview.s != owner || !g.loaded.Farm.ServerTime.Equal(clock) || g.acknowledgedFloor[g.commandOwner()] != g.lastRevision+1 || w.count() != 2 {
		t.Fatal("old unchanged advanced or cleared new floor")
	}
}

func TestMMOFarmViewBlockedHTTPForegroundPreempts(t *testing.T) {
	for _, gesture := range []string{"motion", "selection", "focus"} {
		t.Run(gesture, func(t *testing.T) {
			g, w, now := nativeViewFixture(t)
			defer g.interruptMMOFarmView()
			original, clock := g.preview.s, g.loaded.Farm.ServerTime
			started, canceled := make(chan struct{}), make(chan struct{})
			w.mu.Lock()
			w.blocked, w.canceled = started, canceled
			w.mu.Unlock()
			viewTick(g, now, true)
			now = now.Add(mmoFarmViewInterval)
			viewTick(g, now, true)
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("HTTP never started")
			}
			old := g.pending
			epoch := g.farmView.epoch
			// This is the actual pre-poll gate invoked from Update before
			// movement or foreground selection. No simulated GUI claims.
			g.prePollMMOFarmView(now, false)
			if gesture == "focus" {
				g.mmoFocusInput(false, false, false)
			}
			if g.pending != nil || g.farmView.retired != old || g.farmView.epoch == epoch || g.farmView.proof != nil {
				t.Fatal("blocked read not canceled/detached")
			}
			if gesture == "motion" {
				before, _ := g.movement.socket.LatestPose()
				if !g.movement.socket.SetDirection(protocol.DirectionRight) {
					t.Fatal("motion not dispatched")
				}
				deadline := time.After(time.Second)
				for {
					p, ok := g.movement.socket.LatestPose()
					if ok && p.AckSeq > before.AckSeq {
						break
					}
					select {
					case <-deadline:
						t.Fatal("real WS did not ACK motion")
					case <-time.After(time.Millisecond):
					}
				}
				g.movement.socket.SetDirection(protocol.DirectionStop)
			}
			if gesture != "focus" {
				// Foreground dispatcher can execute in the same frame; no
				// need to wait for the canceled transport worker.
				fired := make(chan struct{})
				g.start(func(context.Context) mmoResult { close(fired); return mmoSnapshotResult{} })
				select {
				case <-fired:
				case <-time.After(time.Second):
					t.Fatal("foreground swallowed by GET")
				}
				<-g.pending.done
				g.pending.cancel()
				g.pending = nil
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("HTTP cancellation did not arrive")
			}
			// Polling must never install the retired result or launch a
			// duplicate periodic request; restart a full idle interval.
			g.poll()
			g.inputFocusBlocked = false
			viewTick(g, now.Add(time.Second), true)
			if g.preview.s != original || !g.loaded.Farm.ServerTime.Equal(clock) || g.pending != nil || w.count() != 1 {
				t.Fatal("stale read applied or duplicate GET")
			}
		})
	}
}
func TestMMOFarmViewQueuedFullCannotApplyOnGesture(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	old := g.preview.s
	f := g.loaded.Farm
	changed := *old
	changed.Coins += 100
	f.ServerTime = f.ServerTime.Add(time.Second)
	raw, err := json.Marshal(&changed)
	if err != nil {
		t.Fatal(err)
	}
	f.Snapshot = raw
	w.mu.Lock()
	w.next = &f
	w.mu.Unlock()
	viewTick(g, now, true)
	now = now.Add(mmoFarmViewInterval)
	viewTick(g, now, true)
	deadline := time.After(time.Second)
	for len(g.pending.done) == 0 {
		select {
		case <-deadline:
			t.Fatal("full response never buffered")
		case <-time.After(time.Millisecond):
		}
	}
	// A valid changed full is already queued, but fresh physical input wins.
	g.prePollMMOFarmView(now, false)
	g.poll()
	if g.preview.s != old || g.loaded.Farm.ServerTime.Equal(f.ServerTime) || g.farmView.proof != nil || g.pending != nil {
		t.Fatal("queued response applied over fresh gesture")
	}
	g.prePollMMOFarmView(now, false) // drain the buffered retired completion
	if g.farmView.retired != nil || w.count() != 1 {
		t.Fatal("retired completion not drained")
	}
}
func TestMMOFarmViewModalBlocksPeriodic(t *testing.T) {
	g, w, now := nativeViewFixture(t)
	g.shipping.open = true
	viewTick(g, now, true)
	viewTick(g, now.Add(time.Minute), true)
	g.shipping.open = false
	g.preview.fishing.selected = true
	viewTick(g, now.Add(2*time.Minute), true)
	viewTick(g, now.Add(3*time.Minute), true)
	g.preview.fishing.selected = false
	g.building.open = true
	viewTick(g, now.Add(4*time.Minute), true)
	viewTick(g, now.Add(5*time.Minute), true)
	g.building.open = false
	g.refillAnomalies = map[mmoCommandOwner]mmoRefillAnomaly{g.commandOwner(): {}}
	viewTick(g, now.Add(6*time.Minute), true)
	viewTick(g, now.Add(7*time.Minute), true)
	if g.pending != nil || w.count() != 0 {
		t.Fatal("modal or fishing allowed periodic GET")
	}
}

func TestMMOFarmViewCapabilityDowngradeClearsProof(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		t.Run(fmt.Sprint("fullFallback=", fallback), func(t *testing.T) {
			g, w, now := nativeViewFixture(t)
			old := g.preview.s
			g.loaded.Farm.ModeCommandsBound = true
			w.mu.Lock()
			w.f.ModeCommandsBound = true
			w.bound = true
			w.mu.Unlock()
			viewTick(g, now, true)
			now = now.Add(mmoFarmViewInterval)
			viewTick(g, now, true)
			viewFinish(t, g, now)
			if g.farmView.proof == nil || !g.loaded.Farm.ModeCommandsBound {
				t.Fatal("verified capability missing")
			}
			w.mu.Lock()
			w.bound = false
			if fallback {
				next := w.f
				next.ModeCommandsBound = false // legacy full omission defaults to false
				next.ServerTime = next.ServerTime.Add(time.Second)
				w.next = &next
			}
			w.mu.Unlock()
			now = now.Add(mmoFarmViewInterval)
			viewTick(g, now, true)
			viewFinish(t, g, now)
			// The actual D1 sender reads this exact verified flag; a stale
			// true cannot remain even when validated snapshot pointer/bytes
			// and revision are unchanged, and no previous proof is retained.
			if g.loaded.Farm.ModeCommandsBound || g.farmView.proof != nil || g.preview.s != old || g.lastRevision != 1 {
				t.Fatal("capability downgrade not applied atomically")
			}
			// Exact fused D1 sender checks the current false capability before
			// either transport or intent creation. Assert no fresh command.
			q, e := client.NewNonToolCommand(g.loaded.Farm.Revision, protocol.CommandBuildAcquire, protocol.BuildAcquirePayload{Kind: 9, Craft: false})
			if e != nil {
				t.Fatal(e)
			}
			g.sendFarmCommand(q)
			if g.pending != nil || g.tracker.unresolved(g.commandOwner()) || g.notice != "Server chưa xác nhận lệnh theo phiên di chuyển. Chờ tự xác minh quyền thao tác." {
				t.Fatal("fresh command after capability downgrade")
			}

			now = now.Add(mmoFarmViewInterval)
			viewTick(g, now, true)
			viewFinish(t, g, now)
			w.mu.Lock()
			defer w.mu.Unlock()
			if len(w.headers) != 3 || w.headers[2] != "init" || g.loaded.Farm.ModeCommandsBound {
				t.Fatal("old capability proof reused")
			}
		})
	}
}

// Keep sending fresh poses while an actual Stop retry ACK is held.
// The ceiling may ACK only a real received earlier sequence.
func serveIdleViewACKLatch(hold *atomic.Bool, ceiling, seen *atomic.Uint64) func(http.ResponseWriter, *http.Request, *r.State, int64, <-chan struct{}) {
	return func(w http.ResponseWriter, req *http.Request, st *r.State, rev int64, disconnect <-chan struct{}) {
		conn, err := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithCancel(req.Context())
		defer cancel()
		input := make(chan protocol.MoveRequest, 2)
		go func() {
			for {
				kind, raw, e := conn.Read(ctx)
				if e != nil || kind != websocket.MessageText {
					cancel()
					return
				}
				q, e := protocol.DecodeMove(raw)
				if e != nil {
					cancel()
					return
				}
				select {
				case input <- q:
				case <-ctx.Done():
					return
				}
			}
		}()
		p := client.FarmPose{Type: "farm_pose", Generation: 7, Revision: rev, ServerTick: 1, X: st.Player.X, Y: st.Player.Y, Facing: protocol.DirectionDown}
		write := func() bool { raw, _ := json.Marshal(p); return conn.Write(ctx, websocket.MessageText, raw) == nil }
		if !write() {
			return
		}
		var last uint64
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-disconnect:
				return
			case q := <-input:
				if q.Seq > last {
					last = q.Seq
					seen.Store(last)
				}
			case <-tick.C:
				p.ServerTick++
				if !hold.Load() {
					p.AckSeq = last
				} else if cap := ceiling.Load(); cap > p.AckSeq {
					p.AckSeq = min(last, cap)
				}
				if !write() {
					return
				}
			}
		}
	}
}

// An ACKed idle Stop is now silent. Exercise the remaining real retry
// window instead: the test server keeps the actor stationary, receives a
// movement attempt and Stop, withholds the Stop ACK until one retry has
// arrived, then ACKs only the first Stop. No fabricated seq or pose.
func createStopRetryACKGap(t *testing.T, socket *client.FarmSocket, hold *atomic.Bool, ceiling, seen *atomic.Uint64) {
	t.Helper()
	p, _, ok := socket.StoppedWitness()
	if !ok {
		t.Fatal("test must begin from strict Stop")
	}
	ceiling.Store(0)
	hold.Store(true)
	waitSeq := func(after uint64) uint64 {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if seq := seen.Load(); seq > after {
				return seq
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("expected actual input packet after", after)
		return 0
	}
	if !socket.SetDirection(protocol.DirectionDown) {
		t.Fatal("test movement attempt")
	}
	move := waitSeq(p.AckSeq)
	if !socket.SetDirection(protocol.DirectionStop) {
		t.Fatal("test Stop")
	}
	firstStop := waitSeq(move)
	_ = waitSeq(firstStop)
	ceiling.Store(firstStop)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, _, strict := socket.StoppedWitness()
		advisory, _, safe := socket.IdleReadScheduleWitness()
		if !strict && safe && advisory.AckSeq == firstStop {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("expected real first Stop ACK with later retry outstanding")
}

func awaitIdleACK(t *testing.T, g *mmoShell, wantStrict bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, _, strict := g.movement.socket.StoppedWitness()
		_, _, advisory := g.movement.socket.IdleReadScheduleWitness()
		if advisory && strict == wantStrict {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("expected strict ACK state", wantStrict)
}
func TestMMOFarmViewRepeatedStopKeepsDeadlineAndDefersInstall(t *testing.T) {
	var hold atomic.Bool
	var ceiling, seen atomic.Uint64
	g, w, now := nativeViewFixtureWithMovement(t, serveIdleViewACKLatch(&hold, &ceiling, &seen))
	tick := func() { g.movement.at = time.Now(); g.tickMMOFarmView(g.movement.at, true) }
	poll := func() { g.movement.at = time.Now(); g.prePollMMOFarmView(g.movement.at, true); g.poll() }
	awaitIdleACK(t, g, true)
	tick()
	originalDeadline := g.farmView.next
	if originalDeadline.IsZero() || originalDeadline.Before(now.Add(19*time.Second)) {
		t.Fatal("no 20s timer")
	}
	createStopRetryACKGap(t, g.movement.socket, &hold, &ceiling, &seen)
	awaitIdleACK(t, g, false)
	tick()
	if g.farmView.next != originalDeadline || g.pending != nil {
		t.Fatal("heartbeat reset timer or sent early")
	}
	g.farmView.next = time.Now().Add(-time.Millisecond)
	due := g.farmView.next
	tick()
	if g.pending != nil || g.farmView.next != due || w.count() != 0 {
		t.Fatal("dispatched without strict Stop or lost due timer")
	}
	hold.Store(false)
	awaitIdleACK(t, g, true)
	tick()
	if g.pending == nil {
		t.Fatal("no GET at recovered strict ACK")
	}
	// Buffer a real completed HTTP response, then create another Stop gap.
	deadline := time.Now().Add(time.Second)
	for len(g.pending.done) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(g.pending.done) == 0 {
		t.Fatal("response never buffered")
	}
	original := g.preview.s
	oldClock := g.loaded.Farm.ServerTime
	createStopRetryACKGap(t, g.movement.socket, &hold, &ceiling, &seen)
	awaitIdleACK(t, g, false)
	pending := g.pending
	poll()
	if g.pending != pending || g.preview.s != original || !g.loaded.Farm.ServerTime.Equal(oldClock) || g.farmView.proof != nil {
		t.Fatal("pending keepalive applied/dropped result")
	}
	hold.Store(false)
	awaitIdleACK(t, g, true)
	poll()
	if g.pending != nil || g.preview.s != original || g.farmView.proof == nil || g.loaded.Farm.ServerTime.Equal(oldClock) || w.count() != 1 {
		t.Fatal("full response not accepted at exact ACK")
	}
	g.farmView.next = time.Now().Add(-time.Millisecond)
	tick()
	viewFinish(t, g, time.Now())
	if w.count() != 2 || g.preview.s != original || g.farmView.proof == nil {
		t.Fatal("second GET or proof lost")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.headers[0] != "init" || w.headers[1] != w.token {
		t.Fatal("expected exactly one full and one conditional")
	}
}
func TestMMOFarmViewStaleStopAndMotionInvalidateTimer(t *testing.T) {
	var hold atomic.Bool
	var ceiling, seen atomic.Uint64
	g, w, _ := nativeViewFixtureWithMovement(t, serveIdleViewACKLatch(&hold, &ceiling, &seen))
	tick := func() { g.movement.at = time.Now(); g.tickMMOFarmView(g.movement.at, true) }
	awaitIdleACK(t, g, true)
	tick()
	createStopRetryACKGap(t, g.movement.socket, &hold, &ceiling, &seen)
	awaitIdleACK(t, g, false)
	tick()
	g.farmView.ackWaitSince = time.Now().Add(-2 * mmoFarmViewPoseFreshness)
	tick()
	if !g.farmView.next.IsZero() || g.pending != nil || w.count() != 0 {
		t.Fatal("stale ACK retained or dispatched")
	}
	hold.Store(false)
	awaitIdleACK(t, g, true)
	tick()
	if g.farmView.next.IsZero() {
		t.Fatal("fresh stop failed to reschedule")
	}
	if !g.movement.socket.SetDirection(protocol.DirectionRight) {
		t.Fatal("could not request motion")
	}
	tick()
	if !g.farmView.next.IsZero() || g.pending != nil || w.count() != 0 {
		t.Fatal("motion did not invalidate idle timer")
	}
}

// A genuinely stale ACK or closed socket must retire a buffered full result;
// recovery never applies it after a later ACK or starts a duplicate GET.
func TestMMOFarmViewStaleACKOrDisconnectRetiresBufferedResult(t *testing.T) {
	for _, closeSocket := range []bool{false, true} {
		t.Run(fmt.Sprint("disconnect=", closeSocket), func(t *testing.T) {
			var hold atomic.Bool
			var ceiling, seen atomic.Uint64
			g, w, _ := nativeViewFixtureWithMovement(t, serveIdleViewACKLatch(&hold, &ceiling, &seen))
			tick := func() { g.movement.at = time.Now(); g.tickMMOFarmView(g.movement.at, true) }
			awaitIdleACK(t, g, true)
			tick()
			g.farmView.next = time.Now().Add(-time.Millisecond)
			tick()
			if g.pending == nil {
				t.Fatal("GET not started")
			}
			deadline := time.Now().Add(time.Second)
			for len(g.pending.done) == 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if len(g.pending.done) == 0 {
				t.Fatal("response not buffered")
			}
			owner, clock, pending := g.preview.s, g.loaded.Farm.ServerTime, g.pending
			createStopRetryACKGap(t, g.movement.socket, &hold, &ceiling, &seen)
			awaitIdleACK(t, g, false)
			g.movement.at = time.Now()
			g.prePollMMOFarmView(g.movement.at, true)
			if g.pending != pending {
				t.Fatal("premature cancel")
			}
			if closeSocket {
				g.movement.socket.Close()
			} else {
				g.farmView.ackWaitSince = time.Now().Add(-2 * mmoFarmViewPoseFreshness)
			}
			g.movement.at = time.Now()
			g.prePollMMOFarmView(g.movement.at, true)
			g.poll()
			if g.pending != nil || g.preview.s != owner || !g.loaded.Farm.ServerTime.Equal(clock) || g.farmView.proof != nil || w.count() != 1 {
				t.Fatal("stale result applied, retained or duplicated")
			}
			hold.Store(false)
			if !closeSocket {
				awaitIdleACK(t, g, true)
				tick()
				if g.pending != nil || w.count() != 1 || g.farmView.next.Before(time.Now().Add(19*time.Second)) {
					t.Fatal("no fresh idle interval after stale ACK")
				}
			}
		})
	}
}
