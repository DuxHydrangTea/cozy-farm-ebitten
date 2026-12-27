package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"github.com/coder/websocket"
)

// Give the existing real-TCP synthetic repository its optional fingerprint
// capability. This is not the DB witness and does not count a metadata query
// as a full BYTEA read. The independent wireFingerprintRepo overrides this
// method with its own metadata counter in the #84 HTTP unit tests.
func (f *farmWireRepo) GetOwnedFarmFingerprint(_ context.Context, owner, id string) (storage.FarmFingerprint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failRead {
		return storage.FarmFingerprint{}, storage.ErrUnavailable
	}
	v, ok := f.farms[id]
	if !ok || v.OwnerID != owner {
		return storage.FarmFingerprint{}, storage.ErrForbidden
	}
	return storage.FarmFingerprint{OwnerID: v.OwnerID, FarmID: v.FarmID, SchemaVersion: v.SchemaVersion, Revision: v.Revision, LastSimulatedAt: v.LastSimulatedAt, Size: len(v.Data), Digest: sha256.Sum256(v.Data)}, nil
}

type conditionalModeWire struct {
	token string
	raw   []byte
}

func conditionalModeGET(t *testing.T, q *farmWireHarness, bearer, view string, want int) conditionalModeWire {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	// This is a functional wire witness, not a latency benchmark. A live
	// fishing worker may hold this exact account gate for one short tick.
	// Retry only the identical read on a transient 503; never retry writes,
	// mask 429s, or turn an expected failure into success.
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.url+protocol.RouteFarm, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if view != "" {
			req.Header.Set(protocol.FarmViewHeader, view)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, protocol.MaxSnapshotBytes+4096))
		res.Body.Close()
		if err == nil && want == 200 && res.StatusCode == http.StatusServiceUnavailable && attempt < 4 {
			t.Logf("same-account temporarily busy; retrying identical GET (%d)", attempt+1)
			time.Sleep(75 * time.Millisecond)
			continue
		}
		if err != nil || res.StatusCode != want {
			t.Fatalf("conditional GET view=%q status=%d want=%d err=%v body=%.300s", view, res.StatusCode, want, err, raw)
		}
		return conditionalModeWire{token: res.Header.Get(protocol.FarmViewHeader), raw: raw}
	}
}

