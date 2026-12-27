package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

type farmWireReceipt struct {
	hash    [32]byte
	receipt storage.Receipt
}

// The fake implements the documented storage contract for focused service
// tests only. Real Postgres tests are independent and required for M1.
type farmWireRepo struct {
	mu                       sync.Mutex
	farms                    map[string]storage.Snapshot
	receipts                 map[string]farmWireReceipt
	failCommit               bool
	failRead                 bool
	reads                    int
	commits                  int
	blockApply, blockEntered chan struct{}
}

func farmWireCloneSnapshot(s storage.Snapshot) storage.Snapshot {
	s.Data = bytes.Clone(s.Data)
	return s
}
func farmWireCloneReceipt(s storage.Receipt) storage.Receipt {
	s.Response = bytes.Clone(s.Response)
	return s
}
func (f *farmWireRepo) GetFarm(_ context.Context, who, id string) (storage.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.failRead {
		return storage.Snapshot{}, storage.ErrUnavailable
	}
	s, ok := f.farms[id]
	if !ok || s.OwnerID != who {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return farmWireCloneSnapshot(s), nil
}
func (f *farmWireRepo) FarmByOwner(_ context.Context, who string) (storage.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.farms {
		if s.OwnerID == who {
			return farmWireCloneSnapshot(s), nil
		}
	}
	return storage.Snapshot{}, storage.ErrNotFound
}
func (f *farmWireRepo) Apply(ctx context.Context, who, id, req string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cur, ok := f.farms[id]
	if !ok || cur.OwnerID != who {
		return storage.Receipt{}, storage.ErrForbidden
	}
	key := id + "|" + req
	if saved, ok := f.receipts[key]; ok {
		if saved.hash != hash || saved.receipt.BaseRevision != rev {
			return storage.Receipt{}, storage.ErrRequestConflict
		}
		rec := farmWireCloneReceipt(saved.receipt)
		rec.Replayed = true
		return rec, nil
	}
	if cur.Revision != rev {
		return storage.Receipt{}, storage.ErrStaleRevision
	}
	next, response, err := mutate(farmWireCloneSnapshot(cur))
	if err != nil {
		return storage.Receipt{}, err
	}
	if err = ctx.Err(); err != nil {
		return storage.Receipt{}, err
	}
	if f.failCommit {
		return storage.Receipt{}, storage.ErrUnavailable
	}
	if f.blockApply != nil {
		wait, entered := f.blockApply, f.blockEntered
		f.blockApply, f.blockEntered = nil, nil
		close(entered)
		select {
		case <-wait:
		case <-ctx.Done():
			return storage.Receipt{}, ctx.Err()
		}
	}
	if next.Revision != cur.Revision || next.OwnerID != cur.OwnerID || next.FarmID != cur.FarmID {
		return storage.Receipt{}, storage.ErrInvalid
	}
	next.Revision++
	rec := storage.Receipt{RequestID: req, BaseRevision: rev, Revision: next.Revision, Response: response}
	f.farms[id] = farmWireCloneSnapshot(next)
	f.receipts[key] = farmWireReceipt{hash, farmWireCloneReceipt(rec)}
	f.commits++
	return farmWireCloneReceipt(rec), nil
}

type farmWireHarness struct {
	h                      *TownHTTP
	repo                   *farmWireRepo
	clock                  *realtime.FakeClock
	auth                   *socketAuth
	p, other               Principal
	token, alt, otherToken string
	url, ws                string
}

func farmWireStart(t *testing.T, portal bool) *farmWireHarness {
	return farmWireStartPrincipals(t, portal, Principal{"account-a", "session-a", "farmer-a", "farm-a"}, Principal{"account-b", "session-b", "farmer-b", "farm-b"})
}

func farmWireStartPrincipals(t *testing.T, portal bool, a, b Principal) *farmWireHarness {
	t.Helper()
	repo := &farmWireRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]farmWireReceipt{}}
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	service, err := farmservice.New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Principal{a, b} {
		snap, err := service.Starter(context.Background(), p.AccountID, p.FarmID)
		if err != nil {
			t.Fatal(err)
		}
		if portal && p == a {
			gate := r.FarmTownGate().Center()
			qa, err := domain.CheckpointPose(context.Background(), domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data}, gate)
			if err != nil {
				t.Fatal("trusted portal setup", err)
			}
			snap.Data = qa.Data
		}
		repo.farms[p.FarmID] = snap
	}
	ta, tb, tc := strings.Repeat("A", 43), strings.Repeat("B", 43), strings.Repeat("C", 43)
	alt := a
	alt.SessionID = "other-session-a"
	au := &socketAuth{users: map[string]Principal{ta: a, tb: b, tc: alt}}
	ln := openTownTestListener(t)
	h, err := NewFarmTownHTTP(context.Background(), NewHandler(au, farmAdapter{service}), town.NewService(town.RiverNavigator{}))
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	// Separate test focus on transitions; stock limiter is independently tested.
	h.joinRate = newTownRate(8192, 100, 100)
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		stopped := make(chan struct{})
		go func() { h.Close(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(8 * time.Second):
			t.Error("farm shutdown timeout")
		}
		<-done
	})
	return &farmWireHarness{h: h, repo: repo, clock: clock, auth: au, p: a, other: b, token: ta, alt: tc, otherToken: tb, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}
}
func (q *farmWireHarness) call(t *testing.T, method, path, token, body string, want int, headers ...testModeHeader) []byte {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, method, q.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, h := range headers {
		req.Header.Add(h.name, h.value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s status=%d want=%d", path, resp.StatusCode, want)
	}
	return raw
}
func (q *farmWireHarness) dial(t *testing.T, path, token, origin string, want int) *websocket.Conn {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	head := http.Header{}
	if token != "" {
		head.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		head.Set("Origin", origin)
	}
	c, res, err := websocket.Dial(ctx, q.ws+path, &websocket.DialOptions{HTTPHeader: head, CompressionMode: websocket.CompressionDisabled})
	if want != 101 {
		if c != nil {
			_ = c.CloseNow()
			t.Fatal("unauthorized upgrade")
		}
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		if err == nil || res == nil || res.StatusCode != want {
			t.Fatalf("upgrade status != %d", want)
		}
		return nil
	}
	if err != nil {
		t.Fatal("upgrade failed", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}
func farmSend(t *testing.T, c *websocket.Conn, s string) {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := c.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}
func farmReadRaw(t *testing.T, c *websocket.Conn, ctx context.Context) []byte {
	t.Helper()
	typ, raw, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		t.Fatal("snapshot receive", err)
	}
	return raw
}
func farmReadPose(t *testing.T, c *websocket.Conn, pred func(farmservice.FarmPose) bool) farmservice.FarmPose {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	for {
		raw := farmReadRaw(t, c, ctx)
		if strings.Contains(string(raw), "account-") || strings.Contains(string(raw), "session-") || strings.Contains(string(raw), "farm-a") || strings.Contains(string(raw), "farm-b") {
			t.Fatal("private metadata leaked")
		}
		var pose farmservice.FarmPose
		if err := json.Unmarshal(raw, &pose); err != nil || pose.Type != "farm_pose" || pose.Generation == 0 {
			t.Fatal("invalid farm pose")
		}
		if pred(pose) {
			return pose
		}
	}
}
func farmWaitClosed(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	for {
		_, _, err := c.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal("socket did not close")
			}
			return
		}
	}
}
func farmCmd(id string, rev int64) string {
	return fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"type":"sow","payload":{"row":61,"col":97,"crop_id":0}}`, id, rev)
}
func TestFarmWSActualMovementCommandsCheckpointAndIsolation(t *testing.T) {
	q := farmWireStart(t, false)
	q.dial(t, protocol.RouteFarmWS, "", "", 401)
	q.dial(t, protocol.RouteFarmWS+"?token=not-real", q.token, "", 400)
	q.dial(t, protocol.RouteFarmWS, q.token, q.url, 403)
	a := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	b := q.dial(t, protocol.RouteFarmWS, q.otherToken, "", 101)
	any := func(farmservice.FarmPose) bool { return true }
	pa, pb := farmReadPose(t, a, any), farmReadPose(t, b, any)
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 400)
	q.repo.mu.Lock()
	reads, commits := q.repo.reads, q.repo.commits
	q.repo.mu.Unlock()
	farmSend(t, a, `{"type":"move","seq":1,"direction":"right"}`)
	farmSend(t, a, `{"type":"move","seq":1,"direction":"left"}`)
	moved := farmReadPose(t, a, func(p farmservice.FarmPose) bool {
		return p.AckSeq == 1 && p.X >= pa.X+2*farmservice.MovementStepPixels
	})
	if moved.Y != pa.Y || moved.Generation != pa.Generation || moved.Moving == false {
		t.Fatal("not authoritative cardinal movement")
	}
	farmSend(t, a, `{"type":"move","seq":2,"direction":"stop"}`)
	stopped := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 2 && !p.Moving })
	other := farmReadPose(t, b, any)
	if other.X != pb.X || other.Y != pb.Y || other.Generation != pb.Generation {
		t.Fatal("other farm moved")
	}
	q.repo.mu.Lock()
	if q.repo.reads != reads || q.repo.commits != commits {
		q.repo.mu.Unlock()
		t.Fatal("movement frames did database work")
	}
	q.repo.mu.Unlock()
	const id = "12345678-1234-4abc-8def-123456789ab1"
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, farmCmd(id, stopped.Revision), 403)
	first := q.call(t, "POST", protocol.RouteFarmCommands, q.token, farmCmd(id, stopped.Revision), 200, testGeneration(protocol.FarmGenerationHeader, stopped.Generation))
	// Receipts are owner-scoped, even with another live movement session.
	// A different authenticated session cannot consume the live pose for a new
	// command, but can retry the exact already committed request.
	cross := q.call(t, "POST", protocol.RouteFarmCommands, q.alt, farmCmd(id, stopped.Revision), 200)
	if !bytes.Equal(first, cross) {
		t.Fatal("same-owner cross-session receipt changed")
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, strings.Replace(farmCmd(id, stopped.Revision), `"crop_id":0`, `"crop_id":1`, 1), 409)
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, farmCmd("12345678-1234-4abc-8def-123456789ab2", stopped.Revision+1), 403)
	// A stale *new* UUID from an alternate session must not reconcile/suspend
	// the live socket even when the follow-up GetFarm would fail.
	q.repo.mu.Lock()
	q.repo.failRead = true
	q.repo.mu.Unlock()
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, farmCmd("12345678-1234-4abc-8def-123456789ab3", stopped.Revision), 409)
	q.repo.mu.Lock()
	q.repo.failRead = false
	q.repo.mu.Unlock()
	q.repo.mu.Lock()
	snap := q.repo.farms[q.p.FarmID]
	q.repo.mu.Unlock()
	state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil || state.Player.X != stopped.X || state.Player.Y != stopped.Y || snap.Revision != 1 || !state.Fields[r.At(61, 97).ID()].Planted {
		t.Fatal("command did not use exact live pose")
	}
	_ = farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.Revision == 1 })
	// Move again, then reconnect checkpoints and replaces the generation.
	farmSend(t, a, `{"type":"move","seq":3,"direction":"left"}`)
	_ = farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 3 && p.X < stopped.X })
	a2 := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	p2 := farmReadPose(t, a2, any)
	if p2.Generation == pa.Generation || p2.AckSeq != 0 || p2.Revision < 2 {
		t.Fatal("reconnect did not checkpoint/replace", p2)
	}
	farmWaitClosed(t, a)
	replay := q.call(t, "POST", protocol.RouteFarmCommands, q.token, farmCmd(id, stopped.Revision), 200)
	if !bytes.Equal(first, replay) {
		t.Fatal("receipt changed on replay")
	}
	farmSend(t, a2, `{"type":"move","seq":1,"direction":"stop","x":999999}`)
	farmWaitClosed(t, a2)
	q.call(t, "POST", protocol.RouteLogout, q.token, "", 204)
	q.dial(t, protocol.RouteFarmWS, q.token, "", 401)
	_ = farmReadPose(t, b, any)
	q.call(t, "POST", protocol.RouteLogout, q.otherToken, "", 204)
	farmWaitClosed(t, b)
}
func TestFarmTownActualPortalRoundtripAndSessionIsolation(t *testing.T) {
	q := farmWireStart(t, true)
	join := `{"channel_id":"town-001"}`
	q.call(t, "POST", protocol.RouteTownJoin, q.token, join, 403) // no live authoritative farm
	ac := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	a := farmReadPose(t, ac, func(farmservice.FarmPose) bool { return true })
	gate := r.FarmTownGate().Center()
	if a.X != gate.X || a.Y != gate.Y {
		t.Fatal("trusted QA gate checkpoint missing")
	}
	q.call(t, "POST", protocol.RouteTownJoin, q.alt, join, 403)
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-999"}`, 404)
	_ = farmReadPose(t, ac, func(farmservice.FarmPose) bool { return true })
	q.call(t, "POST", protocol.RouteTownJoin, q.token, join, 200)
	farmWaitClosed(t, ac)
	q.dial(t, protocol.RouteFarmWS, q.token, "", 403)
	q.dial(t, protocol.RouteFarmWS, q.alt, "", 403)
	q.call(t, "POST", protocol.RouteTownJoin, q.alt, join, 403)
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "", 403) // reservation without connected lease
	tc := q.dial(t, protocol.RouteTownWS, q.token, "", 101)
	readTown := func(c *websocket.Conn, pred func(protocol.TownPeer) bool) protocol.TownPeer {
		t.Helper()
		ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
		defer stop()
		for {
			var s protocol.TownSnapshot
			if err := json.Unmarshal(farmReadRaw(t, c, ctx), &s); err != nil || len(s.Peers) != 1 {
				t.Fatal("invalid town snapshot")
			}
			if pred(s.Peers[0]) {
				return s.Peers[0]
			}
		}
	}
	p := readTown(tc, func(protocol.TownPeer) bool { return true })
	if r.TownPortalReach(world.Vec{X: p.X, Y: p.Y}) {
		t.Fatal("test expected arrival away from exit")
	}
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "{}", 400)
	farmSend(t, tc, `{"type":"move","seq":1,"direction":"down"}`)
	_ = readTown(tc, func(p protocol.TownPeer) bool { return r.TownPortalReach(world.Vec{X: p.X, Y: p.Y}) })
	farmSend(t, tc, `{"type":"move","seq":2,"direction":"stop"}`)
	_ = readTown(tc, func(p protocol.TownPeer) bool {
		return p.Motion == protocol.MotionIdle && r.TownPortalReach(world.Vec{X: p.X, Y: p.Y})
	})
	q.call(t, "POST", protocol.RouteTownLeave, q.alt, "", 403)
	q.repo.mu.Lock()
	q.repo.failRead = true
	q.repo.mu.Unlock()
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "", 503)
	q.repo.mu.Lock()
	q.repo.failRead = false
	q.repo.mu.Unlock()
	if present, same := q.h.service.Membership(q.p.AccountID, q.p.SessionID); !present || !same {
		t.Fatal("failed return lost town membership")
	}
	q.dial(t, protocol.RouteFarmWS, q.token, "", 403)
	// Disconnect then return cannot use the stale lease; reconnect preserves
	// authoritative town position within grace.
	_ = tc.CloseNow()
	deadline := time.Now().Add(time.Second)
	for {
		q.h.mu.Lock()
		sock := q.h.sockets[q.p.AccountID]
		q.h.mu.Unlock()
		if sock == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("town socket cleanup stuck")
		}
		time.Sleep(time.Millisecond)
	}
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "", 403)
	tc2 := q.dial(t, protocol.RouteTownWS, q.token, "", 101)
	_ = readTown(tc2, func(p protocol.TownPeer) bool { return r.TownPortalReach(world.Vec{X: p.X, Y: p.Y}) })
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "{}", 204)
	farmWaitClosed(t, tc2)
	if present, _ := q.h.service.Membership(q.p.AccountID, q.p.SessionID); present {
		t.Fatal("return retained town actor")
	}
	back := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	again := farmReadPose(t, back, func(farmservice.FarmPose) bool { return true })
	if again.X != a.X || again.Y != a.Y || again.Generation == a.Generation {
		t.Fatal("return did not use durable verified gate")
	}
}

