package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type mixedMetrics struct {
	mu        sync.Mutex
	durations map[string][]float64
	counts    map[string]int
}

func (m *mixedMetrics) count(key string) { m.mu.Lock(); m.counts[key]++; m.mu.Unlock() }
func (m *mixedMetrics) duration(key string, d time.Duration) {
	m.mu.Lock()
	m.durations[key] = append(m.durations[key], float64(d)/float64(time.Millisecond))
	m.mu.Unlock()
}
func (m *mixedMetrics) sample(key string, v float64) {
	m.mu.Lock()
	m.durations[key] = append(m.durations[key], v)
	m.mu.Unlock()
}
func (m *mixedMetrics) report(t *testing.T) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.counts))
	for k := range m.counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		t.Logf("COUNT %s=%d", k, m.counts[k])
	}
	keys = keys[:0]
	for k := range m.durations {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := m.durations[k]
		slices.Sort(v)
		n := len(v)
		t.Logf("SAMPLE %s n=%d min=%.2f p50=%.2f p95=%.2f max=%.2f", k, n, v[0], v[(n-1)/2], v[int(math.Ceil(.95*float64(n)))-1], v[n-1])
	}
}

type mixedPlayer struct {
	auth        protocol.AuthResponse
	room, actor string
	sock        *mixedStream
	returning   bool
	lastReq     protocol.ToolActionRequest
	lastReceipt []byte
}
type mixedStream struct {
	c          *websocket.Conn
	m          *mixedMetrics
	phase      *atomic.Int32
	allowed    map[string]string // immutable after setup; published by phase store
	room, self string
	mu         sync.Mutex
	townPose   protocol.TownPeer
	farmPose   farmservice.FarmPose
	observed   time.Time
	peers      int
	seq        uint64 // one writer per stream
	done       chan struct{}
	expected   atomic.Bool
}

