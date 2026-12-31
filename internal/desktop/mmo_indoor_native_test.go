//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Diagnostic adapter only observes the real HTTP receipt path. No response
// replacement, raw body, token or gameplay state is exposed.
type indoorReplayQAProbe struct {
	*client.HTTP
	mu           sync.Mutex
	err, readErr error
	receiptRev   int64
	calls        int
}

func (p *indoorReplayQAProbe) ReplayIndoorFurniture(ctx context.Context, a client.Auth, i client.IndoorFurnitureIntent) (protocol.CommandResponse, error) {
	r, e := p.HTTP.ReplayIndoorFurniture(ctx, a, i)
	p.mu.Lock()
	p.err = e
	p.receiptRev = r.Revision
	p.calls++
	p.mu.Unlock()
	return r, e
}
func (p *indoorReplayQAProbe) Farm(ctx context.Context, token string) (client.Farm, error) {
	f, e := p.HTTP.Farm(ctx, token)
	p.mu.Lock()
	p.readErr = e
	p.mu.Unlock()
	return f, e
}
func (p *indoorReplayQAProbe) outcome() (int64, error, error, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.receiptRev, p.err, p.readErr, p.calls
}
func (p *indoorReplayQAProbe) prepare() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.receiptRev = 0
	p.err = nil
	p.readErr = nil
}
func indoorReplayQARateLimited(e error) bool {
	var h *client.Error
	return errors.As(e, &h) && h.Status == http.StatusTooManyRequests && h.Code == string(protocol.CodeRateLimited)
}