func TestFarmWSPeriodicCheckpointAndExpiredAuth(t *testing.T) {
	q := farmWireStart(t, false)
	a := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	init := farmReadPose(t, a, func(farmservice.FarmPose) bool { return true })
	farmSend(t, a, `{"type":"move","seq":1,"direction":"right"}`)
	first := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 1 && p.X > init.X })
	farmSend(t, a, `{"type":"move","seq":2,"direction":"stop"}`)
	stopped := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 2 && !p.Moving })
	// Keep reading the actual socket, including heartbeat pings, for a real
	// real-time checkpoint. No test clock acceleration or manual scheduler call.
	deadline, stop := context.WithTimeout(context.Background(), 36*time.Second)
	defer stop()
	for {
		var pose farmservice.FarmPose
		if err := json.Unmarshal(farmReadRaw(t, a, deadline), &pose); err != nil {
			t.Fatal(err)
		}
		if pose.X != stopped.X || pose.Y != stopped.Y || pose.Generation != init.Generation {
			t.Fatal("checkpoint moved player")
		}
		if pose.Revision > init.Revision {
			t.Logf("durable checkpoint visible at tick +%d (%.2fs server time)", pose.ServerTick-first.ServerTick, float64(pose.ServerTick-first.ServerTick)/farmservice.MovementTickHz)
			// Healthy codec/storage has a 2-second budget between 28s due
			// and the 30s target. This is a server-tick, not crash SLA.
			if pose.ServerTick > first.ServerTick+30*farmservice.MovementTickHz {
				t.Fatalf("dirty checkpoint late at tick %d from %d", pose.ServerTick, first.ServerTick)
			}
			break
		}
		if pose.ServerTick > first.ServerTick+30*farmservice.MovementTickHz {
			t.Fatal("periodic dirty checkpoint missing")
		}
	}
	q.repo.mu.Lock()
	snap, commits := q.repo.farms[q.p.FarmID], q.repo.commits
	q.repo.mu.Unlock()
	st, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil || commits != 1 || st.Player.X != stopped.X || st.Player.Y != stopped.Y {
		t.Fatal("periodic checkpoint persisted wrong pose")
	}
	q.auth.revoke(q.token)
	// Read until periodic auth denies; no generic session cancellation may
	// invalidate an otherwise authorized newer connection.
	rctx, end := context.WithTimeout(context.Background(), 4*time.Second)
	defer end()
	for {
		_, _, err = a.Read(rctx)
		if err != nil {
			if rctx.Err() != nil {
				t.Fatal("revoked token socket still live")
			}
			break
		}
	}
	next := q.dial(t, protocol.RouteFarmWS, q.alt, "", 101)
	p := farmReadPose(t, next, func(farmservice.FarmPose) bool { return true })
	if p.X != stopped.X || p.Y != stopped.Y || p.Generation == init.Generation {
		t.Fatal("new authenticated session did not recover checkpoint")
	}
}

