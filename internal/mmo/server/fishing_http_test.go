package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	fs "cozyfarm.local/golang/internal/mmo/fishingservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

// QA-only spawn override uses the real shipped sweep and stance, avoiding a
// long town walk in this transport test. Production navigator unchanged.
type pondWireNavigator struct{ town.RiverNavigator }

func (pondWireNavigator) Spawn() world.Vec { p := r.At(32, 119).Center(); p.Y += 5; return p }
func fishingRID(n int) string              { return fmt.Sprintf("10000000-0000-4000-8000-%012d", n) }
func newFishingWire(t *testing.T, townMode bool) (*farmWireHarness, *realtime.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	raw := &farmWireRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]farmWireReceipt{}}
	repo := &toolWireRepo{farmWireRepo: raw, deadline: map[string]time.Time{}}
	var h *TownHTTP
	s, e := farmservice.NewWithCadence(repo, clock, farmservice.CadenceOptions{ImpactGate: func(ctx context.Context, o, f, s string, run func() error) error {
		return h.impactGate(ctx, o, f, s, run)
	}})
	if e != nil {
		t.Fatal(e)
	}
	p := Principal{AccountID: fishingRID(100), SessionID: fishingRID(101), Username: "angler", FarmID: fishingRID(102)}
	alt := p
	alt.SessionID = fishingRID(103)
	other := Principal{AccountID: fishingRID(200), SessionID: fishingRID(201), Username: "other", FarmID: fishingRID(202)}
	for _, who := range []Principal{p, other} {
		snap, e := s.Starter(ctx, who.AccountID, who.FarmID)
		if e != nil {
			t.Fatal(e)
		}
		f := domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data}
		state, e := domain.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		state.Player = r.FarmTownGate().Center()
		f.Data, e = json.Marshal(state)
		if e != nil {
			t.Fatal(e)
		}
		if !townMode {
			f, _, e = domain.StageFishingTownIntroduce(ctx, f, clock.Now(), domain.TownCommandPose{Position: r.At(32, 119).Center(), Facing: protocol.DirectionUp}, domain.FishingIntent{Action: domain.FishingIntroduce, Confirm: true})
			if e != nil {
				t.Fatal(e)
			}
			pos := r.At(94, 145).Center()
			pos.Y += 5
			f, e = domain.CheckpointPose(ctx, f, pos)
			if e != nil {
				t.Fatal(e)
			}
		}
		snap.Data = f.Data
		snap.LastSimulatedAt = f.LastSimulatedAt
		raw.farms[who.FarmID] = snap
	}
	token, alternate, otherToken := strings.Repeat("A", 43), strings.Repeat("C", 43), strings.Repeat("B", 43)
	au := &socketAuth{users: map[string]Principal{token: p, alternate: alt, otherToken: other}}
	ln := openTownTestListener(t)
	h, e = NewFarmTownHTTP(ctx, NewHandler(au, farmAdapter{s}), town.NewService(pondWireNavigator{}))
	if e != nil {
		ln.Close()
		t.Fatal(e)
	}
	if e = h.startFishing(repo, clock); e != nil {
		t.Fatal(e)
	}
	h.startToolWorkers()
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); h.Close(); <-done })
	return &farmWireHarness{h: h, repo: raw, auth: au, p: p, other: other, token: token, alt: alternate, otherToken: otherToken, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}, clock
}
func callFishing(t *testing.T, q *farmWireHarness, path, token, header string, generation uint64, body string, want int) []byte {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, q.url+path, strings.NewReader(body))
		if e != nil {
			stop()
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if generation != 0 {
			req.Header.Set(header, strconv.FormatUint(generation, 10))
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			stop()
			t.Fatal(e)
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		stop()
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode == 503 && want != 503 && time.Now().Before(until) {
			time.Sleep(25 * time.Millisecond)
			continue
		}
		if resp.StatusCode != want {
			t.Fatalf("%s status=%d want=%d body=%s", path, resp.StatusCode, want, b)
		}
		return b
	}
}
func fishStartBody(id string, rev int64) string {
	return fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"mode":"easy"}`, id, rev)
}
func fishHandleBody(h *protocol.FishingHandleRequest) string {
	return fmt.Sprintf(`{"start_request_id":%q,"generation":%d}`, h.StartRequestID, h.Generation)
}
func fishInputBody(h *protocol.FishingHandleRequest, seq int, down bool) string {
	return fmt.Sprintf(`{"start_request_id":%q,"generation":%d,"seq":%d,"down":%t}`, h.StartRequestID, h.Generation, seq, down)
}
func fishActionBody(id string, rev int64, action string, cast uint64, confirm bool) string {
	return fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"action":%q,"cast_id":%d,"confirm":%t}`, id, rev, action, cast, confirm)
}
func committedFishState(t *testing.T, q *farmWireHarness) (*r.State, int64) {
	t.Helper()
	s, e := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
	if e != nil {
		t.Fatal(e)
	}
	v, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
	if e != nil || v.InTown() {
		t.Fatal("nonprivate state", e)
	}
	return v, s.Revision
}
func finishFishingWire(t *testing.T, q *farmWireHarness, h *protocol.FishingHandleRequest, header string, g uint64) *protocol.FishingCatch {
	t.Helper()
	callFishing(t, q, protocol.RouteFishingInput, q.token, header, g, fishInputBody(h, 1, false), 200)
	deadline := time.Now().Add(12 * time.Second)
	hook := false
	for time.Now().Before(deadline) {
		raw := callFishing(t, q, protocol.RouteFishingStatus, q.token, header, g, fishHandleBody(h), 200)
		if bytes.Contains(raw, []byte(`"seed"`)) || bytes.Contains(raw, []byte(`"Pending"`)) {
			t.Fatal("private status")
		}
		var status fishingStatus
		if e := json.Unmarshal(raw, &status); e != nil {
			t.Fatal(e)
		}
		if status.Phase == "landed" {
			if status.Catch == nil || status.Catch.Quantity != 1 || len(status.Receipt) == 0 {
				return nil
			}
			return status.Catch
		}
		if status.View == nil || status.Catch != nil || len(status.Receipt) != 0 {
			t.Fatal("precommit result", status)
		}
		if !hook && status.View.Phase == uint8(r.FishingBite) {
			callFishing(t, q, protocol.RouteFishingInput, q.token, header, g, fishInputBody(h, 2, true), 200)
			hook = true
		}
		time.Sleep(65 * time.Millisecond)
	}
	t.Fatal("no landed catch")
	return nil
}
func TestFishingActualTCPFarmLeaseReplayMotionAndClaim(t *testing.T) {
	q, _ := newFishingWire(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	g := initial.Generation
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	// A wall-clock sleep can miss the scheduler tick under race/load. Wait
	// for server-confirmed facing instead of assuming a tick has occurred.
	farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
	farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
	pose := farmReadPose(t, c, func(v farmservice.FarmPose) bool {
		return v.AckSeq >= 2 && !v.Moving && v.Facing == protocol.DirectionUp
	})
	if r.Locate(world.Vec{X: pose.X, Y: pose.Y}) != r.At(94, 145) {
		t.Fatal("not at pier", pose)
	}
	callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g+1, fishStartBody(fishingRID(1), 0), 403)
	callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g, `{"request_id":"10000000-0000-4000-8000-000000000001","expected_revision":0,"mode":"easy","seed":1}`, 400)
	var ack fishingAck
	raw := callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(1), 0), 200)
	if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
		t.Fatal(raw)
	}
	state, rev := committedFishState(t, q)
	if rev != 1 || state.Fishing.Progress.CastSerial != 1 || state.Fishing.Progress.Pending != nil {
		t.Fatal("serial")
	}
	var replay fishingAck
	raw = callFishing(t, q, protocol.RouteFishingStart, q.alt, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(1), 0), 200)
	if json.Unmarshal(raw, &replay) != nil || replay.Handle != nil || !bytes.Equal(ack.Receipt, replay.Receipt) {
		t.Fatal("account owner replay", string(raw))
	}
	callFishing(t, q, protocol.RouteFishingInput, q.token, protocol.FarmGenerationHeader, g+1, fishInputBody(ack.Handle, 900, true), 403)
	// Delayed duplicate movement seq1 must not cancel the new cast.
	farmSend(t, c, `{"type":"move","seq":1,"direction":"left"}`)
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 200)
	catch := finishFishingWire(t, q, ack.Handle, protocol.FarmGenerationHeader, g)
	if catch == nil || catch.Spot != r.FishingLakePier {
		t.Fatal(catch)
	}
	state, rev = committedFishState(t, q)
	if rev != 2 || state.Fishing.Progress.Pending == nil || state.Fishing.Progress.Pending.CastID != catch.CastID {
		t.Fatal("land")
	}
	item, _ := r.FishingItemForSpecies(catch.Species)
	qty := state.BagQty(item)
	body := fishActionBody(fishingRID(2), 2, "claim", catch.CastID, false)
	claim := callFishing(t, q, protocol.RouteFishingAction, q.token, protocol.FarmGenerationHeader, g, body, 200)
	again := callFishing(t, q, protocol.RouteFishingAction, q.alt, protocol.FarmGenerationHeader, 0, body, 200)
	state, rev = committedFishState(t, q)
	if rev != 3 || state.BagQty(item) != qty+1 || !bytes.Equal(claim, again) {
		t.Fatal("claim/replay")
	}
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 403)
}
func TestFishingActualTCPTownLeasePrivateGateAndHandoff(t *testing.T) {
	q, _ := newFishingWire(t, true)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	gate, _ := committedFishState(t, q)
	var join protocol.JoinResponse
	raw := q.call(t, http.MethodPost, protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	if json.Unmarshal(raw, &join) != nil {
		t.Fatal(raw)
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	head := http.Header{"Authorization": []string{"Bearer " + q.token}}
	townConn, _, e := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: head, Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
	stop()
	if e != nil {
		t.Fatal(e)
	}
	defer townConn.CloseNow()
	ctx, stop = context.WithTimeout(context.Background(), 2*time.Second)
	raw = farmReadRaw(t, townConn, ctx)
	stop()
	var lease struct {
		Type       string `json:"type"`
		Generation uint64 `json:"generation"`
	}
	if json.Unmarshal(raw, &lease) != nil || lease.Type != "town_fishing_lease" || lease.Generation == 0 {
		t.Fatal(raw)
	}
	g := lease.Generation
	o := newTownWireObserver(townConn, join.PublicActorID)
	ctx, stop = context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_ = o.next(t, ctx)
	farmSend(t, townConn, `{"type":"move","seq":1,"direction":"up"}`)
	for {
		if o.next(t, ctx).peer.Facing == protocol.DirectionUp {
			break
		}
	}
	farmSend(t, townConn, `{"type":"move","seq":2,"direction":"stop"}`)
	for {
		v := o.next(t, ctx)
		if v.peer.Facing == protocol.DirectionUp && v.peer.Motion == protocol.MotionIdle {
			break
		}
	}
	intro := fishActionBody(fishingRID(1), 0, "introduce", 0, true)
	callFishing(t, q, protocol.RouteFishingAction, q.token, protocol.TownGenerationHeader, g, intro, 200)
	state, rev := committedFishState(t, q)
	if rev != 1 || state.Player != gate.Player || state.Fishing == nil {
		t.Fatal("intro private")
	}
	var ack fishingAck
	raw = callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.TownGenerationHeader, g, fishStartBody(fishingRID(2), 1), 200)
	if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
		t.Fatal(raw)
	}
	catch := finishFishingWire(t, q, ack.Handle, protocol.TownGenerationHeader, g)
	if catch == nil || catch.Spot != r.FishingTownPond {
		t.Fatal(catch)
	}
	state, rev = committedFishState(t, q)
	if rev != 3 || state.Player != gate.Player || state.Fishing.Progress.Pending == nil {
		t.Fatal("town projection leaked")
	}
	callFishing(t, q, protocol.RouteFishingAction, q.token, protocol.TownGenerationHeader, g, fishActionBody(fishingRID(3), 3, "release", catch.CastID, true), 200)
	state, rev = committedFishState(t, q)
	if rev != 4 || state.Player != gate.Player || state.Fishing.Progress.Pending != nil {
		t.Fatal("release")
	}
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.TownGenerationHeader, g, fishHandleBody(ack.Handle), 403)
	// A stale generation cannot mutate after replacement; exact old receipt can
	// still be replayed without live mode. No new serial on replay.
	_ = townConn.CloseNow()
	o.waitClosed(t)
	raw = callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.TownGenerationHeader, 0, fishStartBody(fishingRID(2), 1), 200)
	var replay fishingAck
	if json.Unmarshal(raw, &replay) != nil || replay.Handle != nil || !bytes.Equal(replay.Receipt, ack.Receipt) {
		t.Fatal(raw)
	}
}

