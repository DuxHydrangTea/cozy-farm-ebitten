package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

const indoorQAGeneration uint64 = 9007199254740999
const farmQAGeneration uint64 = math.MaxInt64 + 9

func indoorQAFrame(gen uint64, rev int64) protocol.IndoorPose {
	return protocol.IndoorPose{Type: "indoor_pose", RoomID: indoorRoomV1, Generation: gen, Revision: rev, ServerTick: 1, X: 96, Y: 132, Facing: protocol.DirectionDown}
}
func TestIndoorPoseStrictExactUint64(t *testing.T) {
	p := indoorQAFrame(indoorQAGeneration, 7)
	raw, _ := json.Marshal(p)
	got, e := decodeIndoorPose(raw)
	if e != nil || got != p {
		t.Fatal("exact 64-bit generation lost", got, e)
	}
	for _, replace := range [][2]string{
		{`"busy":false`, `"busy":true,"peer":"leak"`},
		{`,"busy":false`, ""},
		{`"room_id":"river.main-house"`, `"room_id":"town.fake"`},
		{`"generation":9007199254740999`, `"generation":9223372036854775808`},
		{`"ack_seq":0`, `"ack_seq":9223372036854775808`},
		{`"x":96`, `"x":192`},
		{`"y":132`, `"y":-1`},
		{`"facing":"down"`, `"facing":"stop"`},
		{`"revision":7`, `"revision":-1`},
		{`"server_tick":1`, `"server_tick":1,"server_tick":2`},
		{`"moving":false,"busy":false`, `"moving":true,"busy":true`},
	} {
		malformed := strings.Replace(string(raw), replace[0], replace[1], 1)
		if malformed == string(raw) {
			t.Fatal("bad test substitution", replace)
		}
		if _, e = decodeIndoorPose([]byte(malformed)); e == nil {
			t.Fatal("malformed pose accepted", malformed)
		}
	}
}