func TestFarmModeEntryStaleAndBoundedAdmission(t *testing.T) {
	q := farmWireStart(t, true)
	// One active HTTP/farm mutation gate: concurrent same account commands
	// and reads return unavailable, not wait behind a slow SQL operation.
	release, acquired := q.h.accountGates.tryAcquire(q.p.AccountID)
	if !acquired {
		t.Fatal("test gate unavailable")
	}
	q.call(t, "GET", protocol.RouteFarm, q.token, "", 503)
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, farmCmd("12345678-1234-4abc-8def-123456789ab1", 0), 503)
	release()
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	_ = farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	q.repo.mu.Lock()
	q.repo.failRead = true
	q.repo.mu.Unlock()
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 503)
	q.repo.mu.Lock()
	q.repo.failRead = false
	snap := q.repo.farms[q.p.FarmID]
	snap.Revision++
	q.repo.farms[q.p.FarmID] = snap
	q.repo.mu.Unlock()
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 409)
	if p, _ := q.h.service.Membership(q.p.AccountID, q.p.SessionID); p {
		t.Fatal("stale farm entered town")
	}
	c2 := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	_ = farmReadPose(t, c2, func(farmservice.FarmPose) bool { return true })
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	farmWaitClosed(t, c2)
}

func TestFarmWSRejectsOversizeBinaryAndInputFlood(t *testing.T) {
	q := farmWireStart(t, false)
	for _, tc := range []struct {
		typ websocket.MessageType
		raw string
	}{
		{websocket.MessageText, strings.Repeat("x", protocol.MaxMoveMessageBytes+1)},
		{websocket.MessageBinary, `{"type":"move","seq":1,"direction":"right"}`},
	} {
		c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
		_ = farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		_ = c.Write(ctx, tc.typ, []byte(tc.raw))
		stop()
		farmWaitClosed(t, c)
	}
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	first := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	// Burst of stop frames: parser/rate guard must close instead of queueing.
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	for seq := 1; seq <= 100; seq++ {
		if err := c.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"type":"move","seq":%d,"direction":"stop"}`, seq))); err != nil {
			break
		}
	}
	stop()
	farmWaitClosed(t, c)
	q.repo.mu.Lock()
	snap, commits := q.repo.farms[q.p.FarmID], q.repo.commits
	q.repo.mu.Unlock()
	st, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil || commits != 0 || st.Player.X != first.X || st.Player.Y != first.Y {
		t.Fatal("malformed input or stop flood changed durable farm")
	}
}