func (s *mixedStream) close() { s.expected.Store(true); _ = s.c.CloseNow(); <-s.done }
func (s *mixedStream) move(ctx context.Context, d protocol.Direction) error {
	s.seq++
	req := protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: s.seq, Direction: d}
	raw, _ := json.Marshal(req)
	op, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	e := s.c.Write(op, websocket.MessageText, raw)
	if e != nil && ctx.Err() == nil {
		s.m.count("ws.write_error")
	} else {
		s.m.count("ws.move_sent")
	}
	return e
}
func (s *mixedStream) latest() (protocol.TownPeer, farmservice.FarmPose, int, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.townPose, s.farmPose, s.peers, s.observed
}
func (s *mixedStream) run(ctx context.Context) {
	defer close(s.done)
	var last time.Time
	var lastTick uint64
	var lastPos world.Vec
	var lastPhase int32
	var phaseStart time.Time
	var phaseTick uint64
	emitTickRate := func() {
		if lastPhase > 0 && !phaseStart.IsZero() && last.Sub(phaseStart) > time.Second {
			kind := "town"
			if s.room == "" {
				kind = "farm"
			}
			s.m.sample(fmt.Sprintf("p%d.%s.actual_tick_hz", lastPhase, kind), float64(lastTick-phaseTick)/last.Sub(phaseStart).Seconds())
		}
	}
	defer emitTickRate()
	for {
		typ, b, e := s.c.Read(ctx)
		if e != nil {
			if !s.expected.Load() && ctx.Err() == nil {
				s.m.count("ws.unexpected_close")
			}
			return
		}
		if typ != websocket.MessageText {
			s.m.count("invariant.nontext")
			return
		}
		now := time.Now()
		phase := s.phase.Load()
		if phase != lastPhase {
			emitTickRate()
			phaseStart = time.Time{}
		}
		var tick uint64
		var pos world.Vec
		kind := "town"
		s.mu.Lock()
		if s.room != "" {
			var snap protocol.TownSnapshot
			if json.Unmarshal(b, &snap) != nil || snap.Type != protocol.SnapshotMessageType || snap.ChannelID != s.room || len(snap.Peers) > protocol.MaxTownPeers {
				s.mu.Unlock()
				s.m.count("invariant.town_shape_room_cap")
				return
			}
			found := false
			seen := map[string]bool{}
			for _, p := range snap.Peers {
				if seen[p.PublicActorID] || (phase > 0 && s.allowed[p.PublicActorID] != s.room) {
					s.m.count("invariant.room_leak_duplicate")
				}
				seen[p.PublicActorID] = true
				if p.PublicActorID == s.self {
					s.townPose = p
					pos = world.Vec{X: p.X, Y: p.Y}
					found = true
				}
			}
			if !found {
				s.mu.Unlock()
				s.m.count("invariant.missing_self")
				return
			}
			if !r.TownSweepClear(pos, pos) {
				s.m.count("invariant.town_collision")
			}
			s.peers = len(snap.Peers)
			tick = snap.ServerTick
		} else {
			kind = "farm"
			var pose farmservice.FarmPose
			if json.Unmarshal(b, &pose) != nil || pose.Type != "farm_pose" || pose.Generation == 0 {
				s.mu.Unlock()
				s.m.count("invariant.farm_shape")
				return
			}
			if s.farmPose.Generation != 0 && pose.Generation != s.farmPose.Generation {
				s.m.count("invariant.generation_changed")
			}
			s.farmPose = pose
			tick = pose.ServerTick
			pos = world.Vec{X: pose.X, Y: pose.Y}
		}
		s.observed = now
		s.mu.Unlock()
		if phase > 0 {
			key := fmt.Sprintf("p%d.%s", phase, kind)
			s.m.count(key + ".frames")
			if lastPhase == phase && !last.IsZero() {
				if tick <= lastTick {
					s.m.count("invariant.tick_not_increasing")
				} else {
					gap := now.Sub(last)
					dt := tick - lastTick
					s.m.duration(key+".snapshot_gap_ms", gap)
					s.m.sample(key+".tick_delta", float64(dt))
					dx, dy := math.Abs(pos.X-lastPos.X), math.Abs(pos.Y-lastPos.Y)
					if dx+dy > float64(dt)*town.StepPixels+0.0001 {
						s.m.count("invariant.speed")
					}
					if kind == "town" && (dx == 0 || dy == 0) && !r.TownSweepClear(lastPos, pos) {
						s.m.count("invariant.town_sweep")
					}
				}
			}
		}
		if phaseStart.IsZero() {
			phaseStart, phaseTick = now, tick
		}
		last, lastTick, lastPos, lastPhase = now, tick, pos, phase
	}
}

type mixedRun struct {
	ctx      context.Context
	base, ws string
	client   *http.Client
	repo     *storage.Postgres
	m        *mixedMetrics
	phase    atomic.Int32
	allowed  map[string]string
}