func (v conditionalModeWire) full(t *testing.T, q *farmWireHarness, rev int64, expectToken bool) protocol.FarmResponse {
	t.Helper()
	var out protocol.FarmResponse
	if err := json.Unmarshal(v.raw, &out); err != nil || !out.ModeCommandsBound || out.FarmID != q.p.FarmID || out.Revision != rev || len(out.Snapshot) == 0 || bytes.Equal(out.Snapshot, []byte("null")) || bytes.Contains(v.raw, []byte(`"unchanged"`)) {
		t.Fatalf("not a full farm response rev=%d: %.200s err=%v", rev, v.raw, err)
	}
	if expectToken {
		if !protocol.ValidFarmViewToken(v.token) {
			t.Fatal("full exterior read missing validator")
		}
	} else if v.token != "" {
		t.Fatal("unexpected validator on full mode-bound or legacy read")
	}
	return out
}
func (v conditionalModeWire) unchanged(t *testing.T, q *farmWireHarness, rev int64, token string) protocol.FarmUnchangedResponse {
	t.Helper()
	var out protocol.FarmUnchangedResponse
	if err := json.Unmarshal(v.raw, &out); err != nil || !out.Unchanged || !out.ModeCommandsBound || out.Revision != rev || out.FarmID != q.p.FarmID || v.token != token || bytes.Contains(v.raw, []byte(`"snapshot"`)) {
		t.Fatalf("not unchanged farm view: %.300s err=%v", v.raw, err)
	}
	return out
}
func conditionalModeSnapshot(t *testing.T, q *farmWireHarness) storage.Snapshot {
	t.Helper()
	s, err := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func conditionalModeSameSnapshot(t *testing.T, q *farmWireHarness, before storage.Snapshot) {
	t.Helper()
	after := conditionalModeSnapshot(t, q)
	if after.Revision != before.Revision || !after.LastSimulatedAt.Equal(before.LastSimulatedAt) || !bytes.Equal(after.Data, before.Data) {
		t.Fatal("read changed durable checkpoint", before.Revision, after.Revision)
	}
}

func TestConditionalModeActualTCPIndoorLiveAlternateAndGrace(t *testing.T) {
	indoorRegistry(t)
	// UUID identities and optional synthetic fingerprint capability let us
	// issue a genuine exterior validator before entering the private room.
	q, clock := newFishingWire(t, false)
	// Preserve the production 4/s burst-8 read limiter. Pacing is wall time
	// only: the injected simulation clock advances solely where asserted.
	get := func(who, view string) conditionalModeWire {
		t.Helper()
		v := conditionalModeGET(t, q, who, view, 200)
		time.Sleep(300 * time.Millisecond)
		return v
	}
	f, state, _ := indoorStateFarm(t, q)
	cp, err := domain.CheckpointPose(context.Background(), f, state.Objects[0].Door().Center())
	if err != nil {
		t.Fatal(err)
	}
	check, err := domain.Decode(cp)
	if err != nil || !check.NearInteriorEntrance() {
		t.Fatal("invalid door checkpoint", err)
	}
	q.repo.mu.Lock()
	snap := q.repo.farms[q.p.FarmID]
	snap.Data = cp.Data
	q.repo.farms[q.p.FarmID] = snap
	q.repo.mu.Unlock()
	initial := get(q.token, protocol.FarmViewInit)
	initial.full(t, q, snap.Revision, true)
	// Positive exterior cheap-path control, not simply a repo lacking support.
	get(q.token, initial.token).unchanged(t, q, snap.Revision, initial.token)
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	fp := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	indoorCall(t, q, "POST", protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 200)
	farmWaitClosed(t, farm)
	room := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	pose := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	before := conditionalModeSnapshot(t, q)
	if before.Revision != pose.Revision {
		t.Fatal("wrong entry rev")
	}
	// Both init and an authentic previously valid exterior token must use
	// readInMode and return full, tokenless projections while admitted inside.
	for _, v := range []string{protocol.FarmViewInit, initial.token} {
		get(q.token, v).full(t, q, before.Revision, false)
	}
	conditionalModeSameSnapshot(t, q, before)
	clock.Advance(3 * time.Minute)
	// Alternate session cannot advance a live room's temporal checkpoint.
	for _, v := range []string{protocol.FarmViewInit, initial.token} {
		get(q.alt, v).full(t, q, before.Revision, false)
	}
	conditionalModeSameSnapshot(t, q, before)
	// Exact connected room owner must use full refresh and synchronize the
	// authoritative private actor, rather than returning cached metadata.
	live := get(q.token, initial.token)
	after := conditionalModeSnapshot(t, q)
	if after.Revision <= before.Revision || !after.LastSimulatedAt.After(before.LastSimulatedAt) {
		t.Fatal("live owner failed catchup", before.Revision, after.Revision)
	}
	live.full(t, q, after.Revision, false)
	refreshed := indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == after.Revision && !p.Busy })
	if refreshed.Generation != pose.Generation {
		t.Fatal("refresh lost exact indoor actor")
	}
	_ = room.CloseNow()
	until := time.Now().Add(3 * time.Second)
	for q.h.indoorSocketFor(q.p) != nil && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
	}
	if q.h.indoorSocketFor(q.p) != nil {
		t.Fatal("socket did not close")
	}
	if present, same := q.h.indoorMembership(q.p); !present || !same {
		t.Fatal("missing grace membership")
	}
	clock.Advance(3 * time.Minute)
	for _, who := range []string{q.token, q.alt} {
		for _, v := range []string{protocol.FarmViewInit, initial.token} {
			get(who, v).full(t, q, after.Revision, false)
		}
	}
	conditionalModeSameSnapshot(t, q, after)
}

func conditionalModeFarmCast(t *testing.T, q *farmWireHarness) (uint64, *protocol.FishingHandleRequest) {
	t.Helper()
	conn := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, conn, func(farmservice.FarmPose) bool { return true })
	farmSend(t, conn, `{"type":"move","seq":1,"direction":"up"}`)
	farmReadPose(t, conn, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
	farmSend(t, conn, `{"type":"move","seq":2,"direction":"stop"}`)
	p := farmReadPose(t, conn, func(v farmservice.FarmPose) bool {
		return v.AckSeq >= 2 && !v.Moving && v.Facing == protocol.DirectionUp
	})
	if p.Generation != initial.Generation {
		t.Fatal("farm lease changed")
	}
	var ack fishingAck
	raw := callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, p.Generation, fishStartBody(fishingRID(881), p.Revision), 200)
	if err := json.Unmarshal(raw, &ack); err != nil || ack.Handle == nil {
		t.Fatal("cast start", string(raw), err)
	}
	return p.Generation, ack.Handle
}
func conditionalModeTownCast(t *testing.T, q *farmWireHarness) (uint64, *protocol.FishingHandleRequest) {
	t.Helper()
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	var join protocol.JoinResponse
	raw := q.call(t, http.MethodPost, protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	if err := json.Unmarshal(raw, &join); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	conn, _, err := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + q.token}}, Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
	stop()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	ctx, stop = context.WithTimeout(context.Background(), 3*time.Second)
	raw = farmReadRaw(t, conn, ctx)
	stop()
	var lease struct {
		Type       string `json:"type"`
		Generation uint64 `json:"generation"`
	}
	if err = json.Unmarshal(raw, &lease); err != nil || lease.Type != "town_fishing_lease" || lease.Generation == 0 {
		t.Fatal("town fishing lease", string(raw), err)
	}
	o := newTownWireObserver(conn, join.PublicActorID)
	ctx, stop = context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_ = o.next(t, ctx)
	farmSend(t, conn, `{"type":"move","seq":1,"direction":"up"}`)
	for o.next(t, ctx).peer.Facing != protocol.DirectionUp {
	}
	farmSend(t, conn, `{"type":"move","seq":2,"direction":"stop"}`)
	for {
		p := o.next(t, ctx).peer
		if p.Facing == protocol.DirectionUp && p.Motion == protocol.MotionIdle {
			break
		}
	}
	callFishing(t, q, protocol.RouteFishingAction, q.token, protocol.TownGenerationHeader, lease.Generation, fishActionBody(fishingRID(882), initial.Revision, "introduce", 0, true), 200)
	_, rev := committedFishState(t, q)
	var ack fishingAck
	raw = callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.TownGenerationHeader, lease.Generation, fishStartBody(fishingRID(883), rev), 200)
	if err = json.Unmarshal(raw, &ack); err != nil || ack.Handle == nil {
		t.Fatal("town cast start", string(raw), err)
	}
	return lease.Generation, ack.Handle
}

