//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Authored dry pond bank, QA-only spawn; real production room collision.
type nativeFishPondNav struct{ town.RiverNavigator }

func (nativeFishPondNav) Spawn() world.Vec { p := r.At(32, 119).Center(); p.Y += 5; return p }

type nativeFishPost struct {
	req  protocol.FishingActionRequest
	gen  string
	code int
	raw  []byte
}

// Block a genuine owned GET inside repository read, while the production
// account gate is held. Status must receive the real server UNAVAILABLE
// rather than an artificial timeout; release the read before retrying.
type nativeFishReadBarrier struct{ entered, release chan struct{} }
type nativeFishGateRepo struct {
	*nativeBoundRepo
	barrierMu sync.Mutex
	barrier   *nativeFishReadBarrier
}

func (r *nativeFishGateRepo) armRead() *nativeFishReadBarrier {
	r.barrierMu.Lock()
	defer r.barrierMu.Unlock()
	b := &nativeFishReadBarrier{make(chan struct{}), make(chan struct{})}
	r.barrier = b
	return b
}
func (r *nativeFishGateRepo) GetFarm(ctx context.Context, owner, id string) (storage.Snapshot, error) {
	r.barrierMu.Lock()
	b := r.barrier
	r.barrier = nil
	r.barrierMu.Unlock()
	if b != nil {
		close(b.entered)
		select {
		case <-b.release:
		case <-ctx.Done():
			return storage.Snapshot{}, ctx.Err()
		}
	}
	return r.nativeBoundRepo.GetFarm(ctx, owner, id)
}

type nativeFishHTTPFault struct {
	status int
	code   protocol.ErrorCode
}
type nativeFishStatusPost struct {
	handle protocol.FishingHandleRequest
	gen    string
	status int
	at     time.Time
}
type nativeFishStartAck struct {
	handle protocol.FishingHandleRequest
	rev    int64
	gen    string
}
type nativeFishClosePost struct {
	handle protocol.FishingHandleRequest
	gen    string
	status int
	at     time.Time
}
type nativeFishFault struct {
	handler                              http.Handler
	mu                                   sync.Mutex
	loseClaim                            bool
	claims                               []nativeFishPost
	startEntered                         chan int
	startRelease                         chan struct{}
	holdStart                            bool
	preflightEntered                     chan struct{}
	preflightRelease                     chan struct{}
	holdPreflight                        bool
	starts, inputs, refreshes            int
	statusFaults                         []nativeFishHTTPFault
	inputFault                           *nativeFishHTTPFault
	statuses                             []nativeFishStatusPost
	nextStartReads                       []nativeFishHTTPFault
	postStartReads                       []nativeFishHTTPFault
	nextStartStale, postStartStale       bool
	nextStartHoldRead, postStartHoldRead bool
	postReadEntered, postReadRelease     chan struct{}
	startAcks                            []nativeFishStartAck
	closes                               []nativeFishClosePost
	closeFaults                          []nativeFishHTTPFault
	readFaultHits, staleReadHits         int
}