func qaWrite(t *testing.T, w *websocket.Conn, ctx context.Context, v any) bool {
	t.Helper()
	raw, e := json.Marshal(v)
	if e != nil {
		t.Error(e)
		return false
	}
	return w.Write(ctx, websocket.MessageText, raw) == nil
}
func waitIndoor(t *testing.T, s *IndoorSocket, pred func(protocol.IndoorPose) bool) protocol.IndoorPose {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		p, ok := s.LatestPose()
		if !ok {
			t.Fatalf("socket terminal: %v", s.Err())
		}
		if pred(p) {
			return p
		}
		select {
		case <-ctx.Done():
			t.Fatal("indoor pose wait timeout", p)
		case <-ticker.C:
		}
	}
}
func waitIndoorReady(t *testing.T, s *IndoorSocket, rev int64) {
	t.Helper()
	waitIndoor(t, s, func(p protocol.IndoorPose) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return p.Revision == rev && !p.Busy && !p.Moving && p.AckSeq == s.sent && s.desired == protocol.DirectionStop
	})
}
func closeIndoorQA(t *testing.T, s *IndoorSocket) {
	t.Helper()
	s.Close()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("socket workers did not terminate")
	}
}
func TestIndoorSocketRealWSBusyReleaseAndTerminal(t *testing.T) {
	a := fixtureAuth()
	seen := make(chan protocol.MoveRequest, 32)
	thaw := make(chan struct{})
	bad := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == protocol.RouteMe && req.Header.Get("Authorization") == "Bearer "+a.AccessToken {
			qaJSON(w, 200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
			return
		}
		if req.URL.Path != protocol.RouteIndoorWS || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "Bearer "+a.AccessToken || req.Header.Get("Origin") != "" {
			t.Error("unsafe handshake")
			w.WriteHeader(401)
			return
		}
		conn, e := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
		if e != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(protocol.MaxMoveMessageBytes)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		p := indoorQAFrame(indoorQAGeneration, 5)
		if !qaWrite(t, conn, ctx, p) {
			return
		}
		input := make(chan protocol.MoveRequest, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				typ, b, e := conn.Read(ctx)
				if e != nil {
					return
				}
				q, e := protocol.DecodeMove(b)
				if typ != websocket.MessageText || e != nil {
					t.Error("invalid movement wire")
					return
				}
				select {
				case input <- q:
				case <-ctx.Done():
					return
				}
			}
		}()
		defer func() { cancel(); _ = conn.CloseNow(); <-done }()
		state := 0
		var thawC <-chan struct{} = thaw
		var badC <-chan struct{} = bad
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-thawC:
				thawC = nil
				state = 2
				p.Busy = false
				p.ServerTick++
				if !qaWrite(t, conn, ctx, p) {
					return
				}
			case <-badC:
				p.Generation++
				p.ServerTick++
				_ = qaWrite(t, conn, ctx, p)
				return
			case q := <-input:
				select {
				case seen <- q:
				case <-ctx.Done():
					return
				}
				p.ServerTick++
				if state == 0 && q.Direction == protocol.DirectionUp {
					state = 1
					p.Busy = true
					p.Moving = false
				}
				if state == 2 {
					p.AckSeq = q.Seq
					p.Moving = q.Direction != protocol.DirectionStop
					if p.Moving {
						p.Facing = q.Direction
						p.Y = 126.75
					}
				}
				if !qaWrite(t, conn, ctx, p) {
					return
				}
			}
		}
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	s, e := h.OpenIndoorSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, s)
	lease, ok := s.Lease()
	if !ok || lease.Generation != indoorQAGeneration || lease.AccountID != a.Account.ID || lease.FarmID != a.FarmID || lease.Connection == 0 {
		t.Fatal("bad local lease")
	}
	if s.SetDirection("teleport") || !s.SetDirection(protocol.DirectionUp) {
		t.Fatal("input rejected/accepted incorrectly")
	}
	var first protocol.MoveRequest
	select {
	case first = <-seen:
	case <-ctx.Done():
		t.Fatal("no movement frame")
	}
	if first.Seq != 1 || first.Direction != protocol.DirectionUp {
		t.Fatal(first)
	}
	frozen := waitIndoor(t, s, func(p protocol.IndoorPose) bool { return p.Busy })
	if frozen.AckSeq != 0 || frozen.Moving || frozen.Y != 132 {
		t.Fatal("busy pose")
	}
	if s.SetDirection(protocol.DirectionRight) {
		t.Fatal("busy accepted held input")
	}
	close(thaw)
	_ = waitIndoor(t, s, func(p protocol.IndoorPose) bool { return !p.Busy })
	if s.SetDirection(protocol.DirectionUp) {
		t.Fatal("thaw resumed old held input")
	}
	if !s.SetDirection(protocol.DirectionStop) || s.SetDirection(protocol.DirectionUp) {
		t.Fatal("synthetic stop cleared physical latch")
	}
	if !s.ConfirmPhysicalNeutral() || !s.SetDirection(protocol.DirectionUp) {
		t.Fatal("physical neutral fresh edge rejected")
	}
	moved := waitIndoor(t, s, func(p protocol.IndoorPose) bool { return p.Moving && p.AckSeq > first.Seq })
	if moved.Y != 126.75 {
		t.Fatal("local movement instead of server pose")
	}
	s.SetDirection(protocol.DirectionStop)
	stopped := waitIndoor(t, s, func(p protocol.IndoorPose) bool { return !p.Moving && p.AckSeq > moved.AckSeq })
	if stopped.Generation != indoorQAGeneration {
		t.Fatal("generation changed")
	}
	close(bad)
	select {
	case <-s.Done():
	case <-ctx.Done():
		t.Fatal("wrong generation not terminal")
	}
	if !errors.Is(s.Err(), ErrResponse) {
		t.Fatal("wrong generation accepted", s.Err())
	}
	if _, ok = s.LatestPose(); ok {
		t.Fatal("terminal socket exposed pose")
	}
	if _, ok = s.Lease(); ok {
		t.Fatal("terminal socket exposed lease")
	}
}

type indoorQAMock struct {
	t                                                    *testing.T
	a                                                    Auth
	mode                                                 atomic.Int32 // 0 farm, 1 indoor
	revision                                             atomic.Int64
	farmOpens, indoorOpens, enters, leaves, commandPosts atomic.Int64
	ambiguousEnter, ambiguousLeave                       atomic.Bool
	corruptNextReceipt, unbound                          atomic.Bool
	mu                                                   sync.Mutex
	ledger                                               map[string]struct {
		request protocol.CommandRequest
		body    []byte
	}
}