func TestFishingActualTCPCancelAndNoIdleRepositoryIO(t *testing.T) {
	q, clock := newFishingWire(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	first := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	g := first.Generation
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	// A wall-clock sleep can miss the scheduler tick under race/load. Wait
	// for server-confirmed facing instead of assuming a tick has occurred.
	farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
	farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
	farmReadPose(t, c, func(v farmservice.FarmPose) bool {
		return v.AckSeq >= 2 && !v.Moving && v.Facing == protocol.DirectionUp
	})
	var ack fishingAck
	raw := callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(1), 0), 200)
	if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
		t.Fatal(raw)
	}
	q.repo.mu.Lock()
	reads, commits := q.repo.reads, q.repo.commits
	q.repo.mu.Unlock()
	callFishing(t, q, protocol.RouteFishingInput, q.token, protocol.FarmGenerationHeader, g, fishInputBody(ack.Handle, 1, false), 200)
	time.Sleep(300 * time.Millisecond)
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 200)
	q.repo.mu.Lock()
	afterReads, afterCommits := q.repo.reads, q.repo.commits
	q.repo.mu.Unlock()
	if reads != afterReads || commits != afterCommits {
		t.Fatal("idle tick/input/status repository I/O", reads, afterReads, commits, afterCommits)
	}
	// Ordinary within-minute GET leaves cast live. Catch-up writes cancel it.
	// The 60 Hz fishing worker may transiently hold the same account gate.
	// Use the existing bounded identical-GET retry driver; still require a
	// successful full response at the exact durable revisions (no write retry).
	conditionalModeGET(t, q, q.token, "", 200).full(t, q, 1, false)
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 200)
	clock.Advance(time.Minute)
	conditionalModeGET(t, q, q.token, "", 200).full(t, q, 2, false)
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 403)
	s, rev := committedFishState(t, q)
	if rev != 2 || s.Fishing.Progress.Pending != nil || s.Fishing.Progress.CastSerial != 1 {
		t.Fatal("sync cancel", rev)
	}
	raw = callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(2), 2), 200)
	if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
		t.Fatal(raw)
	}
	farmSend(t, c, `{"type":"move","seq":3,"direction":"down"}`)
	farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq == 3 })
	callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 403)
	s, rev = committedFishState(t, q)
	if rev != 3 || s.Fishing.Progress.Pending != nil || s.Fishing.Progress.CastSerial != 2 {
		t.Fatal("movement cancel", rev)
	}
}

