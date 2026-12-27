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
	starts           int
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
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	repo := &nativeBoundRepo{sessions: map[string]storage.Session{}, receipts: map[string]nativeBoundReceipt{}}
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
	pressed := false
	until := time.Now().Add(12 * time.Second)
	for g.fishing.handle != nil && time.Now().Before(until) {
		refresh()
		if !pressed && g.fishing.view != nil && g.fishing.view.Phase == uint8(r.FishingBite) {
			if !g.fishRuntimeAction("input", true) {
				t.Fatal("bite input rejected")
			}
			await()
			pressed = true
		} else {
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