// Real production HTTP+WS and native room geometry, with two synthetic
// accounts and test-only trusted checkpoint. Programmatic shell controls,
// not physical mouse/GPU evidence.
func TestMMOIndoorNativeShellRealTCP(t *testing.T) {
	f := newTownWireFixture(t)
	a := f.auth[0]
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	before, e := f.repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if e != nil {
		t.Fatal(e)
	}
	df := domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}
	st, e := domain.Decode(df)
	if e != nil {
		t.Fatal(e)
	}
	at := st.Objects[0].Door().Center()
	at.X += 1.25
	var hash [32]byte
	hash[0] = 77
	rec, e := f.repo.Apply(ctx, a.Account.ID, a.FarmID, "qa-indoor-exterior", before.Revision, hash, func(s storage.Snapshot) (storage.Snapshot, []byte, error) {
		next, err := domain.CheckpointPose(ctx, df, at)
		if err != nil {
			return s, nil, err
		}
		s.Data = next.Data
		return s, []byte(`{"qa_door":true}`), nil
	})
	if e != nil {
		t.Fatal(e)
	}
	res := loadMMO(ctx, f.api, a)
	if res.err != nil || res.state.Player != at || !res.state.NearInteriorEntrance() {
		t.Fatal("door fixture", res.err, res.state.Player)
	}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoWorldView:        mmoWorldView{loaded: res.loaded, preview: &riverGame{s: res.state}, lastRevision: rec.Revision, hasRevision: true},
		mmoNetwork:          mmoNetwork{api: f.api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
	}
	g.cachedPreview = g.preview
	defer func() { g.cancel(); g.resetMMOIndoor(); g.closeFarmMovement() }()
	farm, e := f.api.OpenFarmSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	g.finishFarmMovement(mmoMovementResult{movement: farm})
	wait := func(msg string, pred func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !pred() {
			g.poll()
			if time.Now().After(deadline) {
				var pose protocol.IndoorPose
				var live, stopped bool
				if socket := g.indoor.socket; socket != nil {
					pose, live = socket.LatestPose()
					_, _, stopped = socket.StoppedWitness()
				}
				t.Fatalf("%s mode=%s notice=%q floor=%d rev=%d neutral=%v live=%v stopped=%v pose=%+v", msg, g.indoor.mode, g.notice, g.indoor.floor, g.loaded.Farm.Revision, g.indoor.neutral, live, stopped, pose)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// The real Update calls the input edge every frame. Recovery may expose
	// a still-busy refresh frame before its thaw and a fresh Stop ACK.
	// Model actual released physical input until the production neutral
	// latch clears; never write the latch or socket internals from QA.
	physicalNeutral := func(msg string) {
		wait(msg, func() bool {
			_, _, _, ready := g.indoorProjection()
			g.stepMMOIndoorMovement(protocol.DirectionStop, ready)
			if !ready || g.indoor.neutral || g.indoor.socket == nil {
				return false
			}
			_, _, stopped := g.indoor.socket.StoppedWitness()
			return stopped
		})
	}
	// Hold the requested cardinal control across actual shell frames.
	// If a real Busy frame interrupts it, simulate releasing the key
	// until neutral is confirmed, then a new physical press.
	drive := func(msg string, d protocol.Direction, reached func() bool) {
		wait(msg, func() bool {
			if reached() {
				return true
			}
			_, _, _, ready := g.indoorProjection()
			if !ready || g.indoor.neutral {
				g.stepMMOIndoorMovement(protocol.DirectionStop, ready)
				return false
			}
			g.stepMMOIndoorMovement(d, true)
			return false
		})
	}
	wait("enter stopped", g.canEnterMMOIndoor)
	if !g.beginMMOIndoorEnter() {
		t.Fatal("actual E callback rejected")
	}
	wait("room verified", func() bool { return g.pending == nil && g.indoor.mode == "room" })
	s, p, l, ok := g.indoorProjection()
	if !ok || !s.NearInteriorExit() || g.preview.s.InInterior() || g.preview.s.Player != at || g.preview.s.Interior.Visit != nil || p.Revision != rec.Revision+1 || g.movement.socket != nil {
		t.Fatal("bad room projection", p, l, ok)
	}
	// Exercise all four native review callbacks and actual server receipts:
	// no direct mutation, no locally persisted visit. The selected legal
	// positions come only from detached native PreviewInterior geometry.
	g.toggleMMOIndoorBuild(s)
	chair, ok := r.ActiveInteriorRoom().Find("interior.chair")
	if !ok {
		t.Fatal("authored chair")
	}
	coins, stock, count := g.preview.s.Coins, g.preview.s.InteriorStock(chair.ID), len(g.preview.s.InteriorPlacements())
	commit := func(req r.InteriorRequest) {
		t.Helper()
		rev := g.loaded.Farm.Revision
		wait("furniture review", func() bool { return g.reviewIndoorRequest(req) })
		if !g.confirmIndoorRequest() {
			t.Fatal("review confirmation rejected", req)
		}
		wait("owned furniture receipt + GET", func() bool { return g.pending == nil })
		if g.indoor.mode != "room" || g.loaded.Farm.Revision != rev+1 || g.indoor.floor != rev+1 || g.preview.s.InInterior() || g.preview.s.Player != at || g.preview.s.Interior.Visit != nil || g.notice != "Server đã cập nhật nội thất." {
			t.Fatalf("furniture not committed: mode=%s rev=%d want=%d notice=%q", g.indoor.mode, g.loaded.Farm.Revision, rev+1, g.notice)
		}
	}
	commit(r.InteriorRequest{Operation: r.InteriorBuy, Decor: chair.ID})
	if g.preview.s.Coins != coins-g.preview.s.CoinScale(chair.Price) || g.preview.s.InteriorStock(chair.ID) != stock+1 {
		t.Fatal("buy not exact")
	}
	findLegal := func(req r.InteriorRequest) r.InteriorRequest {
		t.Helper()
		s, _, _, ok := g.indoorProjection()
		if !ok {
			t.Fatal("room before preview")
		}
		for y := 48; y < 144; y += chair.Step {
			for x := 16; x < 176; x += chair.Step {
				req.X = x
				req.Y = y
				if _, _, e := mmoIndoorQuote(s, req); e == nil {
					return req
				}
			}
		}
		t.Fatal("no legal furniture placement")
		return req
	}
	place := findLegal(r.InteriorRequest{Operation: r.InteriorPlace, Decor: chair.ID})
	commit(place)
	if g.preview.s.InteriorStock(chair.ID) != stock || len(g.preview.s.InteriorPlacements()) != count+1 {
		t.Fatal("place not exact")
	}
	id := g.preview.s.Interior.NextPlacementID
	move := findLegal(r.InteriorRequest{Operation: r.InteriorMove, PlacementID: id})
	commit(move)
	oFound := false
	for _, o := range g.preview.s.InteriorPlacements() {
		if o.ID == id && o.X == move.X && o.Y == move.Y {
			oFound = true
		}
	}
	if !oFound || g.preview.s.InteriorStock(chair.ID) != stock {
		t.Fatal("move not exact")
	}
	// Commit reclaim once, but corrupt its HTTP receipt after server commit.
	// The shell must retain the original UUID and not optimistically reclaim.
	// The actual server permits 4 owned GETs/s, burst 8. Initial
	// farm/room reads plus three commands (preflight+GET each) can
	// consume all eight on fast Windows. Allow one token to refill
	// before the deliberately corrupted reclaim.
	time.Sleep(300 * time.Millisecond)
	f.corruptIndoorReceipt.Store(true)
	revBefore := g.loaded.Farm.Revision
	localBefore, _ := json.Marshal(g.preview.s)
	wait("reclaim review", func() bool {
		return g.reviewIndoorRequest(r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: id})
	})
	if !g.confirmIndoorRequest() {
		t.Fatal("reclaim confirm")
	}
	wait("ambiguous reclaim", func() bool { return g.pending == nil })
	intent, pending := g.indoorUnresolved()
	localAmbiguous, _ := json.Marshal(g.preview.s)
	if !pending || g.indoor.mode != "recover" || g.loaded.Farm.Revision != revBefore || !bytes.Equal(localBefore, localAmbiguous) || len(g.preview.s.InteriorPlacements()) != count+1 || f.corruptIndoorHits.Load() != 1 {
		t.Fatal("uncertain receipt resolved speculatively", pending, g.indoor.mode, g.loaded.Farm.Revision, f.corruptIndoorHits.Load())
	}
	committed, e := f.repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if e != nil || committed.Revision != revBefore+1 {
		t.Fatal("actual commit missing", e, committed.Revision)
	}
	// Model a human noticing the missing receipt and pressing R after
	// the rate bucket has refilled. A fast fixture used to issue its
	// tenth owned GET immediately, correctly receiving HTTP429.
	probe := &indoorReplayQAProbe{HTTP: f.api}
	g.api = probe
	var replayCalls int
	for attempt := 1; attempt <= 3; attempt++ {
		time.Sleep(1250 * time.Millisecond)
		probe.prepare()
		prior, stillPending := g.indoorUnresolved()
		if !stillPending || !sameMMORequest(prior.Request(), intent.Request()) || g.indoor.mode != "recover" || g.indoor.floor != revBefore || g.loaded.Farm.Revision != revBefore {
			t.Fatalf("before explicit R changed retained UUID/read floor: pending=%v mode=%s floor=%d rev=%d", stillPending, g.indoor.mode, g.indoor.floor, g.loaded.Farm.Revision)
		}
		if !g.sendMMOIndoorFurniture(intent, true) {
			t.Fatal("explicit R exact replay rejected")
		}
		wait("reclaim receipt resolved", func() bool { return g.pending == nil })
		replayRev, replayErr, readErr, calls := probe.outcome()
		if calls != attempt {
			t.Fatalf("unexpected number of receipt queries: attempts=%d calls=%d", attempt, calls)
		}
		replayCalls = calls
		afterReplay, e := f.repo.GetFarm(ctx, a.Account.ID, a.FarmID)
		if e != nil || afterReplay.Revision != committed.Revision || !bytes.Equal(committed.Data, afterReplay.Data) {
			t.Fatal("replay applied twice", e)
		}
		prior, pending = g.indoorUnresolved()
		t.Logf("replay attempt=%d receipt_rev=%d cmd_err=%v read_err=%v pending=%v mode=%s floor=%d notice=%q", attempt, replayRev, replayErr, readErr, pending, g.indoor.mode, g.indoor.floor, g.notice)
		if !pending {
			// A valid receipt is terminal even if its following GET was
			// rate-limited. Do not POST it again; mode recovery is a
			// separate explicit read after the limiter refills.
			if replayErr != nil || replayRev != revBefore+1 || g.indoor.mode != "recover" || g.indoor.floor != revBefore+1 || g.acknowledgedFloor[g.commandOwner()] != revBefore+1 {
				t.Fatalf("receipt did not resolve exactly: rev=%d err=%v mode=%s floor=%d ackfloor=%d", replayRev, replayErr, g.indoor.mode, g.indoor.floor, g.acknowledgedFloor[g.commandOwner()])
			}
			break
		}
		// Only an actual recognized 429 and wholly unchanged exact
		// intent/owned bytes permit the test's next explicit R.
		var localRetry []byte
		if g.preview != nil && g.preview.s != nil {
			localRetry, _ = json.Marshal(g.preview.s)
		}
		if !indoorReplayQARateLimited(replayErr) || replayRev != 0 || !sameMMORequest(prior.Request(), intent.Request()) || g.indoor.floor != revBefore || g.loaded.Farm.Revision != revBefore || !bytes.Equal(localBefore, localRetry) || attempt == 3 {
			t.Fatalf("unresolved replay not safe to retry: attempt=%d receipt_rev=%d cmd_err=%v read_err=%v floor=%d notice=%q", attempt, replayRev, replayErr, readErr, g.indoor.floor, g.notice)
		}
	}
	// The historical receipt is known. Recovery verifies only current
	// room/farm mode and owned snapshot, never resubmits the command.
	time.Sleep(1250 * time.Millisecond)
	if !g.beginMMOIndoorRecovery() {
		t.Fatal("explicit mode recovery after receipt")
	}
	wait("room verified after furniture replay", func() bool { return g.pending == nil && g.indoor.mode == "room" })
	if _, _, _, calls := probe.outcome(); calls != replayCalls {
		t.Fatal("mode recovery repeated acknowledged receipt POST")
	}

	if len(g.preview.s.InteriorPlacements()) != count || g.preview.s.InteriorStock(chair.ID) != stock+1 {
		t.Fatal("reclaim not exact")
	}
	if g.indoor.build.panel.build {
		g.toggleMMOIndoorBuild(g.preview.s)
	}
	p, l, ok = func() (protocol.IndoorPose, client.IndoorLease, bool) {
		p, pok := g.indoor.socket.LatestPose()
		l, lok := g.indoor.socket.Lease()
		return p, l, pok && lok
	}()
	if !ok {
		t.Fatal("fresh room after furniture receipt")
	}

	canonical, _ := json.Marshal(g.preview.s)
	firstGen := l.Generation
	// Confirm physical neutral before sending cardinal motion.
	physicalNeutral("neutral after receipt recovery")
	spawn := world.Vec{X: p.X, Y: p.Y}
	drive("actual indoor move", protocol.DirectionUp, func() bool {
		if g.indoor.socket == nil {
			return false
		}
		v, ok := g.indoor.socket.LatestPose()
		return ok && world.Dist2(spawn, world.Vec{X: v.X, Y: v.Y}) > 15*15
	})
	g.stepMMOIndoorMovement(protocol.DirectionStop, false)
	wait("stop after focus loss", func() bool { _, _, ok := g.indoor.socket.StoppedWitness(); return ok })
	if g.beginMMOIndoorLeave() {
		t.Fatal("left from away from actual portal")
	}
	g.stepMMOIndoorMovement(protocol.DirectionDown, true) // still held: latch blocks
	if g.player.current != (playerState{locationIndoor, playerLocked}) || g.player.output() != protocol.DirectionStop {
		t.Fatal("FSM resumed held indoor direction")
	}
	time.Sleep(150 * time.Millisecond)
	q, _, stopped := g.indoor.socket.StoppedWitness()
	if !stopped || q.Moving {
		t.Fatal("held direction after focus loss moved")
	}
	// Explicit room recovery after stale terminal; no speculative farm.
	g.indoor.socket.Close()
	g.stepMMOIndoorMovement(protocol.DirectionStop, true)
	if g.player.current != (playerState{locationTransition, playerLocked}) {
		t.Fatal("FSM retained motion after room disconnect")
	}
	if g.indoor.mode != "recover" || g.movement.socket != nil {
		t.Fatal("terminal fell back")
	}
	time.Sleep(600 * time.Millisecond)
	g.tickMMORecovery(time.Now())
	if !g.recovery.active || g.preview != nil {
		t.Fatal("auto recovery did not quarantine stale room")
	}
	g.tickMMORecovery(g.recovery.next)
	wait("room recovered automatically", func() bool { return g.pending == nil && g.indoor.mode == "room" })
	g.tickMMORecovery(time.Now())
	// Real Update requires a released input frame before accepting fresh controls.
	if g.mmoFocusInput(true, false, true) || g.mmoFocusInput(true, false, false) || !g.mmoFocusInput(true, false, false) {
		t.Fatal("auto recovery released held input early or failed to unlock")
	}
	p, l, ok = func() (protocol.IndoorPose, client.IndoorLease, bool) {
		p, pok := g.indoor.socket.LatestPose()
		l, lok := g.indoor.socket.Lease()
		return p, l, pok && lok
	}()
	if !ok || l.Generation == firstGen {
		t.Fatal("stale connection reused")
	}
	// Room reconnect resumes at actual current actor position or verified
	// authored respawn; do not assume arbitrary local feet.
	physicalNeutral("neutral after terminal recovery")
	if s, _, _, ok = g.indoorProjection(); !ok {
		t.Fatal("projection after reconnect")
	}
	if !s.NearInteriorExit() {
		drive("return toward doorway", protocol.DirectionDown, func() bool { s, _, _, ok := g.indoorProjection(); return ok && s.NearInteriorExit() })
		physicalNeutral("return stop")
	}
	time.Sleep(650 * time.Millisecond)
	wait("leave callback", g.beginMMOIndoorLeave)
	wait("verified farm after leave", func() bool { return g.pending == nil && g.indoor.mode == "" && g.movement.socket != nil })
	if g.preview.s.InInterior() || g.preview.s.Player != at || g.preview.s.Interior.Visit != nil || !g.farmNeutral {
		t.Fatal("not exact private exterior")
	}
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(canonical, after) {
		t.Fatal("room movement/reconnect/leave changed canonical farm")
	}
	other, e := f.repo.GetFarm(ctx, f.auth[1].Account.ID, f.auth[1].FarmID)
	if e != nil || other.Revision != f.baseline[1].Revision || !bytes.Equal(other.Data, f.baseline[1].Data) {
		t.Fatal("other farm changed")
	}
}
func TestMMOIndoorProjectionDetached(t *testing.T) {
	s := r.New()
	// Existing native doorway initializes the real authored room only.
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("native fixture")
	}
	at := s.InteriorPosition()
	if !s.LeaveInterior() {
		t.Fatal("native fixture leave")
	}
	before, _ := json.Marshal(s)
	p := protocol.IndoorPose{RoomID: r.MMOIndoorRoomID, Generation: 1, X: at.X, Y: at.Y}
	v, ok := mmoIndoorProjection(s, p)
	if !ok || !v.InInterior() || v.Interior == s.Interior || v.Interior.Visit == nil || !v.NearInteriorExit() {
		t.Fatal("projection")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) || s.InInterior() {
		t.Fatal("persistent Visit introduced")
	}
	p.X = -1
	if _, ok = mmoIndoorProjection(s, p); ok {
		t.Fatal("invalid feet")
	}
}
