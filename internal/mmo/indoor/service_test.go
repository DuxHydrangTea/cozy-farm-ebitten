package indoor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

var epoch = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

func realEntry(t testing.TB) domain.IndoorEntry {
	t.Helper()
	if r.ActiveInteriorRoom() == nil {
		before := rc.Active()
		p, err := rc.LoadDir("../../../content/river")
		if err != nil {
			t.Fatal(err)
		}
		if err = rc.Activate(p); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := rc.Activate(before); err != nil {
				t.Error(err)
			}
		})
	}
	f, err := domain.NewFarm(context.Background(), epoch)
	if err != nil {
		t.Fatal(err)
	}
	st, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	door := st.Objects[0].Door().Center()
	door.X += 1.25 // actual fractional private doorstep, not canonical anchor
	e, err := domain.StageIndoorEnter(context.Background(), f, epoch, door)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func newTestService(t testing.TB) *Service {
	t.Helper()
	s, err := NewService()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func open(t testing.TB, s *Service, id Identity, a domain.IndoorAnchor, rev int64) (Lease, Pose) {
	t.Helper()
	l, p, e := s.Open(id, a, rev)
	if e != nil {
		t.Fatal(e)
	}
	return l, p
}
func snap(t testing.TB, s *Service, l Lease) Pose {
	t.Helper()
	p, e := s.Snapshot(l)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func code(t testing.TB, err error, want protocol.ErrorCode) {
	t.Helper()
	if protocol.ErrorCodeOf(err) != want {
		t.Fatalf("want %s got %v", want, err)
	}
}
func posePos(p Pose) world.Vec { return world.Vec{X: p.X, Y: p.Y} }
func runTicks(s *Service, n int) {
	for range n {
		s.Tick()
	}
}

func TestIndoorExactRoomGenerationSequenceMovementExpiry(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	id := Identity{"account-a", "farm-a", "session-a"}
	if _, _, err := s.Open(id, domain.IndoorAnchor{}, 0); protocol.ErrorCodeOf(err) != protocol.CodeInvalidAction {
		t.Fatal("arbitrary room accepted", err)
	}
	l, start := open(t, s, id, e.Anchor, 1)
	if start.RoomID != "river.main-house" || posePos(start) != e.Anchor.Geometry().Spawn() || start.Generation == 0 || start.Revision != 1 {
		t.Fatal("wrong authored spawn")
	}
	for _, other := range []Identity{{id.AccountID, id.FarmID, "other-session"}, {"other-account", id.FarmID, "other-session"}, {id.AccountID, "other-farm", "other-session"}} {
		_, _, err := s.Open(other, e.Anchor, 1)
		code(t, err, protocol.CodeForbidden)
	}
	code(t, s.MoveInput(l, 0, protocol.DirectionUp), protocol.CodeInvalidRequest)
	code(t, s.MoveInput(l, math.MaxUint64, protocol.DirectionUp), protocol.CodeInvalidRequest)
	code(t, s.MoveInput(l, 1, "diagonal"), protocol.CodeInvalidRequest)
	for seq := uint64(1); seq <= 1000; seq++ {
		if err := s.MoveInput(l, seq, protocol.DirectionUp); err != nil {
			t.Fatal(err)
		}
	}
	// Packet rate cannot move without the one owned server tick.
	if p := snap(t, s, l); posePos(p) != posePos(start) || p.AckSeq != 1000 {
		t.Fatal("input flood displaced actor")
	}
	code(t, s.MoveInput(l, 999, protocol.DirectionDown), protocol.CodeRequestConflict)
	if events := s.Tick(); len(events) != 0 {
		t.Fatal("first tick emitted outside 10Hz")
	}
	first := snap(t, s, l)
	if first.Y != start.Y-StepPixels || first.X != start.X || !first.Moving {
		t.Fatal("not one native cardinal sweep", first)
	}
	ev := s.Tick()
	if len(ev) != 1 || ev[0].FarmID != id.FarmID || ev[0].Pose.Y != start.Y-2*StepPixels || ev[0].Pose.AckSeq != 1000 {
		t.Fatal("wrong owned 10Hz snapshot")
	}
	raw, err := json.Marshal(ev[0])
	if err != nil || strings.Contains(string(raw), id.FarmID) || strings.Contains(string(raw), id.AccountID) || strings.Contains(string(raw), id.SessionID) {
		t.Fatal("private routing identity appeared in pose")
	}
	runTicks(s, InputTimeoutTicks)
	if p := snap(t, s, l); p.Moving {
		t.Fatal("input did not time out")
	}
	s.mu.Lock()
	dir := s.actors[id.AccountID].dir
	s.mu.Unlock()
	if dir != protocol.DirectionStop {
		t.Fatal("deadman held movement")
	}
	// Duplicate seq never refreshes the lease. Tick to disconnect within grace.
	for i := 0; i < ConnectionTimeoutTicks-InputTimeoutTicks; i++ {
		_ = s.MoveInput(l, 1000, protocol.DirectionUp)
		s.Tick()
	}
	_, err = s.Snapshot(l)
	code(t, err, protocol.CodeUnauthenticated)
	if present, same := s.Membership(id); !present || !same {
		t.Fatal("grace membership lost")
	}
	_, _, err = s.Reconnect(Identity{id.AccountID, id.FarmID, "other-session"})
	code(t, err, protocol.CodeForbidden)
	newer, p, err := s.Reconnect(id)
	if err != nil || newer == l || p.AckSeq != 0 || p.Moving {
		t.Fatal("reconnect did not reset exact lease", err)
	}
	s.Disconnect(l)
	code(t, s.MoveInput(l, 1001, protocol.DirectionDown), protocol.CodeUnauthenticated)
	if _, err = s.Snapshot(newer); err != nil {
		t.Fatal("stale cleanup revoked new actor")
	}
	s.RevokeSession(id.AccountID, "other-session")
	if _, err = s.Snapshot(newer); err != nil {
		t.Fatal("other session revoked room")
	}
	s.Disconnect(newer)
	runTicks(s, GraceTicks+1)
	if present, _ := s.Membership(id); present {
		t.Fatal("disconnected actor survived grace")
	}
	_, _, err = s.Reconnect(id)
	code(t, err, protocol.CodeUnauthenticated)
	restored, atDoor := open(t, s, id, e.Anchor, 1)
	if restored == newer || posePos(atDoor) != posePos(start) {
		t.Fatal("new verified entry did not spawn native doorway")
	}
	s.RevokeSession(id.AccountID, id.SessionID)
	if present, _ := s.Membership(id); present {
		t.Fatal("scoped revoke leaked membership")
	}
}

func applyFurniture(t *testing.T, f domain.Farm, pose domain.IndoorCommandPose, rev int64, kind string, payload any) (domain.Farm, domain.Result) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	p, err := domain.PrepareCommand(context.Background(), epoch, rev, domain.Command{Type: kind, Payload: raw})
	if err != nil {
		t.Fatal(err)
	}
	next, result, err := p.MutateInteriorAt(f, pose)
	if err != nil {
		t.Fatal(kind, err)
	}
	var out domain.Result
	if err = json.Unmarshal(result, &out); err != nil {
		t.Fatal(err)
	}
	return next, out
}

func TestIndoorFurnitureFreezeCommitAndOtherActorIndependent(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	a := Identity{"a", "farm-a", "session-a"}
	b := Identity{"b", "farm-b", "session-b"}
	al, _ := open(t, s, a, e.Anchor, 1)
	bl, initialB := open(t, s, b, e.Anchor, 7)
	if err := s.MoveInput(al, 1, protocol.DirectionUp); err != nil {
		t.Fatal(err)
	}
	runTicks(s, 2)
	before := snap(t, s, al)
	ticket, pose, err := s.BeginFurniture(al, 1)
	if err != nil || pose.Position != posePos(before) || pose.Exterior != e.Anchor.Exterior() {
		t.Fatal("not exact frozen pose", err)
	}
	code(t, s.MoveInput(al, 2, protocol.DirectionUp), protocol.CodeUnavailable)
	_, _, err = s.Reconnect(a)
	code(t, err, protocol.CodeUnavailable)
	_, _, err = s.BeginExit(al, 1)
	code(t, err, protocol.CodeUnavailable)
	if err = s.MoveInput(bl, 1, protocol.DirectionUp); err != nil {
		t.Fatal(err)
	}
	runTicks(s, 2)
	if p := snap(t, s, al); posePos(p) != pose.Position || !p.Busy || p.Moving {
		t.Fatal("busy actor moved during detached transaction")
	}
	if p := snap(t, s, bl); p.Y >= initialB.Y {
		t.Fatal("other actor stalled by frozen command")
	}
	f, bought := applyFurniture(t, e.Farm, pose, 1, "furniture_buy", protocol.FurnitureBuyPayload{Decor: "interior.chair"})
	if bought.Furniture == nil || bought.Furniture.StockDelta != 1 {
		t.Fatal("native purchase missing")
	}
	anchor, err := domain.LoadIndoorAnchor(f)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishFurniture(ticket, 2, anchor); err != nil {
		t.Fatal(err)
	}
	code(t, s.FinishFurniture(ticket, 2, anchor), protocol.CodeUnauthenticated)
	if p := snap(t, s, al); p.Revision != 2 || p.Busy || posePos(p) != pose.Position {
		t.Fatal("verified commit published wrong pose/revision")
	}
	// Native chair changes collision across the actual up corridor at x=96.
	// The original geometry must remain immutable for B.
	point := world.Vec{X: 96, Y: 88}
	if !anchor.Geometry().Fits(point) {
		t.Fatal("chair fixture not initially free")
	}
	ticket, pose, err = s.BeginFurniture(al, 2)
	if err != nil {
		t.Fatal(err)
	}
	f, placed := applyFurniture(t, f, pose, 2, "furniture_place", protocol.FurniturePlacePayload{Decor: "interior.chair", X: 96, Y: 88})
	if placed.Furniture == nil || placed.Furniture.Placement == nil {
		t.Fatal("native placement missing")
	}
	updated, err := domain.LoadIndoorAnchor(f)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Geometry().Fits(point) || !anchor.Geometry().Fits(point) {
		t.Fatal("new layout collision did not isolate old geometry")
	}
	if err = s.FinishFurniture(ticket, 3, updated); err != nil {
		t.Fatal(err)
	}
	if err = s.MoveInput(al, 2, protocol.DirectionUp); err != nil {
		t.Fatal(err)
	}
	runTicks(s, 20)
	p := snap(t, s, al)
	if p.Y <= point.Y || p.Moving || p.Revision != 3 {
		t.Fatal("service tunneled through newly committed chair", p)
	}
	st, err := domain.Decode(f)
	if err != nil || st.Interior.Visit != nil || st.Player != e.Anchor.Exterior() {
		t.Fatal("furniture commit persisted indoor actor position", err)
	}
	// Known rollback keeps exact current geometry; an ambiguous commit
	// invalidates the actor rather than driving against potentially stale layout.
	t2, _, err := s.BeginFurniture(al, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Abort(t2); err != nil {
		t.Fatal(err)
	}
	if after := snap(t, s, al); posePos(after) != posePos(p) || after.Revision != 3 || after.Busy {
		t.Fatal("known rollback altered live geometry")
	}
	t3, _, err := s.BeginFurniture(al, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Invalidate(t3); err != nil {
		t.Fatal(err)
	}
	if present, _ := s.Membership(a); present {
		t.Fatal("ambiguous commit retained old actor")
	}
	if _, err = s.Snapshot(bl); err != nil {
		t.Fatal("ambiguous A commit evicted B")
	}
}

func TestIndoorExitVerifiedExactCheckpointAndBusyRecovery(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	id := Identity{"a", "farm-a", "session-a"}
	l, start := open(t, s, id, e.Anchor, 1)
	ticket, pose, err := s.BeginExit(l, 1)
	if err != nil || pose.Position != posePos(start) {
		t.Fatal("actual doorway exit", err)
	}
	// Simulated failed durable verification: abort without dropping membership.
	if err = s.Abort(ticket); err != nil {
		t.Fatal(err)
	}
	if present, same := s.Membership(id); !present || !same {
		t.Fatal("failed exit lost actor")
	}
	// Move into room, not at exit. Native reach must reject the action.
	if err = s.MoveInput(l, 1, protocol.DirectionUp); err != nil {
		t.Fatal(err)
	}
	runTicks(s, 6)
	_, _, err = s.BeginExit(l, 1)
	code(t, err, protocol.CodeInvalidAction)
	// Walk back using the same native swept movement.
	if err = s.MoveInput(l, 2, protocol.DirectionDown); err != nil {
		t.Fatal(err)
	}
	runTicks(s, 6)
	ticket, pose, err = s.BeginExit(l, 1)
	if err != nil {
		t.Fatal("real door unreachable", err)
	}
	if _, err = s.FinishExit(ticket, 2, e.Anchor); protocol.ErrorCodeOf(err) != protocol.CodeStaleRevision {
		t.Fatal("wrong durable revision released room", err)
	}
	if present, _ := s.Membership(id); present {
		t.Fatal("known revision divergence kept stale room")
	}
	// Recover only using a freshly verified committed checkpoint/lease.
	l, _ = open(t, s, id, e.Anchor, 1)
	ticket, pose, err = s.BeginExit(l, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Socket drops after capture: no exit without live lease, then reconnect.
	s.Disconnect(l)
	if _, err = s.FinishExit(ticket, 1, e.Anchor); protocol.ErrorCodeOf(err) != protocol.CodeStaleRevision {
		t.Fatal("disconnected ticket left room", err)
	}
	if err = s.Abort(ticket); err != nil {
		t.Fatal(err)
	}
	l, _, err = s.Reconnect(id)
	if err != nil {
		t.Fatal(err)
	}
	ticket, pose, err = s.BeginExit(l, 1)
	if err != nil {
		t.Fatal(err)
	}
	returned, err := domain.VerifyIndoorExit(context.Background(), e.Farm, pose)
	if err != nil || returned != e.Anchor.Exterior() {
		t.Fatal("native durable exit verification", err)
	}
	out, err := s.FinishExit(ticket, 1, e.Anchor)
	if err != nil || out != returned {
		t.Fatal("verified exact exit", err)
	}
	if present, _ := s.Membership(id); present {
		t.Fatal("successful exit retained indoor actor")
	}
	code(t, s.Abort(ticket), protocol.CodeUnauthenticated)
}

func TestIndoorRefreshAndForgottenTicketFailClosed(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	id := Identity{"a", "farm-a", "session-a"}
	l, _ := open(t, s, id, e.Anchor, 1)
	ticket, _, err := s.BeginRefresh(l)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishRefresh(ticket, 4, e.Anchor); err != nil {
		t.Fatal("verified newer catchup revision", err)
	}
	if p := snap(t, s, l); p.Revision != 4 || p.Busy {
		t.Fatal("catchup did not update exact actor")
	}
	ticket, _, err = s.BeginFurniture(l, 4)
	if err != nil {
		t.Fatal(err)
	}
	// An impossible commit revision cannot leave a stale geometry live.
	code(t, s.FinishFurniture(ticket, 6, e.Anchor), protocol.CodeStaleRevision)
	if present, _ := s.Membership(id); present {
		t.Fatal("unverified commit retained actor")
	}
	l, _ = open(t, s, id, e.Anchor, 6)
	ticket, _, err = s.BeginFurniture(l, 6)
	if err != nil {
		t.Fatal(err)
	}
	runTicks(s, BusyTimeoutTicks)
	if present, _ := s.Membership(id); present {
		t.Fatal("forgotten transaction froze actor indefinitely")
	}
	code(t, s.FinishFurniture(ticket, 7, e.Anchor), protocol.CodeUnauthenticated)
}

func TestIndoorBoundedCapacityConcurrentInputAndOverflow(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	leases := make([]Lease, MaxActors)
	for i := range leases {
		id := Identity{fmt.Sprintf("account-%d", i), fmt.Sprintf("farm-%d", i), fmt.Sprintf("session-%d", i)}
		leases[i], _ = open(t, s, id, e.Anchor, 1)
	}
	_, _, err := s.Open(Identity{"overflow", "overflow-farm", "overflow-session"}, e.Anchor, 1)
	code(t, err, protocol.CodeUnavailable)
	// One server-owned ticker plus concurrent input/read from independent
	// actors. No position/room fields are accepted; stale seq rejected.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		l := leases[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := uint64(1); n <= 100; n++ {
				_ = s.MoveInput(l, n, protocol.DirectionUp)
				_, _ = s.Snapshot(l)
			}
		}()
	}
	for range 20 {
		s.Tick()
	}
	wg.Wait()
	for _, l := range leases {
		p := snap(t, s, l)
		if !e.Anchor.Geometry().Fits(posePos(p)) {
			t.Fatal("actor outside native geometry")
		}
	}
	s.mu.Lock()
	s.tick = math.MaxUint64 - ConnectionTimeoutTicks - GraceTicks - BusyTimeoutTicks
	s.mu.Unlock()
	if ev := s.Tick(); len(ev) != 0 {
		t.Fatal("overflow published snapshot")
	}
	if present, _ := s.Membership(leases[0].id); present {
		t.Fatal("tick overflow retained actor")
	}
	_, _, err = s.Open(Identity{"next", "next-farm", "next-session"}, e.Anchor, 1)
	code(t, err, protocol.CodeUnavailable)
}

func TestIndoorDisconnectDuringAdmittedCommitPreservesVerifiedGeometryOnReconnect(t *testing.T) {
	e := realEntry(t)
	s := newTestService(t)
	id := Identity{"a", "farm-a", "session-a"}
	l, start := open(t, s, id, e.Anchor, 1)
	ticket, pose, err := s.BeginFurniture(l, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.Disconnect(l)
	// Disconnect after capture cannot undo a command already admitted to CAS,
	// but no new socket generation may enter until outcome is reconciled.
	_, _, err = s.Reconnect(id)
	code(t, err, protocol.CodeUnavailable)
	f, _ := applyFurniture(t, e.Farm, pose, 1, "furniture_buy", protocol.FurnitureBuyPayload{Decor: "interior.chair"})
	anchor, err := domain.LoadIndoorAnchor(f)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishFurniture(ticket, 2, anchor); err != nil {
		t.Fatal("authorized commit lost on disconnect", err)
	}
	newer, p, err := s.Reconnect(id)
	if err != nil || newer == l || p.Revision != 2 || posePos(p) != posePos(start) || p.Busy {
		t.Fatal("verified geometry not recovered", err)
	}
	code(t, s.FinishFurniture(ticket, 2, anchor), protocol.CodeUnauthenticated)
	code(t, s.MoveInput(l, 1, protocol.DirectionUp), protocol.CodeUnauthenticated)
}

// CPU-only witness: 100 real indoor actors, fresh actual cardinal inputs
// and server tick/10Hz routing. Not a socket/database/player-capacity claim.
func BenchmarkIndoor100ActorTickWithInputs(b *testing.B) {
	e := realEntry(b)
	s := newTestService(b)
	leases := make([]Lease, 100)
	for i := range leases {
		id := Identity{fmt.Sprintf("account-%d", i), fmt.Sprintf("farm-%d", i), fmt.Sprintf("session-%d", i)}
		leases[i], _ = open(b, s, id, e.Anchor, 1)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dir := protocol.DirectionUp
		if i%2 != 0 {
			dir = protocol.DirectionDown
		}
		for _, l := range leases {
			if err := s.MoveInput(l, uint64(i+1), dir); err != nil {
				b.Fatal(err)
			}
		}
		s.Tick()
	}
}

func TestIndoorServiceEntropyFailClosed(t *testing.T) {
	for _, entropy := range [][]byte{nil, {1, 2}, make([]byte, 16), bytes.Repeat([]byte{1}, 16), bytes.Repeat([]byte{255}, 24)} {
		s, err := newService(bytes.NewReader(entropy))
		if s != nil || err == nil {
			t.Fatal("unusable entropy created service")
		}
	}
	e := realEntry(t)
	var zero Service
	_, _, err := zero.Open(Identity{"a", "farm-a", "session-a"}, e.Anchor, 1)
	code(t, err, protocol.CodeUnavailable)
}

func TestIndoorCrossServiceHandlesCannotAlias(t *testing.T) {
	e := realEntry(t)
	id := Identity{"account-a", "farm-a", "same-durable-session"}
	for _, kind := range []ticketKind{ticketFurniture, ticketExit, ticketRefresh} {
		a, b := newTestService(t), newTestService(t)
		old, start := open(t, a, id, e.Anchor, 1)
		live, current := open(t, b, id, e.Anchor, 1)
		if old.generation != live.generation || start.Generation == current.Generation || posePos(start) != posePos(current) || start.Revision != current.Revision || old == live || old.epoch == live.epoch {
			t.Fatal("expected equal local generation and feet but distinctive wire generation and private lease")
		}
		_, err := b.Snapshot(old)
		code(t, err, protocol.CodeUnauthenticated)
		code(t, b.Touch(old), protocol.CodeUnauthenticated)
		code(t, b.MoveInput(old, 1, protocol.DirectionUp), protocol.CodeUnauthenticated)
		b.Disconnect(old)
		if snap(t, b, live) != current {
			t.Fatal("stale disconnect affected new service")
		}
		stale, sp, err := a.begin(old, kind, 1)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = b.begin(old, kind, 1)
		code(t, err, protocol.CodeUnauthenticated)
		fresh, fp, err := b.begin(live, kind, 1)
		if err != nil {
			t.Fatal(err)
		}
		if fresh.nonce != stale.nonce || fresh.revision != stale.revision || fp != sp || fresh == stale {
			t.Fatal("expected otherwise identical ticket, distinct epoch")
		}
		code(t, b.Abort(stale), protocol.CodeUnauthenticated)
		code(t, b.Invalidate(stale), protocol.CodeUnauthenticated)
		switch kind {
		case ticketFurniture:
			code(t, b.FinishFurniture(stale, 2, e.Anchor), protocol.CodeUnauthenticated)
		case ticketExit:
			_, err = b.FinishExit(stale, 1, e.Anchor)
			code(t, err, protocol.CodeUnauthenticated)
		case ticketRefresh:
			code(t, b.FinishRefresh(stale, 2, e.Anchor), protocol.CodeUnauthenticated)
		}
		p := snap(t, b, live)
		if !p.Busy || p.Revision != 1 || posePos(p) != posePos(current) {
			t.Fatal("stale ticket altered live actor")
		}
		if err = b.Abort(fresh); err != nil {
			t.Fatal(err)
		}
		// Reconnect also receives the epoch and resets generation within it.
		next, _, err := b.Reconnect(id)
		if err != nil || next.epoch != live.epoch || next.generation == live.generation {
			t.Fatal("reconnect epoch or generation", err)
		}
		code(t, b.MoveInput(old, 1, protocol.DirectionDown), protocol.CodeUnauthenticated)
	}
}