func (q *mixedRun) send(method, path, token, gen string, v any) (int, []byte, error) {
	var body []byte
	if v != nil {
		var e error
		body, e = json.Marshal(v)
		if e != nil {
			return 0, nil, e
		}
	}
	req, e := http.NewRequestWithContext(q.ctx, method, q.base+path, bytes.NewReader(body))
	if e != nil {
		return 0, nil, e
	}
	if v != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if gen != "" {
		req.Header.Set(protocol.FarmGenerationHeader, gen)
	}
	start := time.Now()
	resp, e := q.client.Do(req)
	if e != nil {
		q.m.count(path + ".transport_error")
		return 0, nil, e
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
	q.m.duration(path+".http_ms", time.Since(start))
	q.m.count(fmt.Sprintf("%s.http_%d", path, resp.StatusCode))
	if e != nil {
		return resp.StatusCode, nil, e
	}
	return resp.StatusCode, raw, nil
}
func (q *mixedRun) call(method, path, token, gen string, v any, want int) ([]byte, error) {
	code, b, e := q.send(method, path, token, gen, v)
	if e != nil {
		return nil, fmt.Errorf("%s transport", path)
	}
	if code != want {
		return nil, fmt.Errorf("%s status=%d expected=%d", path, code, want)
	}
	return b, nil
}
func (q *mixedRun) connect(p *mixedPlayer, room string) (*mixedStream, error) {
	path := protocol.RouteFarmWS
	if room != "" {
		path = protocol.RouteTownWS
	}
	ctx, cancel := context.WithTimeout(q.ctx, 5*time.Second)
	defer cancel()
	start := time.Now()
	c, res, e := websocket.Dial(ctx, q.ws+path, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + p.auth.AccessToken}}, CompressionMode: websocket.CompressionDisabled})
	q.m.duration(path+".dial_ms", time.Since(start))
	if res != nil {
		q.m.count(fmt.Sprintf("%s.http_%d", path, res.StatusCode))
	}
	if e != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		return nil, fmt.Errorf("%s dial rejected", path)
	}
	s := &mixedStream{c: c, m: q.m, phase: &q.phase, allowed: q.allowed, room: room, self: p.actor, done: make(chan struct{})}
	go s.run(q.ctx)
	if e = waitMixed(q.ctx, 3*time.Second, func() bool { _, _, _, at := s.latest(); return !at.IsZero() }); e != nil {
		s.close()
		return nil, fmt.Errorf("%s no initial snapshot", path)
	}
	q.m.duration(path+".initial_snapshot_ms", time.Since(start))
	return s, nil
}
func waitMixed(ctx context.Context, d time.Duration, pred func() bool) error {
	c, stop := context.WithTimeout(ctx, d)
	defer stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if pred() {
			return nil
		}
		select {
		case <-c.Done():
			return c.Err()
		case <-tick.C:
		}
	}
}
func (q *mixedRun) seedGate(p protocol.AuthResponse) error {
	hash := sha256.Sum256([]byte("qa-mixed-gate-v1"))
	_, e := q.repo.Apply(q.ctx, p.Account.ID, p.FarmID, "qa-mixed-gate", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		f, e := domain.CheckpointPose(q.ctx, domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}, r.FarmTownGate().Center())
		if e != nil {
			return storage.Snapshot{}, nil, e
		}
		before.Data = f.Data
		before.LastSimulatedAt = f.LastSimulatedAt
		return before, []byte(`{"qa_gate":true}`), nil
	})
	return e
}
func (q *mixedRun) join(p *mixedPlayer, channel string) error {
	s, e := q.connect(p, "")
	if e != nil {
		return e
	}
	defer func() { s.expected.Store(true); s.close() }()
	s.expected.Store(true) // join must close old mode
	b, e := q.call("POST", protocol.RouteTownJoin, p.auth.AccessToken, "", protocol.JoinRequest{ChannelID: channel}, 200)
	if e != nil {
		return e
	}
	var j protocol.JoinResponse
	if json.Unmarshal(b, &j) != nil || j.PublicActorID == "" || j.ChannelID == "" {
		return fmt.Errorf("invalid town join")
	}
	p.room, p.actor = j.ChannelID, j.PublicActorID
	q.allowed[p.actor] = p.room // no reads before phase=1
	if e = waitMixed(q.ctx, 3*time.Second, func() bool {
		select {
		case <-s.done:
			return true
		default:
			return false
		}
	}); e != nil {
		return fmt.Errorf("farm WS not closed on join")
	}
	p.sock, e = q.connect(p, p.room)
	return e
}
func (q *mixedRun) returnFarm(p *mixedPlayer) error {
	start := time.Now()
	s := p.sock
	if e := s.move(q.ctx, protocol.DirectionDown); e != nil {
		return e
	}
	if e := waitMixed(q.ctx, 2*time.Second, func() bool { v, _, _, _ := s.latest(); return r.TownPortalReach(world.Vec{X: v.X, Y: v.Y}) }); e != nil {
		return fmt.Errorf("portal not reached")
	}
	if e := s.move(q.ctx, protocol.DirectionStop); e != nil {
		return e
	}
	if e := waitMixed(q.ctx, 2*time.Second, func() bool {
		v, _, _, _ := s.latest()
		return v.Motion == protocol.MotionIdle && r.TownPortalReach(world.Vec{X: v.X, Y: v.Y})
	}); e != nil {
		return fmt.Errorf("portal not settled")
	}
	s.expected.Store(true)
	if _, e := q.call("POST", protocol.RouteTownLeave, p.auth.AccessToken, "", nil, 204); e != nil {
		s.expected.Store(false)
		return e
	}
	if e := waitMixed(q.ctx, 3*time.Second, func() bool {
		select {
		case <-s.done:
			return true
		default:
			return false
		}
	}); e != nil {
		return fmt.Errorf("town socket not closed on exit")
	}
	s.close()
	f, e := q.connect(p, "")
	if e != nil {
		return e
	}
	p.sock = f
	_, pose, _, _ := f.latest()
	if (world.Vec{X: pose.X, Y: pose.Y}) != r.FarmTownGate().Center() {
		return fmt.Errorf("private gate pose mismatch")
	}
	q.m.duration("travel.e2e_ms", time.Since(start))
	q.m.count("travel.ok")
	return nil
}
func (q *mixedRun) snapshot(p *mixedPlayer) (storage.Snapshot, *r.State, error) {
	snap, e := q.repo.GetFarm(q.ctx, p.auth.Account.ID, p.auth.FarmID)
	if e != nil {
		return snap, nil, e
	}
	st, e := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	return snap, st, e
}
func (q *mixedRun) action(p *mixedPlayer, kind protocol.CommandType, cell r.Cell, scheduled time.Time) error {
	return q.actionObserved(p, kind, cell, scheduled, nil)
}

