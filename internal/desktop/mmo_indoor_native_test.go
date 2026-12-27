//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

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
	g := &mmoShell{api: f.api, auth: a, loaded: res.loaded, preview: &riverGame{s: res.state}, movement: mmoMovementUI{enabled: true}, lastRevision: rec.Revision, hasRevision: true}
	g.cachedPreview = g.preview
	defer func() { g.cancel(); g.resetMMOIndoor(); g.closeFarmMovement() }()
	farm, e := f.api.OpenFarmSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	g.finishFarmMovement(mmoResult{movement: farm})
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
	f.corruptIndoorReceipt.Store(true)
	revBefore := g.loaded.Farm.Revision
	wait("reclaim review", func() bool {
		return g.reviewIndoorRequest(r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: id})
	})
	if !g.confirmIndoorRequest() {
		t.Fatal("reclaim confirm")
	}
	wait("ambiguous reclaim", func() bool { return g.pending == nil })
	intent, pending := g.indoorUnresolved()
	if !pending || g.indoor.mode != "recover" || g.loaded.Farm.Revision != revBefore || len(g.preview.s.InteriorPlacements()) != count+1 || f.corruptIndoorHits.Load() != 1 {
		t.Fatal("uncertain receipt resolved speculatively", pending, g.indoor.mode, g.loaded.Farm.Revision, f.corruptIndoorHits.Load())
	}
	committed, e := f.repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if e != nil || committed.Revision != revBefore+1 {
		t.Fatal("actual commit missing", e, committed.Revision)
	}
	if !g.sendMMOIndoorFurniture(intent, true) {
		t.Fatal("explicit R exact replay rejected")
	}
	wait("reclaim receipt resolved", func() bool { return g.pending == nil })
	if _, pending = g.indoorUnresolved(); pending || g.indoor.mode != "recover" || g.indoor.floor != revBefore+1 {
		t.Fatal("replay did not resolve exact receipt")
	}
	afterReplay, e := f.repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if e != nil || afterReplay.Revision != committed.Revision || !bytes.Equal(committed.Data, afterReplay.Data) {
		t.Fatal("replay applied twice", e)
	}
	time.Sleep(600 * time.Millisecond)
	if !g.beginMMOIndoorRecovery() {
		t.Fatal("explicit mode recovery after receipt")
	}
	wait("room verified after furniture replay", func() bool { return g.pending == nil && g.indoor.mode == "room" })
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
	time.Sleep(150 * time.Millisecond)
	q, _, stopped := g.indoor.socket.StoppedWitness()
	if !stopped || q.Moving {
		t.Fatal("held direction after focus loss moved")
	}
	// Explicit room recovery after stale terminal; no speculative farm.
	g.indoor.socket.Close()
	g.stepMMOIndoorMovement(protocol.DirectionStop, true)
	if g.indoor.mode != "recover" || g.movement.socket != nil {
		t.Fatal("terminal fell back")
	}
	time.Sleep(600 * time.Millisecond)
	if !g.beginMMOIndoorRecovery() {
		t.Fatal("recovery callback")
	}
	wait("room recovered", func() bool { return g.pending == nil && g.indoor.mode == "room" })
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
