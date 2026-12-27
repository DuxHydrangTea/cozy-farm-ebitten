//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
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
type nativeFishFault struct {
	handler          http.Handler
	mu               sync.Mutex
	loseClaim        bool
	claims           []nativeFishPost
	startEntered     chan int
	startRelease     chan struct{}
	holdStart        bool
	preflightEntered chan struct{}
	preflightRelease chan struct{}
	holdPreflight    bool
	starts, inputs   int
	statusFaults     []nativeFishHTTPFault
	inputFault       *nativeFishHTTPFault
	statuses         []nativeFishStatusPost
}

func (f *nativeFishFault) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	if q.URL.Path == protocol.RouteFarm && q.Method == http.MethodGet {
		f.mu.Lock()
		hold := f.holdPreflight
		f.holdPreflight = false
		f.mu.Unlock()
		if hold {
			close(f.preflightEntered)
			select {
			case <-f.preflightRelease:
			case <-q.Context().Done():
				return
			}
		}
	}
	if q.URL.Path == protocol.RouteFishingStart && q.Method == http.MethodPost {
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, q)
		f.mu.Lock()
		f.starts++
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
	g := &mmoShell{api: api, auth: a, loaded: l, preview: &riverGame{s: state}, hasRevision: true, lastRevision: l.Farm.Revision}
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
	if g.fishing.handle == nil || !g.fishing.closeRequested {
		t.Fatal("late handle rearmed after focus loss", g.fishing.message)
	}
	if !g.updateMMOFishing(false, time.Now()) || g.pending == nil {
		t.Fatal("returned cast not closed")
	}
	await()
	if g.fishing.open || g.fishing.handle != nil {
		t.Fatal("focus cancel did not close")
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
		if !g.fishIntent("start", 0, false) {
			t.Fatalf("%s start not sent", name)
		}
		await()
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
				for g.fishing.statusRetry.failures != 0 && time.Now().Before(g.fishing.statusRetry.due) {
					refresh()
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
				statusAttempts++
				await()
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
		if starts != 0 || len(got) != statusAttempts || statusAttempts > mmoFishStatusMaxAttempts || inputs != map[bool]int{true: 1, false: 0}[inputFail] {
			t.Fatalf("%s retries escaped: status=%d input=%d start=%d", name, len(got), inputs, starts)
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
	await()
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
			for time.Now().Before(g.fishing.statusRetry.due) {
				refresh()
			}
			if !g.fishRuntimeAction("status", false) {
				t.Fatalf("%s status retry rejected", label)
			}
			await()
			if g.fishing.closeRequested {
				t.Fatalf("%s valid cast closed during bounded transient recovery", label)
			}
		}
		if g.fishing.view == nil || g.fishing.handle == nil || *g.fishing.handle != h0 || g.loaded.Farm.Revision != rev0 {
			t.Fatalf("%s real status not reconciled", label)
		}
	}
	reconcileStatus("actual gate 503")
	faults.mu.Lock()
	rateAt := len(faults.statuses)
	faults.statusFaults = []nativeFishHTTPFault{rateLimited}
	faults.mu.Unlock()
	priorView := g.fishing.view
	if !g.fishRuntimeAction("status", false) {
		t.Fatal("rate-limited status not dispatched")
	}
	await()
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
			await()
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