func TestFishingActualTCPRefreshedBearerCannotUseOldSocket(t *testing.T) {
	q, _ := newFishingWire(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	g := initial.Generation
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	// A wall-clock sleep can miss the scheduler tick under race/load. Wait
	// for server-confirmed facing instead of assuming a tick has occurred.
	farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
	farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
	farmReadPose(t, c, func(v farmservice.FarmPose) bool {
		return v.AckSeq >= 2 && v.Facing == protocol.DirectionUp && !v.Moving
	})
	var ack fishingAck
	raw := callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(1), 0), 200)
	if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
		t.Fatal(raw)
	}
	// Fake auth rotation retains exact durable session but changes bearer. The
	// production auth service supplies equivalent invalidated old access grant.
	replacement := strings.Repeat("D", 43)
	q.auth.mu.Lock()
	delete(q.auth.users, q.token)
	q.auth.users[replacement] = q.p
	q.auth.mu.Unlock()
	callFishing(t, q, protocol.RouteFishingInput, replacement, protocol.FarmGenerationHeader, g, fishInputBody(ack.Handle, 1, false), 403)
	callFishing(t, q, protocol.RouteFishingClose, replacement, protocol.FarmGenerationHeader, g, fishHandleBody(ack.Handle), 403)
	var replay fishingAck
	raw = callFishing(t, q, protocol.RouteFishingStart, replacement, protocol.FarmGenerationHeader, g, fishStartBody(fishingRID(1), 0), 200)
	if json.Unmarshal(raw, &replay) != nil || replay.Handle != nil || !bytes.Equal(replay.Receipt, ack.Receipt) {
		t.Fatal(raw)
	}
	farmWaitClosed(t, c)
	until := time.Now().Add(2 * time.Second)
	for q.h.fishing.controller.ActiveHeld(q.p.AccountID, q.p.FarmID).Generation != 0 && time.Now().Before(until) {
		time.Sleep(20 * time.Millisecond)
	}
	if q.h.fishing.controller.ActiveHeld(q.p.AccountID, q.p.FarmID).Generation != 0 {
		t.Fatal("stale session retained cast")
	}
	s, rev := committedFishState(t, q)
	if rev != 1 || s.Fishing.Progress.CastSerial != 1 || s.Fishing.Progress.Pending != nil {
		t.Fatal("revoked cast landed")
	}
}

func TestFishingTerminalCleanupCannotEvictUnrelatedCatch(t *testing.T) {
	id := fs.Identity{Owner: fishingRID(100), Farm: fishingRID(101), Session: fishingRID(102)}
	h := fs.Handle{Identity: id, Generation: 1, StartRequestID: fishingRID(1)}
	f := &fishingHTTP{slots: map[string]fishingSlot{id.Farm: {handle: h, terminal: &fs.Step{Landed: &r.FishingCatch{CastID: 7}, Receipt: &storage.Receipt{Revision: 12}}}}}
	f.clearConsumedTerminal(id.Owner, id.Farm, 6, 13)
	f.clearConsumedTerminal(fishingRID(200), id.Farm, 7, 13)
	f.clearConsumedTerminal(id.Owner, id.Farm, 7, 12)
	if f.get(id.Farm).handle != h {
		t.Fatal("unrelated or uncommitted cleanup evicted terminal")
	}
	f.clearConsumedTerminal(id.Owner, id.Farm, 7, 13)
	if f.get(id.Farm).handle.Generation != 0 {
		t.Fatal("matching consumed terminal retained")
	}
}