func newIndoorQAMock(t *testing.T) (*indoorQAMock, *HTTP, *httptest.Server) {
	t.Helper()
	q := &indoorQAMock{t: t, a: fixtureAuth(), ledger: make(map[string]struct {
		request protocol.CommandRequest
		body    []byte
	})}
	q.revision.Store(4)
	srv := httptest.NewServer(http.HandlerFunc(q.serve))
	h, e := New(srv.URL)
	if e != nil {
		srv.Close()
		t.Fatal(e)
	}
	return q, h, srv
}
func qaJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func qaError(w http.ResponseWriter, status int, code protocol.ErrorCode) {
	qaJSON(w, status, protocol.ErrorEnvelope(code))
}
func (q *indoorQAMock) serve(w http.ResponseWriter, req *http.Request) {
	if req.URL.RawQuery != "" || req.Header.Get("Origin") != "" || req.Header.Get("Authorization") != "Bearer "+q.a.AccessToken {
		qaError(w, 401, protocol.CodeUnauthenticated)
		return
	}
	switch req.URL.Path {
	case protocol.RouteMe:
		qaJSON(w, 200, Profile{Account: q.a.Account, FarmID: q.a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
	case protocol.RouteFarm:
		f := fixtureFarm()
		f.Revision = q.revision.Load()
		f.ModeCommandsBound = !q.unbound.Load()
		qaJSON(w, 200, f)
	case protocol.RouteFarmWS:
		q.farmOpens.Add(1)
		if q.mode.Load() != 0 {
			qaError(w, 403, protocol.CodeForbidden)
			return
		}
		q.serveSocket(w, req, false)
	case protocol.RouteIndoorWS:
		q.indoorOpens.Add(1)
		if q.mode.Load() != 1 {
			qaError(w, 403, protocol.CodeForbidden)
			return
		}
		q.serveSocket(w, req, true)
	case protocol.RouteIndoorEnter, protocol.RouteIndoorLeave:
		enter := req.URL.Path == protocol.RouteIndoorEnter
		expectedHeader := protocol.IndoorGenerationHeader
		expectedGen := indoorQAGeneration
		if enter {
			expectedHeader = protocol.FarmGenerationHeader
			expectedGen = farmQAGeneration
			q.enters.Add(1)
		} else {
			q.leaves.Add(1)
		}
		body, e := protocol.DecodeIndoorTransition(req.Body)
		if req.Method != "POST" || req.Header.Get(expectedHeader) != strconv.FormatUint(expectedGen, 10) || e != nil || body.ExpectedRevision != q.revision.Load() {
			q.t.Error("transition body/header invalid", body, e)
			qaError(w, 400, protocol.CodeInvalidRequest)
			return
		}
		if enter {
			q.revision.Add(1)
			q.mode.Store(1)
			if q.ambiguousEnter.Load() {
				qaJSON(w, 200, map[string]any{"revision": q.revision.Load(), "room_id": "unknown"})
				return
			}
			qaJSON(w, 200, protocol.IndoorEnterResponse{Revision: q.revision.Load(), RoomID: indoorRoomV1})
		} else {
			q.mode.Store(0)
			if q.ambiguousLeave.Load() {
				qaError(w, 503, protocol.CodeUnavailable)
				return
			}
			w.WriteHeader(204)
		}
	case protocol.RouteFarmCommands:
		q.serveFurniture(w, req)
	default:
		qaError(w, 404, protocol.CodeNotFound)
	}
}
func (q *indoorQAMock) serveSocket(w http.ResponseWriter, req *http.Request, in bool) {
	if req.Method != "GET" {
		q.t.Error("wrong socket method")
		return
	}
	conn, e := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if e != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(protocol.MaxMoveMessageBytes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	input := make(chan protocol.MoveRequest, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			typ, raw, e := conn.Read(ctx)
			if e != nil {
				return
			}
			v, e := protocol.DecodeMove(raw)
			if typ != websocket.MessageText || e != nil {
				q.t.Error("bad movement frame")
				return
			}
			select {
			case input <- v:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() { cancel(); _ = conn.CloseNow(); <-done }()
	tick, ack := uint64(0), uint64(0)
	publish := func() bool {
		tick++
		if in {
			p := indoorQAFrame(indoorQAGeneration, q.revision.Load())
			p.ServerTick = tick
			p.AckSeq = ack
			return qaWrite(q.t, conn, ctx, p)
		}
		return qaWrite(q.t, conn, ctx, FarmPose{Type: "farm_pose", Generation: farmQAGeneration, Revision: q.revision.Load(), AckSeq: ack, ServerTick: tick, X: 1469.5, Y: 808, Facing: protocol.DirectionDown})
	}
	if !publish() {
		return
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case m := <-input:
			ack = m.Seq
		case <-ticker.C:
			if in != (q.mode.Load() == 1) {
				return
			}
			if !publish() {
				return
			}
		}
	}
}
func (q *indoorQAMock) serveFurniture(w http.ResponseWriter, req *http.Request) {
	q.commandPosts.Add(1)
	v, e := protocol.DecodeCommand(req.Body)
	if e != nil || !isIndoorFurniture(v.Type) {
		q.t.Error("malformed furniture command", e)
		qaError(w, 400, protocol.CodeInvalidRequest)
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if old, ok := q.ledger[v.RequestID]; ok {
		if v.ExpectedRevision != old.request.ExpectedRevision || v.Type != old.request.Type || !bytes.Equal(v.Payload, old.request.Payload) {
			q.t.Error("replay changed retained intent")
			qaError(w, 409, protocol.CodeRequestConflict)
			return
		}
		if req.Header.Get(protocol.IndoorGenerationHeader) != "" {
			q.t.Error("receipt replay transmitted lease header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(old.body)
		return
	}
	if req.Header.Get(protocol.IndoorGenerationHeader) == "" {
		qaError(w, 403, protocol.CodeForbidden)
		return
	}
	if req.Header.Get(protocol.IndoorGenerationHeader) != strconv.FormatUint(indoorQAGeneration, 10) || v.ExpectedRevision != q.revision.Load() || q.mode.Load() != 1 {
		q.t.Error("bad furniture mode/header/revision")
		qaError(w, 403, protocol.CodeForbidden)
		return
	}
	payload, e := protocol.DecodeCommandPayload(v)
	if e != nil {
		q.t.Error(e)
		return
	}
	chair, _ := r.ActiveInteriorRoom().Find("interior.chair")
	result := domain.FurnitureMutationResult{}
	switch p := payload.(type) {
	case protocol.FurnitureBuyPayload:
		rules := &r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true}
		result = domain.FurnitureMutationResult{Decor: p.Decor, CoinDelta: -rules.CoinScale(chair.Price), StockDelta: 1}
	case protocol.FurniturePlacePayload:
		result = domain.FurnitureMutationResult{Decor: p.Decor, Placement: &protocol.FurnitureRef{PlacementID: 2, Decor: p.Decor, X: p.X, Y: p.Y}, StockDelta: -1}
	case protocol.FurnitureMovePayload:
		ref := p.Target
		ref.X = p.To.X
		ref.Y = p.To.Y
		result = domain.FurnitureMutationResult{Decor: ref.Decor, Placement: &ref}
	case protocol.FurnitureReclaimPayload:
		result = domain.FurnitureMutationResult{Decor: p.Target.Decor, Placement: &p.Target, StockDelta: 1}
	default:
		q.t.Error("unexpected payload")
		return
	}
	body, _ := json.Marshal(domain.Result{Affected: 1, Furniture: &result})
	out := protocol.CommandResponse{Revision: q.revision.Add(1), ServerTime: fixtureFarm().ServerTime, Result: body}
	raw, _ := json.Marshal(out)
	q.ledger[v.RequestID] = struct {
		request protocol.CommandRequest
		body    []byte
	}{v, raw}
	if q.corruptNextReceipt.Swap(false) {
		out.Result = json.RawMessage(`{"affected":1,"coin_delta":-999999}`)
		qaJSON(w, 200, out)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
func qaFurnitureIntent(t *testing.T, a Auth, n int, rev int64, k protocol.CommandType, p any, room *IndoorSocket) IndoorFurnitureIntent {
	t.Helper()
	b, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	v, e := NewIndoorFurnitureIntent(a, protocol.CommandRequest{RequestID: fmt.Sprintf("30000000-0000-4000-8000-%012d", n), ExpectedRevision: rev, Type: k, Payload: b}, room)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func indoorClientRegistry(t *testing.T) {
	t.Helper()
	old := rc.Active()
	v, e := rc.LoadDir("../../../content/river")
	if e != nil {
		t.Fatal(e)
	}
	if e = rc.Activate(v); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := rc.Activate(old); e != nil {
			t.Error(e)
		}
	})
}
func TestIndoorTransportActualTCPTransitionsFurnitureReplay(t *testing.T) {
	indoorClientRegistry(t)
	q, h, srv := newIndoorQAMock(t)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	farm, e := h.OpenFarmSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer farm.Close()
	wrong := q.a
	wrong.AccessToken = qaToken(8)
	if _, e = h.EnterIndoor(ctx, wrong, farm, 4); !errors.Is(e, ErrIdentity) {
		t.Fatal("wrong token used socket", e)
	}
	if _, e = h.EnterIndoor(ctx, q.a, farm, 3); e == nil {
		t.Fatal("stale entry admitted")
	}
	if q.enters.Load() != 0 {
		t.Fatal("invalid entry reached network")
	}
	// The private frame has no owner IDs; /me, not local token metadata,
	// must verify the requested identity before any indoor socket opens.
	mislabeled := q.a
	mislabeled.Account.ID = "wrong-owner"
	if _, e = h.OpenIndoorSocket(ctx, mislabeled); !errors.Is(e, ErrIdentity) {
		t.Fatal("mislabeled owner opened room", e)
	}
	if q.indoorOpens.Load() != 0 {
		t.Fatal("wrong owner hit room route")
	}

	entry, e := h.EnterIndoor(ctx, q.a, farm, 4)
	if e != nil || entry.Revision != 5 || entry.RoomID != indoorRoomV1 {
		t.Fatal("entry", entry, e)
	}
	// Success is only a receipt: explicitly establish real authorized room.
	room, e := h.OpenIndoorSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, room)
	if l, ok := room.Lease(); !ok || l.Generation != indoorQAGeneration {
		t.Fatal("lossy generation")
	}
	ref := protocol.FurnitureRef{PlacementID: 2, Decor: "interior.chair", X: 40, Y: 72}
	moved := ref
	moved.X = 48
	requests := []struct {
		k protocol.CommandType
		p any
	}{
		{protocol.CommandFurnitureBuy, protocol.FurnitureBuyPayload{Decor: ref.Decor}},
		{protocol.CommandFurniturePlace, protocol.FurniturePlacePayload{Decor: ref.Decor, X: ref.X, Y: ref.Y}},
		{protocol.CommandFurnitureMove, protocol.FurnitureMovePayload{Target: ref, To: protocol.FurnitureDestination{X: moved.X, Y: moved.Y}}},
		{protocol.CommandFurnitureReclaim, protocol.FurnitureReclaimPayload{Target: moved, Confirm: true}},
	}
	var original IndoorFurnitureIntent
	var originalReceipt protocol.CommandResponse
	rev := entry.Revision
	for n, v := range requests {
		waitIndoorReady(t, room, rev)
		intent := qaFurnitureIntent(t, q.a, n+1, rev, v.k, v.p, room)
		if n == 0 {
			original = intent
			copyQ := intent.Request()
			copyQ.Payload[0] = 'x'
		}
		out, e := h.IndoorFurnitureCommand(ctx, q.a, room, intent)
		if e != nil || out.Revision != rev+1 {
			t.Fatal("furniture", v.k, e, out)
		}
		if n == 0 {
			originalReceipt = out
		}
		rev++
	}
	waitIndoorReady(t, room, rev)
	fresh := qaFurnitureIntent(t, q.a, 7, rev, protocol.CommandFurnitureBuy, protocol.FurnitureBuyPayload{Decor: ref.Decor}, room)
	if _, e = h.ReplayIndoorFurniture(ctx, q.a, fresh); e == nil {
		t.Fatal("headerless replay executed fresh intent")
	}
	foreign := q.a
	foreign.Account.ID = "foreign"
	posts := q.commandPosts.Load()
	if _, e = h.ReplayIndoorFurniture(ctx, foreign, original); !errors.Is(e, ErrIdentity) {
		t.Fatal("wrong account replay", e)
	}
	if q.commandPosts.Load() != posts {
		t.Fatal("wrong account hit wire")
	}
	// Corrupt response after server commit: only exact retained replay recovers.
	waitIndoorReady(t, room, rev)
	q.corruptNextReceipt.Store(true)
	if _, e = h.IndoorFurnitureCommand(ctx, q.a, room, fresh); !errors.Is(e, ErrResponse) {
		t.Fatal("malformed receipt accepted", e)
	}
	replay, e := h.ReplayIndoorFurniture(ctx, q.a, fresh)
	if e != nil || replay.Revision != rev+1 {
		t.Fatal("lost response replay", e)
	}
	rev++
	waitIndoorReady(t, room, rev)
	if e = h.LeaveIndoor(ctx, q.a, room, rev-1); e == nil {
		t.Fatal("stale leave")
	}
	if q.leaves.Load() != 0 {
		t.Fatal("stale leave hit wire")
	}
	if e = h.LeaveIndoor(ctx, q.a, room, rev); e != nil {
		t.Fatal("leave", e)
	}
	if q.farmOpens.Load() != 1 {
		t.Fatal("leave optimistically opened farm")
	}
	back, e := h.OpenFarmSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer back.Close()
	retired, e := h.ReplayIndoorFurniture(ctx, q.a, original)
	if e != nil || retired.Revision != originalReceipt.Revision || !bytes.Equal(retired.Result, originalReceipt.Result) || !retired.ServerTime.Equal(originalReceipt.ServerTime) {
		t.Fatal("handoff receipt changed", e)
	}
	if q.revision.Load() != rev {
		t.Fatal("replayed new economy mutation")
	}
}

func TestIndoorAmbiguousTransitionsRecoveryNoAutomaticPost(t *testing.T) {
	q, h, srv := newIndoorQAMock(t)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	farm, e := h.OpenFarmSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer farm.Close()
	q.ambiguousEnter.Store(true)
	if _, e = h.EnterIndoor(ctx, q.a, farm, 4); !errors.Is(e, ErrResponse) {
		t.Fatal("invalid transition accepted", e)
	}
	if q.indoorOpens.Load() != 0 || q.enters.Load() != 1 {
		t.Fatal("entry retried/probed automatically")
	}
	recovery, e := h.RecoverIndoorMode(ctx, q.a)
	if e != nil || recovery.Mode != IndoorRecoveryRoom || recovery.Indoor == nil || recovery.Farm != nil || recovery.Loaded.Farm.Revision != 5 {
		t.Fatal("indoor recovery", e)
	}
	room := recovery.Indoor
	defer closeIndoorQA(t, room)
	waitIndoorReady(t, room, 5)
	q.ambiguousLeave.Store(true)
	if e = h.LeaveIndoor(ctx, q.a, room, 5); e == nil {
		t.Fatal("ambiguous leave called success")
	}
	if q.leaves.Load() != 1 || q.farmOpens.Load() != 1 {
		t.Fatal("leave auto replayed or opened farm")
	}
	recovery, e = h.RecoverIndoorMode(ctx, q.a)
	if e != nil || recovery.Mode != IndoorRecoveryFarm || recovery.Indoor != nil || recovery.Farm == nil || recovery.Loaded.Farm.Revision != 5 {
		t.Fatal("farm recovery", e)
	}
	defer recovery.Farm.Close()
	if q.enters.Load() != 1 || q.leaves.Load() != 1 {
		t.Fatal("recovery repeated transition POST")
	}
}

func TestIndoorRecoveryUnknownNeverProbesFarm(t *testing.T) {
	a := fixtureAuth()
	for _, tc := range []struct {
		name   string
		status int
		raw    string
	}{
		{"unknown-403", 403, `{"error":{"code":"UNKNOWN","message":"fake"}}`},
		{"malformed-403", 403, `{"error":{"code":"FORBIDDEN","message":"fake"}`},
		{"wrong-status", 503, `{"error":{"code":"FORBIDDEN","message":"fake"}}`},
		{"unauth", 401, `{"error":{"code":"UNAUTHENTICATED","message":"fake"}}`},
		{"large-403", 403, `{"error":{"code":"FORBIDDEN","message":"fake"}}` + strings.Repeat(" ", 1024)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var farms atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case protocol.RouteMe:
					qaJSON(w, 200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
				case protocol.RouteIndoorWS:
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.raw)
				case protocol.RouteFarmWS:
					farms.Add(1)
					w.WriteHeader(403)
				default:
					t.Error("unexpected route", req.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			got, e := h.RecoverIndoorMode(context.Background(), a)
			if e == nil || got.Mode != IndoorRecoveryUnknown || got.Farm != nil || got.Indoor != nil || farms.Load() != 0 {
				t.Fatal("unknown mode inferred farm", got, e)
			}
		})
	}
}

func TestIndoorSocketRejectsStaleAndInventedFrames(t *testing.T) {
	a := fixtureAuth()
	for _, tc := range []struct {
		name   string
		mutate func(*protocol.IndoorPose)
		binary bool
	}{
		{"future-ack", func(p *protocol.IndoorPose) { p.AckSeq = 99 }, false},
		{"wrong-generation", func(p *protocol.IndoorPose) { p.Generation++ }, false},
		{"duplicate-tick", func(p *protocol.IndoorPose) { p.ServerTick = 1 }, false},
		{"revision-regression", func(p *protocol.IndoorPose) { p.Revision-- }, false},
		{"wrong-room", func(p *protocol.IndoorPose) { p.RoomID = "fake" }, false},
		{"binary", func(p *protocol.IndoorPose) {}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inject := make(chan struct{})
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == protocol.RouteMe {
					qaJSON(w, 200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
					return
				}
				conn, e := websocket.Accept(w, req, nil)
				if e != nil {
					return
				}
				defer conn.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				p := indoorQAFrame(indoorQAGeneration, 5)
				if !qaWrite(t, conn, ctx, p) {
					return
				}
				select {
				case <-inject:
				case <-ctx.Done():
					return
				}
				p.ServerTick++
				tc.mutate(&p)
				b, _ := json.Marshal(p)
				typ := websocket.MessageText
				if tc.binary {
					typ = websocket.MessageBinary
				}
				_ = conn.Write(ctx, typ, b)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			s, e := h.OpenIndoorSocket(context.Background(), a)
			if e != nil {
				t.Fatal(e)
			}
			defer closeIndoorQA(t, s)
			defer close(release)
			close(inject)
			select {
			case <-s.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("malformed frame not terminal")
			}
			if !errors.Is(s.Err(), ErrResponse) {
				t.Fatal("invalid frame accepted", s.Err())
			}
			if _, ok := s.LatestPose(); ok {
				t.Fatal("stale mailbox exposed")
			}
		})
	}
}

func TestIndoorRecoveryRejectsWrongOwnedReadAndStaleRevision(t *testing.T) {
	a := fixtureAuth()
	for _, which := range []string{"wrong-account", "wrong-farm", "stale-revision"} {
		t.Run(which, func(t *testing.T) {
			var wsOpened atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case protocol.RouteMe:
					p := Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
					if which == "wrong-account" {
						p.Account.ID = "other"
					}
					qaJSON(w, 200, p)
				case protocol.RouteIndoorWS:
					wsOpened.Add(1)
					c, e := websocket.Accept(w, req, nil)
					if e != nil {
						return
					}
					defer c.CloseNow()
					ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					defer cancel()
					if !qaWrite(t, c, ctx, indoorQAFrame(indoorQAGeneration, 5)) {
						return
					}
					_, _, _ = c.Read(ctx)
				case protocol.RouteFarm:
					f := fixtureFarm()
					f.Revision = 5
					if which == "wrong-farm" {
						f.FarmID = "other"
					} else if which == "stale-revision" {
						f.Revision = 4
					}
					qaJSON(w, 200, f)
				default:
					t.Error("unexpected probe", req.URL.Path)
					qaError(w, 500, protocol.CodeInternal)
				}
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			got, e := h.RecoverIndoorMode(context.Background(), a)
			if e == nil || got.Mode != IndoorRecoveryUnknown || got.Indoor != nil || got.Farm != nil {
				t.Fatal("invalid owned view promoted to active mode", e)
			}
			if which == "wrong-account" && wsOpened.Load() != 0 {
				t.Fatal("wrong identity opened socket")
			}
		})
	}
}

func TestIndoorSocketSilentFrameTimeoutStopsAndRejectsStalePreflight(t *testing.T) {
	a := fixtureAuth()
	var posts, frames atomic.Int64
	seen := make(chan protocol.MoveRequest, 8)
	serverDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case protocol.RouteMe:
			qaJSON(w, 200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
		case protocol.RouteIndoorWS:
			defer close(serverDone)
			c, e := websocket.Accept(w, req, nil)
			if e != nil {
				return
			}
			defer c.CloseNow()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if !qaWrite(t, c, ctx, indoorQAFrame(indoorQAGeneration, 5)) {
				return
			}
			// Real TCP stream remains open and reads outgoing input but never
			// returns another valid authoritative pose, even for keepalives.
			for {
				typ, b, e := c.Read(ctx)
				if e != nil {
					return
				}
				q, e := protocol.DecodeMove(b)
				if typ != websocket.MessageText || e != nil {
					t.Error("invalid input frame")
					return
				}
				frames.Add(1)
				select {
				case seen <- q:
				default:
				}
			}
		case protocol.RouteIndoorLeave, protocol.RouteFarmCommands:
			posts.Add(1)
			w.WriteHeader(500)
		default:
			t.Error("unexpected route", req.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, e := h.OpenIndoorSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, s)
	if gen, e := h.indoorGeneration(a, s, 5); e != nil || gen != indoorQAGeneration {
		t.Fatal("fresh stopped pose not admitted", gen, e)
	}
	intent := qaFurnitureIntent(t, a, 99, 5, protocol.CommandFurnitureBuy, protocol.FurnitureBuyPayload{Decor: "interior.chair"}, s)
	if !s.SetDirection(protocol.DirectionUp) {
		t.Fatal("fresh direction rejected")
	}
	select {
	case q := <-seen:
		if q.Direction != protocol.DirectionUp {
			t.Fatal(q)
		}
	case <-ctx.Done():
		t.Fatal("no first input")
	}
	started := time.Now()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("silent socket never stopped")
	}
	if time.Since(started) > 2500*time.Millisecond || !errors.Is(s.Err(), ErrTransport) {
		t.Fatal("silent read did not fail closed", s.Err())
	}
	if _, ok := s.LatestPose(); ok {
		t.Fatal("stale pose still exposed")
	}
	if _, ok := s.Lease(); ok {
		t.Fatal("stale lease still exposed")
	}
	if s.SetDirection(protocol.DirectionUp) || s.ConfirmPhysicalNeutral() {
		t.Fatal("stale socket accepted movement")
	}
	if e = h.LeaveIndoor(ctx, a, s, 5); e == nil {
		t.Fatal("stale preflight admitted exit")
	}
	if _, e = NewIndoorFurnitureIntent(a, intent.Request(), s); e == nil {
		t.Fatal("stale constructor minted authority")
	}
	if _, e = h.IndoorFurnitureCommand(ctx, a, s, intent); e == nil {
		t.Fatal("stale preflight admitted furniture")
	}
	if posts.Load() != 0 {
		t.Fatal("stale preflight reached HTTP")
	}
	select {
	case <-serverDone:
	case <-ctx.Done():
		t.Fatal("server observed no close")
	}
	before := frames.Load()
	time.Sleep(2 * indoorSendInterval)
	if frames.Load() != before || before > 4 {
		t.Fatal("held non-stop heartbeat continued after stale", before, frames.Load())
	}
}

func TestIndoorSocketInitialFrameTimeout(t *testing.T) {
	a := fixtureAuth()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == protocol.RouteMe {
			qaJSON(w, 200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey})
			return
		}
		c, e := websocket.Accept(w, req, nil)
		if e != nil {
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _, _ = c.Read(ctx) // handshake succeeded, but never send a pose
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	s, e := h.OpenIndoorSocket(context.Background(), a)
	if s != nil || !errors.Is(e, ErrTransport) || time.Since(start) > 3*time.Second {
		t.Fatal("silent first frame not bounded", e, time.Since(start))
	}
}

func TestIndoorFurnitureCurrentCapabilityAndPriorUncertainty(t *testing.T) {
	indoorClientRegistry(t)
	q, h, srv := newIndoorQAMock(t)
	defer srv.Close()
	q.mode.Store(1)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	room, e := h.OpenIndoorSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, room)
	i := qaFurnitureIntent(t, q.a, 100, 4, protocol.CommandFurnitureBuy, protocol.FurnitureBuyPayload{Decor: "interior.chair"}, room)
	q.unbound.Store(true)
	out := ExecuteIndoorFurniture(ctx, h, q.a, i, room, false)
	if out.RetrySame || !modeNotSent(out.CommandErr) || q.commandPosts.Load() != 0 || out.Receipt != nil {
		t.Fatal("fresh unbound POST", out)
	}
	out = ExecuteIndoorFurniture(ctx, h, q.a, i, nil, true)
	if !out.RetrySame || !modeNotSent(out.CommandErr) || q.commandPosts.Load() != 0 || out.Receipt != nil {
		t.Fatal("prior uncertainty cleared", out)
	}
	q.unbound.Store(false)
	waitIndoorReady(t, room, 4)
	q.corruptNextReceipt.Store(true)
	out = ExecuteIndoorFurniture(ctx, h, q.a, i, room, false)
	if !out.RetrySame || out.Receipt != nil || q.commandPosts.Load() != 1 || q.revision.Load() != 5 {
		t.Fatal("commit with corrupt receipt", out)
	}
	room.Close()
	out = ExecuteIndoorFurniture(ctx, h, q.a, i, nil, true)
	if out.RetrySame || out.ReadErr != nil || out.Receipt == nil || out.Receipt.Revision != 5 || q.commandPosts.Load() != 2 || q.revision.Load() != 5 {
		t.Fatal("receipt-only failed", out)
	}
}
func TestIndoorAtomicStoppedWitnessRejectsPendingSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &IndoorSocket{ctx: ctx, lastReceived: time.Now(), pose: indoorQAFrame(indoorQAGeneration, 4), lease: IndoorLease{Generation: indoorQAGeneration}, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop}
	if _, _, ok := s.StoppedWitness(); !ok {
		t.Fatal("initial stop")
	}
	s.sending = 1
	s.pose.AckSeq = 1
	if _, _, ok := s.StoppedWitness(); ok {
		t.Fatal("in flight ACK accepted")
	}
	s.sending = 0
	s.sent = 1
	s.sentDirection = protocol.DirectionRight
	if _, _, ok := s.StoppedWitness(); ok {
		t.Fatal("move accepted as stopped")
	}
	s.sentDirection = protocol.DirectionStop
	if _, _, ok := s.StoppedWitness(); !ok {
		t.Fatal("acknowledged successful stop")
	}
}

func TestIndoorFreshFurnitureIntentCannotUseReplacementSocket(t *testing.T) {
	indoorClientRegistry(t)
	q, h, srv := newIndoorQAMock(t)
	defer srv.Close()
	q.mode.Store(1)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	first, e := h.OpenIndoorSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, first)
	i := qaFurnitureIntent(t, q.a, 101, 4, protocol.CommandFurnitureBuy, protocol.FurnitureBuyPayload{Decor: "interior.chair"}, first)
	first.Close()
	second, e := h.OpenIndoorSocket(ctx, q.a)
	if e != nil {
		t.Fatal(e)
	}
	defer closeIndoorQA(t, second)
	p, l, ok := second.StoppedWitness()
	if !ok || p.Revision != 4 || l.Generation != i.binding.generation || l.Connection == i.binding.connection {
		t.Fatal("same wire gen different local socket fixture", p, l, ok)
	}
	if _, e = h.IndoorFurnitureCommand(ctx, q.a, second, i); !modeNotSent(e) {
		t.Fatal("replacement fresh authority", e)
	}
	out := ExecuteIndoorFurniture(ctx, h, q.a, i, second, false)
	if !modeNotSent(out.CommandErr) || out.RetrySame || out.Receipt != nil || q.commandPosts.Load() != 0 {
		t.Fatal("replacement executor authority", out)
	}
	if _, e = h.ReplayIndoorFurniture(ctx, q.a, i); e == nil || q.commandPosts.Load() != 1 || q.revision.Load() != 4 {
		t.Fatal("receipt-only query changed room", e)
	}
}