func TestConditionalModeActualTCPFishingSyncCancellation(t *testing.T) {
	indoorRegistry(t)
	for _, townMode := range []bool{false, true} {
		name := "farm"
		if townMode {
			name = "town"
		}
		t.Run(name, func(t *testing.T) {
			q, clock := newFishingWire(t, townMode)
			var g uint64
			var handle *protocol.FishingHandleRequest
			header := protocol.FarmGenerationHeader
			if townMode {
				header = protocol.TownGenerationHeader
				g, handle = conditionalModeTownCast(t, q)
			} else {
				g, handle = conditionalModeFarmCast(t, q)
			}
			before := conditionalModeSnapshot(t, q)
			checkLive := func() {
				t.Helper()
				raw := callFishing(t, q, protocol.RouteFishingStatus, q.token, header, g, fishHandleBody(handle), 200)
				var status fishingStatus
				if err := json.Unmarshal(raw, &status); err != nil || status.Phase != "active" || status.View == nil {
					t.Fatal("cast no longer live", string(raw), err)
				}
			}
			conditionalModeGET(t, q, q.token, "", 200).full(t, q, before.Revision, false)
			checkLive()
			first := conditionalModeGET(t, q, q.token, protocol.FarmViewInit, 200)
			first.full(t, q, before.Revision, true)
			checkLive()
			q.repo.mu.Lock()
			reads, commits := q.repo.reads, q.repo.commits
			q.repo.mu.Unlock()
			clock.Advance(15 * time.Second)
			same := conditionalModeGET(t, q, q.token, first.token, 200).unchanged(t, q, before.Revision, first.token)
			if !same.ServerTime.Equal(clock.Now().UTC()) || !same.LastSimulatedAt.Equal(before.LastSimulatedAt) {
				t.Fatal("unchanged timing")
			}
			q.repo.mu.Lock()
			afterReads, afterCommits := q.repo.reads, q.repo.commits
			q.repo.mu.Unlock()
			if afterReads != reads || afterCommits != commits {
				t.Fatal("unchanged read used full snapshot or wrote", reads, afterReads, commits, afterCommits)
			}
			checkLive()
			conditionalModeSameSnapshot(t, q, before)
			clock.Advance(time.Minute)
			if townMode {
				// A metadata change makes a full fallback mandatory. Invalid durable
				// bytes at a due clock must fail validation without canceling a live
				// town fishing attempt; restore only this synthetic fixture afterward.
				q.repo.mu.Lock()
				bad := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
				bad.Data = []byte("{")
				q.repo.farms[q.p.FarmID] = bad
				q.repo.mu.Unlock()
				failed := conditionalModeGET(t, q, q.token, first.token, 500)
				if failed.token != "" {
					t.Fatal("invalid checkpoint issued validator")
				}
				q.repo.mu.Lock()
				got := q.repo.farms[q.p.FarmID]
				if got.Revision != before.Revision || q.repo.commits != afterCommits {
					q.repo.mu.Unlock()
					t.Fatal("failed validation committed sync")
				}
				q.repo.farms[q.p.FarmID] = farmWireCloneSnapshot(before)
				q.repo.mu.Unlock()
				checkLive()
			}
			// The first due, validated Changed sync is allowed to cancel fishing;
			// unchanged or failed-validation paths were not.
			due := conditionalModeGET(t, q, q.token, first.token, 200)
			after := conditionalModeSnapshot(t, q)
			if after.Revision != before.Revision+1 || !after.LastSimulatedAt.After(before.LastSimulatedAt) || due.token == first.token {
				t.Fatal("due sync failed or reused validator")
			}
			due.full(t, q, after.Revision, true)
			callFishing(t, q, protocol.RouteFishingStatus, q.token, header, g, fishHandleBody(handle), 403)
			// No catch is granted by cancellation, serial remains committed once.
			state, rev := committedFishState(t, q)
			if rev != after.Revision || state.Fishing.Progress.Pending != nil || state.Fishing.Progress.CastSerial != 1 {
				t.Fatal("sync cancellation mutated fishing result", rev)
			}
		})
	}
}