// Optional measuring witness for the comparative storage benchmark only.
// The baseline/mixed workload uses nil and retains its original behavior.
func (q *mixedRun) actionObserved(p *mixedPlayer, kind protocol.CommandType, cell r.Cell, scheduled time.Time, observed *storageWriterAttempt) error {
	q.m.count("cadence.attempt")
	q.m.duration("cadence.schedule_to_start_ms", time.Since(scheduled))
	start := time.Now()
	// Real GET reconciles UTC minute catchup and revision. Private DB read is
	// witness only, not a substitute for HTTP data or a client mutation path.
	b, e := q.call("GET", protocol.RouteFarm, p.auth.AccessToken, "", nil, 200)
	if e != nil {
		return e
	}
	var view protocol.FarmResponse
	if json.Unmarshal(b, &view) != nil {
		return fmt.Errorf("bad farm view")
	}
	if e = waitMixed(q.ctx, 3*time.Second, func() bool { _, pose, _, _ := p.sock.latest(); return pose.Revision == view.Revision && !pose.Moving }); e != nil {
		return fmt.Errorf("pose/revision readiness")
	}
	before, st, e := q.snapshot(p)
	if e != nil || before.Revision != view.Revision {
		return fmt.Errorf("pre-action witness revision")
	}
	_, pose, _, _ := p.sock.latest()
	gen := strconv.FormatUint(pose.Generation, 10)
	payload := fmt.Sprintf(`{"row":%d,"col":%d}`, cell.Row, cell.Col)
	if kind == protocol.CommandSow {
		payload = fmt.Sprintf(`{"row":%d,"col":%d,"crop_id":0}`, cell.Row, cell.Col)
	}
	var id string
	if observed != nil {
		id = observed.key.request
	} else {
		id, e = auth.GenerateUUID()
		if e != nil {
			return e
		}
	}
	req := protocol.ToolActionRequest{RequestID: id, ExpectedRevision: view.Revision, Type: kind, Payload: json.RawMessage(payload)}
	intent, e := domain.PrepareToolIntent(req)
	if e != nil {
		return e
	}
	if _, e = domain.LockTool(st, world.Vec{X: pose.X, Y: pose.Y}, intent); e != nil {
		return fmt.Errorf("fixture target not ready: %s", kind)
	}
	if observed != nil {
		observed.baseRevision = view.Revision
		observed.hasIntent = true
		observed.armStart = time.Now()
	}
	arm, e := q.call("POST", protocol.RouteFarmActionArm, p.auth.AccessToken, gen, req, 200)
	if e != nil {
		return e
	}
	var ack protocol.FarmActionAck
	if json.Unmarshal(arm, &ack) != nil || ack.Phase != protocol.ActionArmed || ack.Generation != pose.Generation || ack.RequestID != id {
		return fmt.Errorf("invalid arm ack")
	}
	if observed != nil {
		observed.armAck = time.Now()
		observed.releaseStart = time.Now()
	}
	release, e := q.call("POST", protocol.RouteFarmActionRelease, p.auth.AccessToken, gen, req, 200)
	if e != nil {
		return e
	}
	if observed != nil {
		ack = protocol.FarmActionAck{}
	}
	if json.Unmarshal(release, &ack) != nil || ack.Phase != protocol.ActionScheduled || ack.Generation != pose.Generation || ack.ImpactAt == nil || (observed != nil && ack.RequestID != id) {
		return fmt.Errorf("invalid release ack")
	}
	released := time.Now()
	if observed != nil {
		observed.releaseAck = released
	}
	time.Sleep(intent.ImpactDelay() + 80*time.Millisecond)
	var receipt []byte
	var committed protocol.CommandResponse
	for time.Since(released) < 5*time.Second {
		code, raw, e := q.send("POST", protocol.RouteFarmActionStatus, p.auth.AccessToken, gen, req)
		if e != nil {
			return e
		}
		if code == 429 || code == 503 {
			q.m.count("cadence.status_transient")
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if code != 200 {
			return fmt.Errorf("status %d", code)
		}
		if json.Unmarshal(raw, &committed) == nil && len(committed.Result) > 0 {
			receipt = raw
			break
		}
		var pending protocol.FarmActionAck
		if json.Unmarshal(raw, &pending) != nil || pending.Phase != protocol.ActionScheduled {
			return fmt.Errorf("unexpected terminal status")
		}
		time.Sleep(250 * time.Millisecond)
	}
	if observed != nil && len(receipt) != 0 {
		observed.receiptAt = time.Now()
		observed.receipt = bytes.Clone(receipt)
	}
	if len(receipt) == 0 || committed.Revision != before.Revision+1 {
		return fmt.Errorf("receipt missing/wrong revision")
	}
	q.m.duration("cadence.release_to_receipt_ms", time.Since(released))
	q.m.duration("cadence.start_to_receipt_ms", time.Since(start))
	q.m.duration("cadence.schedule_to_receipt_ms", time.Since(scheduled))
	var result domain.Result
	if json.Unmarshal(committed.Result, &result) != nil || result.Affected != 1 {
		return fmt.Errorf("wrong result")
	}
	after, post, e := q.snapshot(p)
	if e != nil || after.Revision != committed.Revision {
		return fmt.Errorf("durable revision mismatch")
	}
	if post.Player != r.FarmTownGate().Center() || !post.FarmSweepClear(post.Player, post.Player) {
		return fmt.Errorf("farm pose/collision mismatch")
	}
	seed := r.SeedItem(r.CropWheat)
	switch kind {
	case protocol.CommandSow:
		if post.BagQty(seed) != st.BagQty(seed)-1 || !post.Fields[cell.ID()].Planted || (observed != nil && !storageWriterWheat(post.Fields[cell.ID()])) {
			return fmt.Errorf("sow conservation")
		}
	case protocol.CommandWater:
		if post.BagQty(seed) != st.BagQty(seed) || post.Fields[cell.ID()].Moist <= st.Fields[cell.ID()].Moist {
			return fmt.Errorf("water conservation")
		}
	case protocol.CommandHoe:
		if _, ok := post.Fields[cell.ID()]; !ok || post.BagQty(seed) != st.BagQty(seed) {
			return fmt.Errorf("hoe conservation")
		}
	}
	p.lastReq, p.lastReceipt = req, receipt
	q.m.count("cadence.verified")
	if observed != nil {
		observed.verifiedAt = time.Now()
	}
	return nil
}
func (q *mixedRun) reconnect(p *mixedPlayer) error {
	start := time.Now()
	_, old, _, _ := p.sock.latest()
	p.sock.close()
	// Status only, not replay ARM. A deliberate fresh old-generation probe
	// checks the transport rejects it even after the same session reconnects.
	next, e := q.connect(p, "")
	if e != nil {
		return e
	}
	p.sock = next
	_, fresh, _, _ := next.latest()
	if fresh.Generation == old.Generation {
		return fmt.Errorf("reconnected generation reused")
	}
	if len(p.lastReceipt) > 0 {
		raw, e := q.call("POST", protocol.RouteFarmActionStatus, p.auth.AccessToken, strconv.FormatUint(old.Generation, 10), p.lastReq, 200)
		if e != nil || !bytes.Equal(raw, p.lastReceipt) {
			return fmt.Errorf("reconnect receipt mismatch")
		}
	}
	id, e := auth.GenerateUUID()
	if e != nil {
		return e
	}
	req := protocol.ToolActionRequest{RequestID: id, ExpectedRevision: fresh.Revision, Type: protocol.CommandHoe, Payload: json.RawMessage(`{"row":58,"col":98}`)}
	b, e := q.call("POST", protocol.RouteFarmActionArm, p.auth.AccessToken, strconv.FormatUint(old.Generation, 10), req, 403)
	if e != nil || len(b) == 0 {
		return fmt.Errorf("old generation arm not denied: %v", e)
	}
	q.m.duration("reconnect.e2e_ms", time.Since(start))
	q.m.count("reconnect.verified")
	return nil
}

// Opt-in benchmark, not a default unit test. Exact runtime unchanged; all
// clients use actual loopback TCP/HTTP/WS and the authored River navigation.
func TestPostgresMixedWSLoad(t *testing.T) {
	nstr := os.Getenv("COZYFARM_MMO_MIXED_CLIENTS")
	if nstr == "" {
		t.Skip("set COZYFARM_MMO_MIXED_CLIENTS=4 or 100 for opt-in load witness")
	}
	n, e := strconv.Atoi(nstr)
	if e != nil || (n != 4 && n != 100) {
		t.Fatal("only 4-client smoke or 100-client load supported")
	}
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Fatal("explicit disposable DSN required")
	}
	cfg, e := pgx.ParseConfig(dsn)
	loop := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if e != nil || !loop(cfg.Host) || !strings.HasSuffix(cfg.Database, "_test") {
		t.Fatal("refusing non-loopback/non-test database")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !loop(fb.Host) {
			t.Fatal("refusing remote fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		t.Fatal("nonce")
	}
	schema := "cozyfarm_mixed_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, e = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); e != nil {
		t.Fatal("create owned schema")
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("cleanup owned schema failed")
		} else {
			t.Log("owned schema cleaned")
		}
	}()
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(15 * time.Minute)
	var active string
	if db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active) != nil || active != schema {
		t.Fatal("schema mismatch")
	}
	repo := storage.New(db)
	if e = repo.Migrate(ctx); e != nil {
		t.Fatal("migration")
	}
	rooms := town.NewService(town.RiverNavigator{})
	h, e := NewCadenceTownHTTP(ctx, repo, realtime.SystemClock{}, auth.ServiceOptions{}, rooms)
	if e != nil {
		t.Fatal("configure exact runtime")
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		h.Close()
		t.Fatal("loopback listen")
	}
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); h.Close(); <-done }()
	m := &mixedMetrics{durations: map[string][]float64{}, counts: map[string]int{}}
	defer m.report(t)
	transport := &http.Transport{MaxIdleConns: 100, MaxIdleConnsPerHost: 100}
	defer transport.CloseIdleConnections()
	q := &mixedRun{ctx: ctx, base: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String(), client: &http.Client{Transport: transport, Timeout: 8 * time.Second}, repo: repo, m: m, allowed: map[string]string{}}
	players := make([]*mixedPlayer, 0, n)
	defer func() {
		for _, p := range players {
			if p.sock != nil {
				p.sock.close()
			}
		}
	}()
	// Default register limit 30/min per peer; pace honestly, no IP spoof or
	// limiter tuning. Registration time is not included in the measured phases.
	setup := time.Now()
	for i := range n {
		if i > 0 && n == 100 {
			time.Sleep(2300 * time.Millisecond)
		}
		body, e := q.call("POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: fmt.Sprintf("qa_mixed_%03d", i), Password: "qa-mixed-only-passphrase"}, 201)
		if e != nil {
			t.Fatalf("register %d/%d: %v", i, n, e)
		}
		p := &mixedPlayer{}
		if json.Unmarshal(body, &p.auth) != nil || p.auth.FarmID == "" {
			t.Fatal("bad synthetic account")
		}
		if e = q.seedGate(p.auth); e != nil {
			t.Fatal("trusted synthetic gate setup failed")
		}
		players = append(players, p)
		if (i+1)%25 == 0 {
			t.Logf("registered %d/%d", i+1, n)
		}
	}
	t.Logf("registered %d in %s", n, time.Since(setup))
	for i, p := range players {
		if e = q.join(p, fmt.Sprintf("town-%03d", i/50+1)); e != nil {
			t.Fatalf("join %d/%d: %v", i, n, e)
		}
		if (i+1)%25 == 0 {
			t.Logf("joined %d/%d", i+1, n)
		}
	}
	wantRooms := map[string]int{}
	for _, p := range players {
		wantRooms[p.room]++
	}
	if n == 100 && (len(wantRooms) != 2 || wantRooms["town-001"] != 50 || wantRooms["town-002"] != 50) {
		t.Fatal("did not allocate two 50-user rooms", wantRooms)
	}
	if e = waitMixed(ctx, 5*time.Second, func() bool {
		for _, p := range players {
			_, _, peers, at := p.sock.latest()
			if peers != wantRooms[p.room] || time.Since(at) > time.Second {
				return false
			}
		}
		return true
	}); e != nil {
		t.Fatal("not all 100 actual sockets saw correct room")
	}
	t.Log("initial rooms", wantRooms)
	returning := n / 5
	if returning < 1 {
		returning = 1
	}
	// In full run take 10 per room. Those accounts remain idle at the real
	// arrival until they walk to portal, so no teleport or private mutation.
	selected := map[string]int{}
	var farmers []*mixedPlayer
	for _, p := range players {
		limit := returning / len(wantRooms)
		if limit < 1 {
			limit = 1
		}
		if selected[p.room] < limit && len(farmers) < returning {
			p.returning = true
			selected[p.room]++
			farmers = append(farmers, p)
		}
	}
	driverCtx, stopDrivers := context.WithCancel(ctx)
	var drivers sync.WaitGroup
	for i, p := range players {
		if p.returning {
			continue
		}
		drivers.Add(1)
		go func(i int, s *mixedStream) {
			defer drivers.Done()
			timer := time.NewTimer(time.Duration(i%20) * 40 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-driverCtx.Done():
				return
			case <-timer.C:
			}
			dirs := []protocol.Direction{protocol.DirectionLeft, protocol.DirectionStop, protocol.DirectionRight, protocol.DirectionStop, protocol.DirectionUp, protocol.DirectionStop, protocol.DirectionDown, protocol.DirectionStop}
			tick := time.NewTicker(750 * time.Millisecond)
			defer tick.Stop()
			for j := i % len(dirs); ; j++ {
				if e := s.move(driverCtx, dirs[j%len(dirs)]); e != nil {
					return
				}
				select {
				case <-driverCtx.Done():
					return
				case <-tick.C:
				}
			}
		}(i, p.sock)
	}
	defer func() { stopDrivers(); drivers.Wait() }()
	measure := func(label string, d time.Duration, ps []*mixedPlayer) {
		start := time.Now()
		end := start.Add(d)
		minLive := len(ps)
		var stats sql.DBStats = db.Stats()
		for time.Now().Before(end) {
			live := 0
			for _, p := range ps {
				if p.sock == nil {
					continue
				}
				_, _, _, at := p.sock.latest()
				if !at.IsZero() && time.Since(at) < time.Second {
					live++
				}
			}
			if live < minLive {
				minLive = live
			}
			m.sample(label+".live_sockets", float64(live))
			time.Sleep(250 * time.Millisecond)
		}
		now := db.Stats()
		t.Logf("%s duration=%s min_live=%d/%d pool_wait=%d pool_wait_ms=%d max_open=%d", label, time.Since(start), minLive, len(ps), now.WaitCount-stats.WaitCount, (now.WaitDuration - stats.WaitDuration).Milliseconds(), now.MaxOpenConnections)
		if minLive != len(ps) {
			t.Errorf("%s not sustained: min=%d/%d", label, minLive, len(ps))
		}
	}
	fullDuration, mixedDuration := 60*time.Second, 120*time.Second
	if n == 4 {
		fullDuration = 6 * time.Second
		mixedDuration = 18 * time.Second
	}
	q.phase.Store(1)
	measure("phase1_full_town", fullDuration, players)
	// Travel sequentially paced (4/s minimum spacing). No retries of failed
	// mode changes; every failure counted and surfaced.
	q.phase.Store(0)
	for _, p := range farmers {
		start := time.Now()
		if e = q.returnFarm(p); e != nil {
			m.count("travel.failed")
			t.Errorf("travel: %v", e)
		}
		if d := 250*time.Millisecond - time.Since(start); d > 0 {
			time.Sleep(d)
		}
	}
	// All surviving town clients must see the reduced exact room size.
	for room, count := range selected {
		wantRooms[room] -= count
	}
	if e = waitMixed(ctx, 5*time.Second, func() bool {
		for _, p := range players {
			if p.sock == nil {
				return false
			}
			if p.sock.room != "" {
				_, _, peers, at := p.sock.latest()
				if peers != wantRooms[p.room] || time.Since(at) > time.Second {
					return false
				}
			}
		}
		return true
	}); e != nil {
		t.Error("mixed room membership/count not reconciled")
	}
	t.Log("mixed rooms", wantRooms)
	q.phase.Store(2)
	type actionSpec struct {
		kind protocol.CommandType
		cell r.Cell
	}
	actions := []actionSpec{{protocol.CommandSow, r.At(59, 96)}, {protocol.CommandWater, r.At(59, 96)}, {protocol.CommandSow, r.At(59, 97)}, {protocol.CommandWater, r.At(59, 97)}, {protocol.CommandHoe, r.At(58, 98)}}
	var work sync.WaitGroup
	// Synchronous rounds with 4 starts/sec across farms, not burst. Each
	// scheduled start measured before admission; waits on previous actions
	// are reported and not removed from e2e. For smoke compress interval.
	interval := 22 * time.Second
	if n == 4 {
		interval = 3 * time.Second
	}
	epoch := time.Now()
	work.Add(1)
	go func() {
		defer work.Done()
		for round, a := range actions {
			var roundWG sync.WaitGroup
			for j, p := range farmers {
				scheduled := epoch.Add(time.Duration(round)*interval + time.Duration(j)*250*time.Millisecond)
				if wait := time.Until(scheduled); wait > 0 {
					time.Sleep(wait)
				}
				if p.sock == nil || p.sock.room != "" {
					m.count("cadence.skipped_no_farm")
					continue
				}
				roundWG.Add(1)
				go func(p *mixedPlayer, scheduled time.Time) {
					defer roundWG.Done()
					if e := q.action(p, a.kind, a.cell, scheduled); e != nil {
						m.count("cadence.failed")
						t.Errorf("%s cadence: %v", a.kind, e)
					}
				}(p, scheduled)
			}
			roundWG.Wait()
		}
	}()
	// Sample live sockets while cadence runs. Reconnect after measurement to
	// avoid races on the same stream, but while the remaining town WS still run.
	measure("phase2_mixed", mixedDuration, players)
	work.Wait()
	for j, p := range farmers {
		if j >= 5 {
			break
		}
		if p.sock == nil || p.sock.room != "" {
			continue
		}
		if e := q.reconnect(p); e != nil {
			m.count("reconnect.failed")
			t.Errorf("reconnect: %v", e)
		}
		time.Sleep(250 * time.Millisecond)
	}
	q.phase.Store(0)
	expected := len(farmers) * len(actions)
	m.mu.Lock()
	verified := m.counts["cadence.verified"]
	errors := 0
	for k, v := range m.counts {
		if strings.HasPrefix(k, "invariant.") || k == "ws.unexpected_close" || k == "ws.write_error" {
			errors += v
		}
	}
	m.mu.Unlock()
	if verified != expected || errors != 0 {
		t.Errorf("mixed witness incomplete: verified %d/%d invariants/socket errors=%d", verified, expected, errors)
	}
	t.Logf("mixed witness clients=%d town=%d farm=%d verified=%d/%d", n, n-len(farmers), len(farmers), verified, expected)
}