func (f *nativeFishFault) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	if q.URL.Path == protocol.RouteRefresh && q.Method == http.MethodPost {
		f.mu.Lock()
		f.refreshes++
		f.mu.Unlock()
	}
	if q.URL.Path == protocol.RouteFarm && q.Method == http.MethodGet {
		f.mu.Lock()
		hold := f.holdPreflight
		f.holdPreflight = false
		holdPost := f.postStartHoldRead
		f.postStartHoldRead = false
		var fault *nativeFishHTTPFault
		if len(f.postStartReads) > 0 {
			v := f.postStartReads[0]
			f.postStartReads = f.postStartReads[1:]
			fault = &v
		}
		stale := f.postStartStale
		f.postStartStale = false
		f.mu.Unlock()
		if hold {
			close(f.preflightEntered)
			select {
			case <-f.preflightRelease:
			case <-q.Context().Done():
				return
			}
		}
		if holdPost {
			close(f.postReadEntered)
			select {
			case <-f.postReadRelease:
			case <-q.Context().Done():
				return
			}
		}
		if fault != nil {
			f.mu.Lock()
			f.readFaultHits++
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(fault.status)
			_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(fault.code))
			return
		}
		if stale {
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, nativeFarmFaultIdentity(q))
			if rec.Code == 200 {
				var data protocol.FarmResponse
				if json.Unmarshal(rec.Body.Bytes(), &data) == nil && data.Revision > 0 {
					data.Revision--
					f.mu.Lock()
					f.staleReadHits++
					f.mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(data)
					return
				}
			}
			if rec.Code == 503 || rec.Code == 429 {
				f.mu.Lock()
				f.postStartStale = true
				f.mu.Unlock()
			}
			copyNativeBoundResponse(w, rec, nil)
			return
		}
	}
	if q.URL.Path == protocol.RouteFishingStart && q.Method == http.MethodPost {
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, q)
		f.mu.Lock()
		f.starts++
		if rec.Code == 200 {
			var ack struct {
				Receipt struct {
					Revision int64 `json:"revision"`
				} `json:"receipt"`
				Handle *protocol.FishingHandleRequest `json:"handle"`
			}
			if json.Unmarshal(rec.Body.Bytes(), &ack) == nil && ack.Handle != nil {
				f.startAcks = append(f.startAcks, nativeFishStartAck{*ack.Handle, ack.Receipt.Revision, q.Header.Get(protocol.TownGenerationHeader)})
				f.postStartReads = append([]nativeFishHTTPFault(nil), f.nextStartReads...)
				f.nextStartReads = nil
				f.postStartStale = f.nextStartStale
				f.nextStartStale = false
				f.postStartHoldRead = f.nextStartHoldRead
				f.nextStartHoldRead = false
			}
		}
		hold := f.holdStart
		f.holdStart = false
		f.mu.Unlock()
		if hold {
			f.startEntered <- rec.Code
			select {
			case <-f.startRelease:
			case <-q.Context().Done():
				return
			}
		}
		copyNativeBoundResponse(w, rec, nil)
		return
	}
	if q.URL.Path == protocol.RouteFishingClose && q.Method == http.MethodPost {
		b, e := io.ReadAll(io.LimitReader(q.Body, 8193))
		if e != nil {
			w.WriteHeader(500)
			return
		}
		q.Body = io.NopCloser(bytes.NewReader(b))
		var handle protocol.FishingHandleRequest
		_ = json.Unmarshal(b, &handle)
		f.mu.Lock()
		var fault *nativeFishHTTPFault
		if len(f.closeFaults) > 0 {
			v := f.closeFaults[0]
			f.closeFaults = f.closeFaults[1:]
			fault = &v
		}
		f.mu.Unlock()
		rec := httptest.NewRecorder()
		if fault != nil {
			rec.Header().Set("Content-Type", "application/json")
			rec.WriteHeader(fault.status)
			_ = json.NewEncoder(rec).Encode(protocol.ErrorEnvelope(fault.code))
		} else {
			f.handler.ServeHTTP(rec, q)
		}
		f.mu.Lock()
		f.closes = append(f.closes, nativeFishClosePost{handle, q.Header.Get(protocol.TownGenerationHeader), rec.Code, time.Now()})
		f.mu.Unlock()
		copyNativeBoundResponse(w, rec, nil)
		return
	}
	if q.URL.Path == protocol.RouteFishingStatus && q.Method == http.MethodPost {
		b, e := io.ReadAll(io.LimitReader(q.Body, 8193))
		if e != nil {
			w.WriteHeader(500)
			return
		}
		q.Body = io.NopCloser(bytes.NewReader(b))
		var handle protocol.FishingHandleRequest
		_ = json.Unmarshal(b, &handle)
		f.mu.Lock()
		var fault *nativeFishHTTPFault
		if len(f.statusFaults) > 0 {
			v := f.statusFaults[0]
			f.statusFaults = f.statusFaults[1:]
			fault = &v
		}
		f.mu.Unlock()
		rec := httptest.NewRecorder()
		if fault != nil {
			rec.Header().Set("Content-Type", "application/json")
			rec.WriteHeader(fault.status)
			_ = json.NewEncoder(rec).Encode(protocol.ErrorEnvelope(fault.code))
		} else {
			f.handler.ServeHTTP(rec, q)
		}
		f.mu.Lock()
		f.statuses = append(f.statuses, nativeFishStatusPost{handle, q.Header.Get(protocol.TownGenerationHeader), rec.Code, time.Now()})
		f.mu.Unlock()
		copyNativeBoundResponse(w, rec, nil)
		return
	}
	if q.URL.Path == protocol.RouteFishingInput && q.Method == http.MethodPost {
		f.mu.Lock()
		f.inputs++
		fault := f.inputFault
		f.inputFault = nil
		f.mu.Unlock()
		if fault != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(fault.status)
			_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(fault.code))
			return
		}
	}
	if q.URL.Path != protocol.RouteFishingAction || q.Method != http.MethodPost {
		f.handler.ServeHTTP(w, q)
		return
	}
	b, e := io.ReadAll(io.LimitReader(q.Body, 8193))
	if e != nil {
		w.WriteHeader(500)
		return
	}
	q.Body = io.NopCloser(bytes.NewReader(b))
	var action protocol.FishingActionRequest
	_ = json.Unmarshal(b, &action)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, q)
	f.mu.Lock()
	lost := action.Action == "claim" && rec.Code == 200 && f.loseClaim
	if action.Action == "claim" {
		f.claims = append(f.claims, nativeFishPost{action, q.Header.Get(protocol.TownGenerationHeader), rec.Code, bytes.Clone(rec.Body.Bytes())})
	}
	if lost {
		f.loseClaim = false
	}
	f.mu.Unlock()
	if lost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"QA lost ACK"}}`))
		return
	}
	copyNativeBoundResponse(w, rec, nil)
}

// Every actual cancellation request must be the same original handle
// and wire generation. Only recognized transient status codes may precede
// another attempt; include the observed production backoff between them.
func checkNativeFishCloseSequence(t *testing.T, ack nativeFishStartAck, posts []nativeFishClosePost) nativeFishClosePost {
	t.Helper()
	if len(posts) < 1 || len(posts) > fishCloseAttempts {
		t.Fatalf("exact close attempts %d", len(posts))
	}
	for i, p := range posts {
		if p.handle != ack.handle || p.gen != ack.gen || p.gen == "" {
			t.Fatal("close rebound old handle/generation")
		}
		if i < len(posts)-1 && p.status != 503 && p.status != 429 {
			t.Fatalf("nontransient Close%d retried", p.status)
		}
		if i > 0 && p.at.Sub(posts[i-1].at) < 90*time.Millisecond {
			t.Fatal("close retry skipped backoff")
		}
	}
	return posts[len(posts)-1]
}

// The production HTTP/WS handler and native shell methods execute the actual
// intro/start/input/status/claim. No renderer, physical key simulation, real
// saves, assets, remote host or PostgreSQL requirement.
func TestMMONativeFishingActualProductionServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	repo := &nativeFishGateRepo{nativeBoundRepo: &nativeBoundRepo{sessions: map[string]storage.Session{}, receipts: map[string]nativeBoundReceipt{}}}
	rooms, e := town.NewServiceChecked(nativeFishPondNav{})
	if e != nil {
		t.Fatal(e)
	}
	h, e := server.NewCadenceTownHTTP(ctx, repo, realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)), auth.ServiceOptions{}, rooms)
	if e != nil {
		t.Fatal(e)
	}
	faults := &nativeFishFault{handler: h, loseClaim: true, startEntered: make(chan int, 1), startRelease: make(chan struct{}), preflightEntered: make(chan struct{}), preflightRelease: make(chan struct{})}
	srv := httptest.NewServer(faults)
	defer func() {
		for _, ch := range []chan struct{}{faults.startRelease, faults.preflightRelease} {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		srv.Close()
		h.Close()
	}()
	api, e := client.New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	a, e := api.Register(ctx, "qa_native_fish", "qa-synthetic-passphrase-123")
	if e != nil {
		t.Fatal(e)
	}
	farm := currentNativeBoundFarm(t, ctx, api, a)
	defer farm.Close()
	joined, e := api.Join(ctx, a.AccessToken, "town-001")
	if e != nil {
		t.Fatal(e)
	}
	farm.Close()
	a, l, e := client.Fetch(ctx, api, a)
	if e != nil || !l.Farm.ModeCommandsBound {
		t.Fatal("capability", e)
	}
	state, e := decodeMMOFarm(l.Farm)
	if e != nil {
		t.Fatal(e)
	}
	g := &mmoShell{
		mmoSession:   mmoSession{auth: a},
		mmoWorldView: mmoWorldView{loaded: l, preview: &riverGame{s: state}, lastRevision: l.Farm.Revision, hasRevision: true},
		mmoNetwork:   mmoNetwork{api: api},
	}
	g.cachedPreview = g.preview
	defer g.cancel()
	c, frame := nativeBoundTownSocket(t, ctx, api, a, joined)
	defer c.Close()
	g.town = mmoTownRuntime{mode: "town", joined: joined, conn: c, frame: frame, hasFrame: true, panel: newRiverMMOTown(100, 100, nil), pump: &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}}
	refresh := func() {
		t.Helper()
		f, e := c.Read(ctx)
		if e != nil {
			t.Fatal(e)
		}
		g.town.frame = f
	}
	if e = c.SendDirection(ctx, protocol.DirectionUp); e != nil {
		t.Fatal(e)
	}
	for g.town.frame.Self.Facing != protocol.DirectionUp {
		refresh()
	}
	if e = c.SendDirection(ctx, protocol.DirectionStop); e != nil {
		t.Fatal(e)
	}
	for g.town.frame.Self.Motion != protocol.MotionIdle {
		refresh()
	}
	// Keep receiving actual server frames on the native update thread while
	// the asynchronous HTTP worker runs. Never mutate the loaded snapshot.
	await := func() {
		t.Helper()
		for g.pending != nil {
			refresh()
			g.poll()
		}
	}
	// Native Update polls workers every rendering frame, not at the
	// 10Hz network pose cadence. A status-only retry's 500ms deadline
	// must not be spent artificially waiting an extra WS frame after
	// each already-completed HTTP result. The test still refreshes real
	// authoritative self frames before each independent sequence.
	awaitStatus := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for g.pending != nil {
			g.poll()
			if g.pending == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("status completion timeout")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	open := func() {
		t.Helper()
		refresh()
		if !g.fishOpen() {
			t.Fatal("native open rejected", g.fishing.message)
		}
	}
	open()
	if g.fishing.confirm != "introduce" {
		t.Fatal("intro not offered at real pond")
	}
	base := g.loaded.Farm.Revision
	if !g.fishIntent("introduce", 0, true) {
		t.Fatal("intro not sent")
	}
	if g.loaded.Farm.Revision != base || g.preview.s.Fishing != nil {
		t.Fatal("optimistic intro")
	}
	await()
	if g.preview == nil || g.preview.s.Fishing == nil || g.loaded.Farm.Revision != base+1 {
		t.Fatal("intro not reconciled", g.fishing.message)
	}
	// Hold the owned preflight GET before the POST. Focus loss cancels
	// this unsent intent, with no start call or revision.
	faults.mu.Lock()
	faults.holdPreflight = true
	faults.mu.Unlock()
	g.fishing.mode = "easy"
	refresh()
	if !g.fishIntent("start", 0, false) {
		t.Fatal("preflight test did not dispatch")
	}
	select {
	case <-faults.preflightEntered:
	case <-ctx.Done():
		t.Fatal("preflight barrier timeout")
	}
	if !g.updateMMOFishing(false, time.Now()) || !g.fishing.closeRequested {
		t.Fatal("preflight focus ignored")
	}
	close(faults.preflightRelease)
	await()
	faults.mu.Lock()
	starts := faults.starts
	faults.mu.Unlock()
	if starts != 0 || g.loaded.Farm.Revision != base+1 || g.fishing.handle != nil {
		t.Fatal("canceled unsent cast POSTed", starts)
	}
	g.updateMMOFishing(false, time.Now())
	g.inputFocusBlocked = false
	g.town.requireNeutral = false
	open()
	// Explicit focus loss while a Start is retained must survive its result.
	// The false inputReady path avoids invoking physical GUI input.
	g.fishing.mode = "easy"
	refresh()
	faults.mu.Lock()
	faults.holdStart = true
	faults.mu.Unlock()
	if !g.fishIntent("start", 0, false) {
		t.Fatal("first cast not sent", g.fishing.message)
	}
	select {
	case code := <-faults.startEntered:
		if code != 200 {
			t.Fatal("actual start failed", code)
		}
	case <-ctx.Done():
		t.Fatal("start barrier timeout")
	}
	if !g.updateMMOFishing(false, time.Now()) || !g.fishing.closeRequested {
		t.Fatal("focus loss ignored during retained start")
	}
	close(faults.startRelease)
	await()
	if g.fishing.open || g.fishing.handle != nil || g.preview == nil {
		t.Fatal("late handle exposed or owned read missing after focus loss", g.notice)
	}
	faults.mu.Lock()
	acks, closes := append([]nativeFishStartAck(nil), faults.startAcks...), append([]nativeFishClosePost(nil), faults.closes...)
	faults.mu.Unlock()
	if len(acks) != 1 {
		t.Fatal("focus start ACK count", len(acks))
	}
	if finalClose := checkNativeFishCloseSequence(t, acks[0], closes); finalClose.status != 200 || g.acknowledgedFloor[g.commandOwner()] != acks[0].rev || g.loaded.Farm.Revision != acks[0].rev {
		t.Fatal("focus close provenance/floor", g.notice)
	}
	if v, _, err := g.preview.s.FishingStatus(); err != nil || v.Pending != nil {
		t.Fatal("focus cancellation produced speculative reward", err)
	}
	// A subsequent exact status query at the old handle must be a
	// recognized server rejection: the real Close dropped its slot.
	closedLease := client.FishingLease{}
	closedLease, generationOK := c.FishingModeLease()
	if !generationOK {
		t.Fatal("town lease lost")
	}
	_, closeStatusErr := api.FishingStatus(ctx, a.AccessToken, closedLease, acks[0].handle, acks[0].rev-1, "easy", nil)
	var closeHTTP *client.Error
	if !errors.As(closeStatusErr, &closeHTTP) || closeHTTP.Status != 403 || closeHTTP.Code != string(protocol.CodeForbidden) {
		t.Fatal("closed handle still accessible", closeStatusErr)
	}

	g.inputFocusBlocked = false
	g.town.requireNeutral = false
	// Exercise actual fresh casts against deterministic error envelopes.
	// These are all canceled before catching anything. Pacing leaves the
	// production owned-read limiter intact (3 reads per canceled cast).
	temporarilyUnavailable := nativeFishHTTPFault{503, protocol.CodeUnavailable}
	rateLimited := nativeFishHTTPFault{429, protocol.CodeRateLimited}
	statusTrial := func(name string, injected []nativeFishHTTPFault, focusCancel, inputFail bool) {
		t.Helper()
		time.Sleep(1250 * time.Millisecond)
		open()
		g.fishing.mode = "easy"
		faults.mu.Lock()
		startBefore, readFaultBefore, ackBefore := faults.starts, faults.readFaultHits, len(faults.startAcks)
		wantReadFault := 0
		if name == "persistent status unavailable" {
			faults.nextStartReads = []nativeFishHTTPFault{temporarilyUnavailable}
			wantReadFault = 1
		}
		faults.mu.Unlock()
		if !g.fishIntent("start", 0, false) {
			t.Fatalf("%s start not sent", name)
		}
		await()
		faults.mu.Lock()
		newStarts, newFaults, liveAcks := faults.starts-startBefore, faults.readFaultHits-readFaultBefore, append([]nativeFishStartAck(nil), faults.startAcks[ackBefore:]...)
		faults.mu.Unlock()
		if newStarts != 1 || newFaults != wantReadFault || len(liveAcks) != 1 || g.preview == nil || g.fishing.handle == nil || *g.fishing.handle != liveAcks[0].handle || g.loaded.Farm.Revision != liveAcks[0].rev || g.acknowledgedFloor[g.commandOwner()] != liveAcks[0].rev {
			t.Fatalf("%s acknowledged read did not reconcile exact original start: starts=%d faults=%d acks=%d notice=%q", name, newStarts, newFaults, len(liveAcks), g.notice)
		}
		if g.fishing.handle == nil || g.fishing.closeRequested {
			t.Fatalf("%s no real cast", name)
		}
		handle := *g.fishing.handle
		before, _, _ := repo.state(t)
		faults.mu.Lock()
		firstStatus, firstInput, firstStarts := len(faults.statuses), faults.inputs, faults.starts
		faults.statusFaults = append([]nativeFishHTTPFault(nil), injected...)
		if inputFail {
			faults.inputFault = &temporarilyUnavailable
		}
		faults.mu.Unlock()
		statusAttempts := 0
		var lastDispatchDeadline, terminalObservedAt time.Time
		if inputFail {
			if !g.fishRuntimeAction("input", false) {
				t.Fatal("input trial dispatch")
			}
			await()
			if !g.fishing.closeRequested || g.fishing.statusRetry.failures != 0 {
				t.Fatal("input failure retried as status")
			}
		} else {
			for i := range injected {
				if g.fishing.statusRetry.failures != 0 {
					if sleep := time.Until(g.fishing.statusRetry.due); sleep > 0 {
						time.Sleep(sleep)
					}
				}
				deadline := g.fishing.statusRetry.deadline
				if !g.fishRuntimeAction("status", false) {
					// The wall-clock budget, not just count, may end a
					// persistent error earlier on a slow QA runner.
					if i > 0 && g.fishing.closeRequested && !deadline.IsZero() && !time.Now().Before(deadline) {
						t.Logf("%s retry window exhausted before attempt %d", name, i+1)
						break
					}
					t.Fatalf("%s status dispatch %d", name, i)
				}
				lastDispatchDeadline = deadline
				statusAttempts++
				awaitStatus()
				terminalObservedAt = time.Now()
				if focusCancel {
					if g.fishing.statusRetry.failures != 1 || g.fishing.closeRequested {
						t.Fatal("focus trial not awaiting retry")
					}
					break
				}
				if i < len(injected)-1 && (g.fishing.closeRequested || g.fishing.statusRetry.failures != i+1) {
					if i > 0 && g.fishing.closeRequested && !deadline.IsZero() && !time.Now().Add(mmoFishStatusRetryDelay).Before(deadline) {
						t.Logf("%s retry window has no room for next delayed retry after %d status attempts", name, statusAttempts)
						break
					}
					t.Fatalf("%s transient closed too soon", name)
				}
			}
			if !focusCancel && (!g.fishing.closeRequested || g.fishing.statusRetry.failures != 0) {
				t.Fatalf("%s persistent/nontransient did not close", name)
			}
		}
		if g.fishing.view != nil || g.fishing.handle == nil || *g.fishing.handle != handle {
			t.Fatalf("%s failure fabricated view or handle", name)
		}
		after, _, _ := repo.state(t)
		if before.Revision != after.Revision || !bytes.Equal(before.Data, after.Data) {
			t.Fatalf("%s error changed committed state", name)
		}
		if !g.updateMMOFishing(false, time.Now()) || g.pending == nil {
			t.Fatalf("%s close not dispatched", name)
		}
		if g.fishRuntimeAction("status", false) {
			t.Fatalf("%s status not preempted by close/focus", name)
		}
		await()
		if g.fishing.open || g.fishing.handle != nil {
			t.Fatalf("%s close did not finish", name)
		}
		faults.mu.Lock()
		got := append([]nativeFishStatusPost(nil), faults.statuses[firstStatus:]...)
		inputs, starts := faults.inputs-firstInput, faults.starts-firstStarts
		// Clear only QA faults left unreachable after the real deadline.
		faults.statusFaults = nil
		faults.mu.Unlock()
		// A dispatched retry worker can consume its remaining budget
		// before net/http actually writes a request on an overloaded
		// runner. Accept exactly one such missing wire attempt only
		// when the original deadline genuinely elapsed before observing
		// terminal close. Never accept extra requests or a missing first.
		expiredBeforeWire := !inputFail && !focusCancel && statusAttempts > 1 && len(got) == statusAttempts-1 && !lastDispatchDeadline.IsZero() && !terminalObservedAt.Before(lastDispatchDeadline)
		if starts != 0 || (len(got) != statusAttempts && !expiredBeforeWire) || statusAttempts > mmoFishStatusMaxAttempts || inputs != map[bool]int{true: 1, false: 0}[inputFail] {
			t.Fatalf("%s retries escaped: status=%d dispatched=%d deadline_expired=%v input=%d start=%d", name, len(got), statusAttempts, expiredBeforeWire, inputs, starts)
		}
		if expiredBeforeWire {
			t.Logf("%s final dispatched retry expired before wire, %d actual status requests", name, len(got))
		}
		for i, post := range got {
			if post.handle != handle || post.gen == "" || post.status != injected[i].status {
				t.Fatalf("%s wrong status scope/result", name)
			}
		}
		g.inputFocusBlocked = false
		g.town.requireNeutral = false
	}
	statusTrial("persistent status unavailable", []nativeFishHTTPFault{temporarilyUnavailable, temporarilyUnavailable, temporarilyUnavailable}, false, false)
	statusTrial("nontransient forbidden", []nativeFishHTTPFault{{403, protocol.CodeForbidden}}, false, false)
	statusTrial("focus preempts pending status retry", []nativeFishHTTPFault{rateLimited}, true, false)
	statusTrial("input unavailable closes without replay", nil, false, true)
	time.Sleep(1250 * time.Millisecond)
	open()
	g.fishing.mode = "easy"
	if !g.fishIntent("start", 0, false) {
		t.Fatal("second cast not sent")
	}
	await()
	if g.fishing.handle == nil || g.fishing.closeRequested {
		t.Fatal("fresh cast absent", g.fishing.message)
	}
	if !g.fishRuntimeAction("input", false) {
		t.Fatal("neutral input rejected")
	}
	await()
	// Force the actual production account gate to be held by a real owned
	// GET, then request the read-only status. This reproduces the same
	// server-generated 503 possible when the fishing worker wins the gate.
	barrier := repo.armRead()
	released := false
	defer func() {
		if !released {
			close(barrier.release)
		}
	}()
	readDone := make(chan error, 1)
	go func() {
		op, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		for {
			_, err := api.Farm(op, a.AccessToken)
			if !fishingStatusTransient(err) {
				readDone <- err
				return
			}
			select {
			case <-op.Done():
				readDone <- op.Err()
				return
			case <-time.After(60 * time.Millisecond):
			}
		}
	}()
	select {
	case <-barrier.entered:
	case err := <-readDone:
		t.Fatal("GET did not enter real gate", err)
	case <-ctx.Done():
		t.Fatal("gate barrier timeout")
	}
	faults.mu.Lock()
	statusAt, inputAt, startAt := len(faults.statuses), faults.inputs, faults.starts
	faults.mu.Unlock()
	h0 := *g.fishing.handle
	rev0 := g.loaded.Farm.Revision
	if !g.fishRuntimeAction("status", false) {
		t.Fatal("blocked status not sent")
	}
	awaitStatus()
	if g.fishing.closeRequested || g.fishing.statusRetry.failures != 1 || g.fishing.view != nil || g.loaded.Farm.Revision != rev0 || *g.fishing.handle != h0 {
		t.Fatal("real gate transient did not preserve active cast")
	}
	if g.fishRuntimeAction("input", true) {
		t.Fatal("stale status allowed new down")
	}

	faults.mu.Lock()
	first := faults.statuses[statusAt]
	faults.mu.Unlock()
	if first.status != 503 || first.handle != h0 || first.gen == "" {
		t.Fatal("not actual gate unavailable", first)
	}
	close(barrier.release)
	released = true
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatal("owned GET failed", err)
		}
	case <-ctx.Done():
		t.Fatal("owned GET did not finish")
	}
	// Complete this real 503 sequence before testing the independent
	// 429 sequence; each is allowed its own bounded read-retry window.
	// Intentionally consuming both retry slots in one window would make
	// the positive witness unnecessarily scheduler-sensitive.
	reconcileStatus := func(label string) {
		t.Helper()
		for g.fishing.statusRetry.failures != 0 {
			if sleep := time.Until(g.fishing.statusRetry.due); sleep > 0 {
				time.Sleep(sleep)
			}
			if !g.fishRuntimeAction("status", false) {
				t.Fatalf("%s status retry rejected", label)
			}
			awaitStatus()
			if g.fishing.closeRequested {
				t.Fatalf("%s valid cast closed during bounded transient recovery", label)
			}
		}
		if g.fishing.view == nil || g.fishing.handle == nil || *g.fishing.handle != h0 || g.loaded.Farm.Revision != rev0 {
			t.Fatalf("%s real status not reconciled", label)
		}
	}
	reconcileStatus("actual gate 503")
	refresh()
	faults.mu.Lock()
	rateAt := len(faults.statuses)
	faults.statusFaults = []nativeFishHTTPFault{rateLimited}
	faults.mu.Unlock()
	priorView := g.fishing.view
	if !g.fishRuntimeAction("status", false) {
		t.Fatal("rate-limited status not dispatched")
	}
	awaitStatus()
	if g.fishing.closeRequested || g.fishing.statusRetry.failures != 1 || g.fishing.view != priorView || g.loaded.Farm.Revision != rev0 {
		t.Fatal("rate-limited status changed cast")
	}
	reconcileStatus("exact rate 429")
	faults.mu.Lock()
	gateSequence := append([]nativeFishStatusPost(nil), faults.statuses[statusAt:rateAt]...)
	rateSequence := append([]nativeFishStatusPost(nil), faults.statuses[rateAt:]...)
	inputDelta, startDelta := faults.inputs-inputAt, faults.starts-startAt
	faults.mu.Unlock()
	validateSequence := func(sequence []nativeFishStatusPost, firstCode int) {
		t.Helper()
		if len(sequence) < 2 || len(sequence) > mmoFishStatusMaxAttempts || sequence[0].status != firstCode || sequence[len(sequence)-1].status != 200 {
			t.Fatal("bounded status retry evidence", sequence)
		}
		for i, post := range sequence {
			if post.handle != h0 || post.gen != first.gen {
				t.Fatal("status retry rebound scope")
			}
			if i > 0 && post.at.Sub(sequence[i-1].at) < 90*time.Millisecond {
				t.Fatal("status retry skipped backoff")
			}
			if i < len(sequence)-1 && post.status != 503 && post.status != 429 {
				t.Fatal("nontransient status retried")
			}
		}
	}
	validateSequence(gateSequence, 503)
	validateSequence(rateSequence, 429)
	if inputDelta != 0 || startDelta != 0 {
		t.Fatal("status retry sent input/start", inputDelta, startDelta)
	}
	pressed := false
	until := time.Now().Add(12 * time.Second)
	for g.fishing.handle != nil && time.Now().Before(until) {
		refresh()
		if !pressed && g.fishing.statusRetry.failures == 0 && g.fishing.view != nil && g.fishing.view.Phase == uint8(r.FishingBite) {
			if !g.fishRuntimeAction("input", true) {
				t.Fatal("bite input rejected")
			}
			await()
			pressed = true
		} else {
			if g.fishing.statusRetry.failures != 0 && time.Now().Before(g.fishing.statusRetry.due) {
				continue
			}
			if !g.fishRuntimeAction("status", false) {
				t.Fatal("status rejected")
			}
			awaitStatus()
		}
		if g.fishing.closeRequested {
			t.Fatal("valid cast closed", g.fishing.message)
		}
	}
	if !pressed || g.fishing.handle != nil || g.preview == nil {
		t.Fatal("actual catch absent", g.fishing.message)
	}
	v, _, e := g.preview.s.FishingStatus()
	if e != nil || v.Pending == nil {
		t.Fatal("owned pending catch missing", e)
	}
	item, ok := r.FishingItemForSpecies(v.Pending.Species)
	if !ok {
		t.Fatal("unknown species")
	}
	qty := g.preview.s.BagQty(item)
	revision := g.loaded.Farm.Revision
	refresh()
	if !g.fishIntent("claim", v.Pending.CastID, false) {
		t.Fatal("claim not sent")
	}
	if g.preview.s.BagQty(item) != qty || g.loaded.Farm.Revision != revision {
		t.Fatal("optimistic claim")
	}
	await()
	saved := g.fishingRecovery[g.commandOwner()]
	if saved.action == nil || saved.action.ExpectedRevision != revision || g.loaded.Farm.Revision != revision+1 {
		t.Fatal("lost ACK not retained/reconciled")
	}
	if g.preview.s.BagQty(item) != qty+1 {
		t.Fatal("claim reward not in owned GET")
	}
	if !g.sendFishingIntent(mmoFishingIntent{}, true) {
		t.Fatal("receipt-only retry not sent")
	}
	await()
	if _, ok := g.fishingRecovery[g.commandOwner()]; ok || g.loaded.Farm.Revision != revision+1 || g.preview.s.BagQty(item) != qty+1 {
		t.Fatal("replay changed reward/revision")
	}
	faults.mu.Lock()
	posts := append([]nativeFishPost(nil), faults.claims...)
	faults.mu.Unlock()
	if len(posts) != 2 || posts[0].req != posts[1].req || posts[0].gen == "" || posts[1].gen != "" || posts[0].code != 200 || posts[1].code != 200 || !bytes.Equal(posts[0].raw, posts[1].raw) {
		t.Fatal("receipt provenance differs", posts)
	}
}

// Programmatic physical-key observations run the exact production edge
// helpers without invoking a desktop or manufacturing server movement.
func TestMMOFishingStaleStatusSuppressesPressPreservesActualRelease(t *testing.T) {
	now := time.Now()
	f := mmoFishingRuntime{handle: &protocol.FishingHandleRequest{Generation: 1}, neutral: true, statusRetry: mmoFishingStatusRetry{failures: 1}}
	f.observeFishingPhysical(true, now)
	if f.neutral || !f.pressQueued.IsZero() {
		t.Fatal("stale press armed")
	}
	if _, ready := f.physicalFishingInput(true, now); ready {
		t.Fatal("stale press ready")
	}
	f.statusRetry = mmoFishingStatusRetry{} // model a successful authoritative poll
	f.observeFishingPhysical(true, now.Add(50*time.Millisecond))
	if _, ready := f.physicalFishingInput(true, now); ready {
		t.Fatal("held stale press carried across thaw")
	}
	f.observeFishingPhysical(false, now.Add(60*time.Millisecond))
	f.observeFishingPhysical(true, now.Add(70*time.Millisecond))
	if down, ready := f.physicalFishingInput(true, now.Add(70*time.Millisecond)); !down || !ready {
		t.Fatal("new physical release/press not admitted")
	}
	f = mmoFishingRuntime{handle: &protocol.FishingHandleRequest{Generation: 1}, neutral: true, held: true, sentDown: true, statusRetry: mmoFishingStatusRetry{failures: 1}}
	f.observeFishingPhysical(false, now)
	f.observeFishingPhysical(true, now.Add(10*time.Millisecond))
	if down, ready := f.physicalFishingInput(true, now.Add(10*time.Millisecond)); down || !ready {
		t.Fatal("actual release discarded on stale re-press")
	}
	if !f.pressQueued.IsZero() {
		t.Fatal("stale re-press queued")
	}
}

func TestMMOFishingStatusTransientExactEnvelope(t *testing.T) {
	for _, v := range []struct {
		err  error
		want bool
	}{
		{&client.Error{Status: 503, Code: string(protocol.CodeUnavailable)}, true},
		{&client.Error{Status: 429, Code: string(protocol.CodeRateLimited)}, true},
		{&client.Error{Status: 503, Code: "HTTP_ERROR"}, false},
		{&client.Error{Status: 429, Code: string(protocol.CodeUnavailable)}, false},
		{&client.Error{Status: 403, Code: string(protocol.CodeUnavailable)}, false},
		{&client.Error{Status: 401, Code: string(protocol.CodeUnauthenticated)}, false},
		{client.ErrTransport, false}, {client.ErrResponse, false}, {nil, false},
	} {
		if got := fishingStatusTransient(v.err); got != v.want {
			t.Fatalf("transient classification %v: got=%v want=%v", v.err, got, v.want)
		}
	}
}

// Separate synthetic production sessions for post-ACK failures. Never use
// another fresh Start to hide a failed attempt in the same test.
type fishAckNativeQA struct {
	t      *testing.T
	ctx    context.Context
	repo   *nativeBoundRepo
	gate   *nativeFishGateRepo
	faults *nativeFishFault
	api    *client.HTTP
	a      client.Auth
	g      *mmoShell
	conn   *client.TownConnection
}

func newFishAckNativeQA(t *testing.T) *fishAckNativeQA {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	repo := &nativeBoundRepo{sessions: map[string]storage.Session{}, receipts: map[string]nativeBoundReceipt{}}
	rooms, e := town.NewServiceChecked(nativeFishPondNav{})
	if e != nil {
		t.Fatal(e)
	}
	gate := &nativeFishGateRepo{nativeBoundRepo: repo}
	serverHTTP, e := server.NewCadenceTownHTTP(ctx, gate, realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)), auth.ServiceOptions{}, rooms)
	if e != nil {
		t.Fatal(e)
	}
	faults := &nativeFishFault{handler: serverHTTP, startEntered: make(chan int, 1), startRelease: make(chan struct{}), preflightEntered: make(chan struct{}), preflightRelease: make(chan struct{}), postReadEntered: make(chan struct{}), postReadRelease: make(chan struct{})}
	srv := httptest.NewServer(faults)
	t.Cleanup(func() {
		for _, ch := range []chan struct{}{faults.startRelease, faults.preflightRelease, faults.postReadRelease} {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		srv.Close()
		serverHTTP.Close()
	})
	api, e := client.New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	a, e := api.Register(ctx, "qa_fish_ack", "qa-synthetic-ack-passphrase-123")
	if e != nil {
		t.Fatal(e)
	}
	farm := currentNativeBoundFarm(t, ctx, api, a)
	defer farm.Close()
	joined, e := api.Join(ctx, a.AccessToken, "town-001")
	if e != nil {
		t.Fatal(e)
	}
	farm.Close()
	a, l, e := client.Fetch(ctx, api, a)
	if e != nil || !l.Farm.ModeCommandsBound {
		t.Fatal("owned bootstrap", e)
	}
	s, e := decodeMMOFarm(l.Farm)
	if e != nil {
		t.Fatal(e)
	}
	g := &mmoShell{
		mmoSession:   mmoSession{auth: a},
		mmoWorldView: mmoWorldView{loaded: l, preview: &riverGame{s: s}, lastRevision: l.Farm.Revision, hasRevision: true},
		mmoNetwork:   mmoNetwork{api: api},
	}
	g.cachedPreview = g.preview
	c, frame := nativeBoundTownSocket(t, ctx, api, a, joined)
	g.town = mmoTownRuntime{mode: "town", joined: joined, conn: c, frame: frame, hasFrame: true, panel: newRiverMMOTown(100, 100, nil), pump: &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}}
	q := &fishAckNativeQA{t: t, ctx: ctx, repo: repo, gate: gate, faults: faults, api: api, a: a, g: g, conn: c}
	t.Cleanup(func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement(); _ = q.conn.Close() })
	if e = c.SendDirection(ctx, protocol.DirectionUp); e != nil {
		t.Fatal(e)
	}
	for g.town.frame.Self.Facing != protocol.DirectionUp {
		q.refresh()
	}
	if e = c.SendDirection(ctx, protocol.DirectionStop); e != nil {
		t.Fatal(e)
	}
	for g.town.frame.Self.Motion != protocol.MotionIdle {
		q.refresh()
	}
	q.refresh()
	if !g.fishOpen() || g.fishing.confirm != "introduce" || !g.fishIntent("introduce", 0, true) {
		t.Fatal("actual pond intro")
	}
	q.await()
	if g.preview == nil {
		t.Fatal("intro owned read missing", g.notice)
	}
	if _, rod, e := g.preview.s.FishingStatus(); e != nil || !rod {
		t.Fatal("rod not committed", e)
	}
	g.fishing.mode = "easy"
	return q
}
func (q *fishAckNativeQA) refresh() {
	q.t.Helper()
	f, e := q.conn.Read(q.ctx)
	if e != nil {
		q.t.Fatal(e)
	}
	q.g.town.frame = f
}
func (q *fishAckNativeQA) await() {
	q.t.Helper()
	for q.g.pending != nil {
		q.g.poll()
		if q.g.pending == nil {
			return
		}
		select {
		case <-q.ctx.Done():
			q.t.Fatal("native fishing worker timed out")
		default:
		}
		// Keep real self-frame freshness without imposing a 100ms delay
		// on every already-completed HTTP result.
		if q.g.town.conn == q.conn && q.g.town.mode == "town" && time.Since(q.g.town.frame.Received) > 120*time.Millisecond {
			q.refresh()
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
}
func (q *fishAckNativeQA) start(faults []nativeFishHTTPFault, stale, hold bool) {
	q.t.Helper()
	q.refresh()
	q.faults.mu.Lock()
	q.faults.nextStartReads = append([]nativeFishHTTPFault(nil), faults...)
	q.faults.nextStartStale = stale
	q.faults.nextStartHoldRead = hold
	q.faults.mu.Unlock()
	if !q.g.fishIntent("start", 0, false) {
		q.t.Fatal("actual Start not dispatched")
	}
}
func (q *fishAckNativeQA) evidence() (nativeFishStartAck, nativeFishClosePost, int, int) {
	q.t.Helper()
	q.faults.mu.Lock()
	defer q.faults.mu.Unlock()
	if q.faults.starts != 1 || q.faults.refreshes != 0 || len(q.faults.startAcks) != 1 {
		q.t.Fatalf("exact one acknowledged Start, no refresh: starts=%d ACKs=%d close=%d refreshes=%d", q.faults.starts, len(q.faults.startAcks), len(q.faults.closes), q.faults.refreshes)
	}
	ack := q.faults.startAcks[0]
	closePost := checkNativeFishCloseSequence(q.t, ack, q.faults.closes)
	return ack, closePost, q.faults.readFaultHits, q.faults.staleReadHits
}
func (q *fishAckNativeQA) assertNoReward(ack nativeFishStartAck) {
	q.t.Helper()
	snapshot, s, _ := q.repo.state(q.t)
	v, _, e := s.FishingStatus()
	if e != nil || v.Pending != nil || snapshot.Revision != ack.rev {
		q.t.Fatal("unexpected durable reward/revision", e, snapshot.Revision, ack.rev)
	}
	if q.g.fishing.handle != nil || q.g.fishing.open {
		q.t.Fatal("discarded handle exposed")
	}
	if q.g.acknowledgedFloor[mmoCommandOwner{account: q.a.Account.ID, farm: q.a.FarmID}] != ack.rev {
		q.t.Fatal("acknowledged revision floor lost")
	}
}
func (q *fishAckNativeQA) assertCanceledClose(ack nativeFishStartAck, post nativeFishClosePost) {
	q.t.Helper()
	if post.status != 200 {
		q.t.Fatalf("exact cancellation not confirmed: HTTP%d notice=%q", post.status, q.g.notice)
	}
	// The backend must no longer recognize the exact old handle under
	// the actual current original lease. No retry of Start.
	l, ok := q.conn.FishingModeLease()
	if !ok {
		q.t.Fatal("missing actual town lease")
	}
	for n := 0; n < 3; n++ {
		_, e := q.api.FishingStatus(q.ctx, q.a.AccessToken, l, ack.handle, ack.rev-1, "easy", nil)
		if fishingStatusTransient(e) {
			time.Sleep(120 * time.Millisecond)
			continue
		}
		var he *client.Error
		if !errors.As(e, &he) || he.Status != 403 || he.Code != string(protocol.CodeForbidden) {
			q.t.Fatal("old handle not canceled", e)
		}
		return
	}
	q.t.Fatal("old handle cancellation could not be verified")
}

func TestMMONativeFishingPostAckPersistentOrInvalidReadCloses(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		faults                []nativeFishHTTPFault
		stale                 bool
		wantFaults, wantStale int
	}{
		{"persistent", []nativeFishHTTPFault{{503, protocol.CodeUnavailable}, {429, protocol.CodeRateLimited}, {503, protocol.CodeUnavailable}}, false, 3, 0},
		{"forbidden", []nativeFishHTTPFault{{403, protocol.CodeForbidden}}, false, 1, 0},
		{"unauthenticated_no_refresh", []nativeFishHTTPFault{{401, protocol.CodeUnauthenticated}}, false, 1, 0},
		{"regressed", nil, true, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := newFishAckNativeQA(t)
			q.start(tc.faults, tc.stale, false)
			q.await()
			ack, post, faultCount, staleCount := q.evidence()
			q.assertNoReward(ack)
			if faultCount != tc.wantFaults || staleCount != tc.wantStale || q.g.preview != nil {
				t.Fatalf("bad persisted read accepted/retried: fault=%d stale=%d preview=%v notice=%q", faultCount, staleCount, q.g.preview != nil, q.g.notice)
			}
			// A failed owned read hides the preview and retires its town
			// stream; exact Close HTTP200 proves cancellation. If actual
			// gate transient denies Close, uncertainty is explicit and
			// no handle or reward is rearmed.
			if post.status != 200 && !((post.status == 503 || post.status == 429) && q.g.notice != "") {
				t.Fatalf("unexpected exact cleanup HTTP%d", post.status)
			}
		})
	}
}
func TestMMONativeFishingPostAckFocusDuringReadCloses(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start([]nativeFishHTTPFault{{503, protocol.CodeUnavailable}}, false, true)
	select {
	case <-q.faults.postReadEntered:
	case <-q.ctx.Done():
		t.Fatal("post-ACK read barrier")
	}
	if !q.g.updateMMOFishing(false, time.Now()) || !q.g.fishing.closeRequested {
		t.Fatal("focus cancellation did not preempt read")
	}
	// Hold a genuine separately authorized owned GET in the actual server
	// account gate. Release the first post-ACK fault while held, so Close
	// receives the server's real UNAVAILABLE rather than an injected code.
	barrier := q.gate.armRead()
	released := false
	defer func() {
		if !released {
			close(barrier.release)
		}
	}()
	readDone := make(chan error, 1)
	go func() {
		op, stop := context.WithTimeout(q.ctx, 3*time.Second)
		defer stop()
		for {
			_, err := q.api.Farm(op, q.a.AccessToken)
			if !fishingStatusTransient(err) {
				readDone <- err
				return
			}
			select {
			case <-op.Done():
				readDone <- op.Err()
				return
			case <-time.After(60 * time.Millisecond):
			}
		}
	}()
	select {
	case <-barrier.entered:
	case err := <-readDone:
		t.Fatal("real close gate not acquired", err)
	case <-q.ctx.Done():
		t.Fatal("gate barrier timeout")
	}
	close(q.faults.postReadRelease)
	firstDeadline := time.Now().Add(2 * time.Second)
	for {
		q.faults.mu.Lock()
		n := len(q.faults.closes)
		var first nativeFishClosePost
		if n > 0 {
			first = q.faults.closes[0]
		}
		q.faults.mu.Unlock()
		if n > 0 {
			if first.status != 503 {
				t.Fatal("not real Close gate rejection", first.status)
			}
			break
		}
		if time.Now().After(firstDeadline) {
			t.Fatal("real Close503 not observed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(barrier.release)
	released = true
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatal("held owned GET failed", err)
		}
	case <-q.ctx.Done():
		t.Fatal("held owned GET timeout")
	}
	q.await()
	ack, post, faultCount, _ := q.evidence()
	q.assertNoReward(ack)
	q.faults.mu.Lock()
	closeCount := len(q.faults.closes)
	q.faults.mu.Unlock()
	if closeCount < 2 || faultCount != 1 || q.g.preview == nil || q.g.loaded.Farm.Revision != ack.rev {
		t.Fatal("canceled read/Close retry did not reconcile exact receipt", q.g.notice)
	}
	q.assertCanceledClose(ack, post)
}
func TestMMONativeFishingPostAckLateFocusCloses(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start(nil, false, false)
	// Worker may finish while UI has not polled. That is the late
	// cancellation race; observe channel readiness without applying it.
	for q.g.pending != nil && len(q.g.pending.done) == 0 {
		if time.Since(q.g.town.frame.Received) > 120*time.Millisecond {
			q.refresh()
		} else {
			time.Sleep(10 * time.Millisecond)
		}
		select {
		case <-q.ctx.Done():
			t.Fatal("late ACK timeout")
		default:
		}
	}
	if !q.g.updateMMOFishing(false, time.Now()) || !q.g.fishing.closeRequested {
		t.Fatal("late focus not recorded")
	}
	q.g.poll()
	if q.g.fishing.handle != nil {
		t.Fatal("late ACK briefly became public")
	}
	q.await()
	ack, post, _, _ := q.evidence()
	q.assertNoReward(ack)
	if q.g.preview == nil || q.g.loaded.Farm.Revision != ack.rev {
		t.Fatal("late close read not coherent", q.g.notice)
	}
	q.assertCanceledClose(ack, post)
}
func TestMMONativeFishingPostAckReplacementSocketClosesOld(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start(nil, false, true)
	select {
	case <-q.faults.postReadEntered:
	case <-q.ctx.Done():
		t.Fatal("post-ACK read barrier")
	}
	old := q.conn
	oldLease, ok := old.FishingModeLease()
	if !ok {
		t.Fatal("old lease")
	}
	_ = old.Close()
	joined, e := q.api.Join(q.ctx, q.a.AccessToken, "town-001")
	if e != nil {
		t.Fatal("actual same-owner rejoin", e)
	}
	next, frame := nativeBoundTownSocket(t, q.ctx, q.api, q.a, joined)
	q.conn = next
	q.g.town.conn = next
	q.g.town.joined = joined
	q.g.town.frame = frame
	q.g.town.hasFrame = true
	newLease, ok := next.FishingModeLease()
	if !ok || newLease == oldLease {
		t.Fatal("not a new actual socket generation")
	}
	close(q.faults.postReadRelease)
	q.await()
	ack, post, _, _ := q.evidence()
	q.assertNoReward(ack)
	// Real replacement revokes the old lease: its final 403 is
	// terminal, never a reason to bind or send another Close.
	if post.status != 403 {
		t.Fatalf("stale original close was not rejected HTTP%d", post.status)
	}
	if q.g.preview == nil || q.g.loaded.Farm.Revision < ack.rev {
		t.Fatal("replacement did not reconcile owned snapshot", q.g.notice)
	}
}
func TestMMONativeFishingPostAckReplacementEndpointNoOldCredential(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start(nil, false, true)
	select {
	case <-q.faults.postReadEntered:
	case <-q.ctx.Done():
		t.Fatal("post-ACK read barrier")
	}
	var spyCalls atomic.Int32
	spy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { spyCalls.Add(1); w.WriteHeader(500) }))
	defer spy.Close()
	replacement, e := client.New(spy.URL)
	if e != nil {
		t.Fatal(e)
	}
	q.g.api = replacement
	close(q.faults.postReadRelease)
	q.await()
	for {
		q.faults.mu.Lock()
		n := len(q.faults.closes)
		q.faults.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-q.ctx.Done():
			t.Fatal("original exact cleanup not attempted")
		case <-time.After(10 * time.Millisecond):
		}
	}
	q.evidence()
	if spyCalls.Load() != 0 || q.g.auth.AccessToken != "" || q.g.preview != nil || q.g.fishing.handle != nil {
		t.Fatal("replacement received old credentials or exposed previous handle")
	}
}

func TestMMONativeFishingPostAckCanceledWorkerOriginalEndpoint(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start(nil, false, false)
	// Completed result is still in the old worker mailbox. Cancel it
	// rather than applying; cleanup must use the result's captured
	// backend, not a subsequently configured service.
	for q.g.pending != nil && len(q.g.pending.done) == 0 {
		if time.Since(q.g.town.frame.Received) > 120*time.Millisecond {
			q.refresh()
		} else {
			time.Sleep(10 * time.Millisecond)
		}
		select {
		case <-q.ctx.Done():
			t.Fatal("canceled ACK timeout")
		default:
		}
	}
	var spyCalls atomic.Int32
	spy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { spyCalls.Add(1); w.WriteHeader(500) }))
	defer spy.Close()
	replacement, e := client.New(spy.URL)
	if e != nil {
		t.Fatal(e)
	}
	q.g.api = replacement
	q.g.cancel()
	for {
		q.faults.mu.Lock()
		n := len(q.faults.closes)
		q.faults.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-q.ctx.Done():
			t.Fatal("canceled worker exact old cleanup not attempted")
		case <-time.After(10 * time.Millisecond):
		}
	}
	ack, post, _, _ := q.evidence()
	if spyCalls.Load() != 0 || q.g.fishing.handle != nil || q.g.pending != nil {
		t.Fatal("canceled worker leaked credential or active handle")
	}
	if _, retained := q.g.fishingRecovery[mmoCommandOwner{account: q.a.Account.ID, farm: q.a.FarmID}]; !retained {
		t.Fatal("discarded ACK lost exact retained receipt")
	}
	q.assertCanceledClose(ack, post)
	q.g.resetSession()
}

func TestMMONativeFishingPostAckPersistentCloseUncertain(t *testing.T) {
	q := newFishAckNativeQA(t)
	q.start([]nativeFishHTTPFault{{503, protocol.CodeUnavailable}}, false, true)
	select {
	case <-q.faults.postReadEntered:
	case <-q.ctx.Done():
		t.Fatal("post-ACK read barrier")
	}
	if !q.g.updateMMOFishing(false, time.Now()) || !q.g.fishing.closeRequested {
		t.Fatal("focus cancellation did not preempt read")
	}
	q.faults.mu.Lock()
	q.faults.closeFaults = []nativeFishHTTPFault{{503, protocol.CodeUnavailable}, {429, protocol.CodeRateLimited}, {503, protocol.CodeUnavailable}}
	q.faults.mu.Unlock()
	close(q.faults.postReadRelease)
	q.await()
	ack, post, faultCount, _ := q.evidence()
	q.assertNoReward(ack)
	q.faults.mu.Lock()
	closes := append([]nativeFishClosePost(nil), q.faults.closes...)
	q.faults.mu.Unlock()
	if len(closes) != 3 || closes[0].status != 503 || closes[1].status != 429 || post.status != 503 || faultCount != 1 {
		t.Fatal("persistent cancellation not bounded", closes)
	}
	if !strings.Contains(q.g.notice, "Chưa xác nhận đóng") && !strings.Contains(q.g.notice, "chưa xác nhận đóng") {
		t.Fatal("uncertain close claimed success", q.g.notice)
	}
	// No fake success: the fault intercepted all Close calls before they
	// reached the real server, and no user input/automatic reward occurred.
	// The old handle is retired by normal socket cleanup on test exit.
}

func TestMMOFishingExactCloseNontransientStops(t *testing.T) {
	for _, tc := range []struct {
		name               string
		status             int
		code               protocol.ErrorCode
		corrupt, transport bool
	}{
		{"unauthenticated", 401, protocol.CodeUnauthenticated, false, false},
		{"forbidden", 403, protocol.CodeForbidden, false, false},
		{"busy", 409, protocol.CodeActionBusy, false, false},
		{"wrong_code", 503, protocol.CodeForbidden, false, false},
		{"malformed", 200, "", true, false},
		{"transport", 0, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			a := client.Auth{AccessToken: shopQAToken(1)}
			handle := protocol.FishingHandleRequest{StartRequestID: "10000000-0000-4000-8000-000000000001", Generation: 9}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				h, e := protocol.DecodeFishingHandle(req.Body)
				if e != nil || h != handle || req.Method != http.MethodPost || req.URL.Path != protocol.RouteFishingClose || req.Header.Get(protocol.TownGenerationHeader) != "7" || req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
					t.Error("exact close request changed")
				}
				if tc.transport {
					hijack, ok := w.(http.Hijacker)
					if !ok {
						t.Error("no TCP hijack")
						w.WriteHeader(500)
						return
					}
					conn, _, err := hijack.Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					_ = conn.Close()
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.corrupt {
					_, _ = w.Write([]byte(`{"phase":"not_closed"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(tc.code))
			}))
			defer srv.Close()
			h, e := client.New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			result := &mmoFishingResult{origin: h, original: a, scope: mmoFishingScope{lease: client.FishingLease{TownGeneration: 7}}, handle: &handle}
			if e = result.closeReturnedHandle(); e == nil || calls.Load() != 1 {
				t.Fatal("nontransient close retried or accepted", e, calls.Load())
			}
		})
	}
}
