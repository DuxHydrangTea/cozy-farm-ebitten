package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func openTest(t *testing.T, s *Service, who, id, session string) (MovementLease, FarmPose) {
	t.Helper()
	l, p, err := s.OpenMovement(context.Background(), who, id, session)
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "farm_pose" || p.Generation == 0 || p.AckSeq != 0 {
		t.Fatal("bad initial pose", p)
	}
	return l, p
}
func getPose(t *testing.T, s *Service, l MovementLease) FarmPose {
	t.Helper()
	p, err := s.MovementPose(l)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func move(t *testing.T, s *Service, l MovementLease, seq uint64, d protocol.Direction, n int) FarmPose {
	t.Helper()
	if err := s.MoveInput(l, seq, d); err != nil {
		t.Fatal(err)
	}
	for range n {
		s.TickMovement()
	}
	return getPose(t, s, l)
}
func TestFarmMovementInputTickAndReach(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	l, p := openTest(t, s, owner, farmID, "session-a")
	target := domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":61,"col":97,"crop_id":0}`)}
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "out-of-range", 0, target); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("remote sow", err)
	}
	if _, _, err := s.OpenMovement(ctx, stranger, farmID, "evil"); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("foreign lease", err)
	}
	for i := uint64(1); i <= 1000; i++ {
		if err := s.MoveInput(l, i, protocol.DirectionRight); err != nil {
			t.Fatal(err)
		}
	}
	if before := getPose(t, s, l); before.X != p.X || before.Y != p.Y || before.AckSeq != 1000 {
		t.Fatal("input flood moved", before)
	}
	if err := s.MoveInput(l, 999, protocol.DirectionLeft); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveInput(l, 1001, "diagonal"); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("bad direction", err)
	}
	s.TickMovement()
	s.TickMovement()
	q := getPose(t, s, l)
	if q.X != p.X+2*MovementStepPixels || q.Y != p.Y || q.AckSeq != 1000 || !q.Moving {
		t.Fatal("not fixed tick", p, q)
	}
	if repo.commits != 0 {
		t.Fatal("tick touched DB")
	}
	if _, err := s.Command(ctx, owner, farmID, "legacy", 0, target); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("legacy bypass", err)
	}
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-b", "wrong-session", 0, target); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("session bypass", err)
	}
	receipt, err := s.CommandForSession(ctx, owner, farmID, "session-a", "move-sow", 0, target)
	if err != nil || receipt.Revision != 1 {
		t.Fatal("reachable target after move", err, receipt)
	}
	snap, st := stateAt(t, repo, owner, farmID)
	if snap.Revision != 1 || st.Player.X != q.X || !st.Fields[r.At(61, 97).ID()].Planted {
		t.Fatal("pose+action not atomic")
	}
	// Move after command, then replay the old ID. Must not attach the new
	// pose, rewind the live pose, or run side effects again.
	before := move(t, s, l, 1001, protocol.DirectionLeft, 1)
	dup, err := s.CommandForSession(ctx, owner, farmID, "session-a", "move-sow", 0, target)
	if err != nil || !dup.Replayed || !bytes.Equal(receipt.Response, dup.Response) {
		t.Fatal("bad replay", err)
	}
	after := getPose(t, s, l)
	if before.X != after.X || after.Revision != 1 || repo.commits != 1 {
		t.Fatal("replay changed pose/rev")
	}
	if _, err = s.CommandForSession(ctx, owner, farmID, "session-a", internalPosePrefix+"fake", 1, target); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("reserved id", err)
	}
	if _, err = s.CommandForSession(ctx, owner, farmID, "session-a", "stale", 0, target); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("not stale", err)
	}
	if _, err = s.MovementPose(l); err != nil {
		t.Fatal("stale client revoked valid lease", err)
	}
}
func TestMovementNativeSweptCollisionAndTimeout(t *testing.T) {
	s, repo, _ := testService(t)
	l, p := openTest(t, s, owner, farmID, "session-a")
	_, oracle := stateAt(t, repo, owner, farmID)
	// Compare the entire path against River's true swept axis Move,
	// including the actual starter lamp/post and terrain. No direct teleport.
	seq := uint64(0)
	blocked := 0
	for _, d := range []protocol.Direction{protocol.DirectionLeft, protocol.DirectionUp, protocol.DirectionRight, protocol.DirectionDown} {
		for range 32 {
			seq++
			prior := oracle.Player
			switch d {
			case protocol.DirectionLeft:
				oracle.Move(-MovementStepPixels, 0)
			case protocol.DirectionRight:
				oracle.Move(MovementStepPixels, 0)
			case protocol.DirectionUp:
				oracle.Move(0, -MovementStepPixels)
			case protocol.DirectionDown:
				oracle.Move(0, MovementStepPixels)
			}
			if oracle.Player == prior {
				blocked++
			}
			q := move(t, s, l, seq, d, 1)
			if (world.Vec{X: q.X, Y: q.Y}) != oracle.Player || q.Moving != (oracle.Player != prior) {
				t.Fatal("collision parity", q, oracle.Player)
			}
		}
	}
	if blocked == 0 {
		t.Fatal("fixture missed real collision")
	}
	if repo.commits != 0 {
		t.Fatal("movement wrote")
	}
	// Stop receiving fresh seq (old inputs and ping cannot keep movement
	// alive). Direction has a 2s deadline, independent of heartbeat.
	seq++
	if err := s.MoveInput(l, seq, protocol.DirectionRight); err != nil {
		t.Fatal(err)
	}
	for range MovementInputTimeout {
		if err := s.TouchMovement(l); err != nil {
			t.Fatal(err)
		}
		_ = s.MoveInput(l, seq, protocol.DirectionRight)
		s.TickMovement()
	}
	stopped := getPose(t, s, l)
	if stopped.Moving {
		t.Fatal("no input timeout", stopped)
	}
	for range 20 {
		s.TickMovement()
	}
	now := getPose(t, s, l)
	if now.X != stopped.X || now.Y != stopped.Y {
		t.Fatal("old seq prolonged movement")
	}
	if math.Hypot(p.X-now.X, p.Y-now.Y) > float64(200)*MovementStepPixels {
		t.Fatal("speed abuse")
	}
}
func TestMovementCheckpointReconnectCatchupAndFailedCommit(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testService(t)
	l, _ := openTest(t, s, owner, farmID, "session-a")
	first := move(t, s, l, 1, protocol.DirectionRight, 2)
	_ = s.MoveInput(l, 2, protocol.DirectionStop)
	// First checkpoint is delayed, same-minute GET retains committed pose.
	read, err := s.Read(ctx, owner, farmID)
	if err != nil || read.Snapshot.Revision != 0 {
		t.Fatal("same minute wrote", err)
	}
	repo.failCommit = true
	if _, err = s.CommandForSession(ctx, owner, farmID, "session-a", "fail", 0, sow()); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("expected fail", err)
	}
	snap, old := stateAt(t, repo, owner, farmID)
	live := getPose(t, s, l)
	if snap.Revision != 0 || old.Player.X == live.X || first.X != live.X {
		t.Fatal("failed commit published")
	}
	repo.failCommit = false
	for i := 0; i < MovementCheckpointTicks; i++ {
		if i%100 == 0 {
			_ = s.TouchMovement(l)
		}
		s.TickMovement()
	}
	n, err := s.CheckpointMovement(ctx)
	if err != nil || n != 1 {
		t.Fatal("checkpoint", n, err)
	}
	snap, st := stateAt(t, repo, owner, farmID)
	if snap.Revision != 1 || st.Player.X != first.X {
		t.Fatal("checkpoint pose/rev", snap.Revision, st.Player)
	}
	if n, err = s.CheckpointMovement(ctx); err != nil || n != 0 {
		t.Fatal("clean checkpoint wrote", n, err)
	}
	moved := move(t, s, l, 3, protocol.DirectionRight, 2)
	_ = s.MoveInput(l, 4, protocol.DirectionStop)
	clock.Advance(time.Minute)
	read, err = s.Read(ctx, owner, farmID)
	if err != nil || read.Snapshot.Revision != 2 {
		t.Fatal("catchup", err)
	}
	_, st = stateAt(t, repo, owner, farmID)
	if st.Player.X != moved.X || getPose(t, s, l).Revision != 2 {
		t.Fatal("catchup lost RAM pose")
	}
	moved = move(t, s, l, 5, protocol.DirectionRight, 1)
	l2, p2 := openTest(t, s, owner, farmID, "session-b")
	if p2.Generation == l.generation || p2.X != moved.X || p2.Revision != 3 {
		t.Fatal("reconnect position", p2, moved)
	}
	if err = s.MoveInput(l, 6, protocol.DirectionLeft); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("old lease", err)
	}
	if err = s.CloseMovement(ctx, l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("old close", err)
	}
	if err = s.CancelMovementSession(ctx, owner, farmID, "session-a"); err != nil {
		t.Fatal(err)
	}
	_ = getPose(t, s, l2)
	if err = s.ExitFarmAtPortal(ctx, l2); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("far portal accepted", err)
	}
	// Abrupt server restart uses the last checkpoint, not volatile pose.
	volatile := move(t, s, l2, 1, protocol.DirectionRight, 1)
	restarted, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	l3, p3 := openTest(t, restarted, owner, farmID, "session-c")
	if p3.X == volatile.X || p3.X != p2.X || p3.Revision != 3 {
		t.Fatal("restart not checkpoint", p3, volatile)
	}
	if err = restarted.CloseMovement(ctx, l3); err != nil {
		t.Fatal(err)
	}
}
func TestMovementExternalCASAndBoundedActorExpiry(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	l, _ := openTest(t, s, owner, farmID, "session-a")
	move(t, s, l, 1, protocol.DirectionRight, 1)
	// Simulate another committed actor/writer (e.g. placement). Even though
	// both repositories are trusted, the stale geometry may not cross CAS.
	repo.mu.Lock()
	ext := repo.farms[farmID]
	ext.Revision++
	repo.farms[farmID] = ext
	repo.mu.Unlock()
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "external", 0, sow()); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("stale CAS", err)
	}
	if _, err := s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("stale projection survived", err)
	}
	l2, p := openTest(t, s, owner, farmID, "session-a")
	if p.Revision != 1 {
		t.Fatal("new committed revision")
	}
	move(t, s, l2, 1, protocol.DirectionRight, 1)
	for range MovementLeaseTimeout {
		s.TickMovement()
	}
	if _, err := s.MovementPose(l2); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("expired lease active", err)
	}
	if n, err := s.CheckpointMovement(ctx); err != nil || n != 1 {
		t.Fatal("expiry checkpoint", n, err)
	}
	if len(s.movement.ids()) != 0 {
		t.Fatal("expired actor not evicted")
	}
	// Empty/invalid engagements must not leak map entries.
	for i := 0; i < 100; i++ {
		_, _, _ = s.OpenMovement(ctx, stranger, farmID, "evil")
	}
	if len(s.movement.ids()) != 0 {
		t.Fatal("rejected actor leaked")
	}
}

type blockingMovementRepo struct {
	*fakeRepo
	entered, unblock chan struct{}
	once             sync.Once
}

func (b *blockingMovementRepo) Apply(ctx context.Context, ownerID, id, req string, rev int64, hash [32]byte, fn storage.Mutator) (storage.Receipt, error) {
	if req == "slow" {
		b.once.Do(func() { close(b.entered) })
		select {
		case <-b.unblock:
		case <-ctx.Done():
			return storage.Receipt{}, ctx.Err()
		}
	}
	return b.fakeRepo.Apply(ctx, ownerID, id, req, rev, hash, fn)
}
func TestMovementBlockedFarmDoesNotStallOtherTicks(t *testing.T) {
	ctx := context.Background()
	_, repo, clock := testService(t)
	b := &blockingMovementRepo{fakeRepo: repo, entered: make(chan struct{}), unblock: make(chan struct{})}
	s, err := New(b, clock)
	if err != nil {
		t.Fatal(err)
	}
	l, p := openTest(t, s, owner, farmID, "session-a")
	l2, p2 := openTest(t, s, stranger, strangerFarm, "session-b")
	_ = s.MoveInput(l, 1, protocol.DirectionRight)
	_ = s.MoveInput(l2, 1, protocol.DirectionRight)
	done := make(chan error, 1)
	go func() { _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "slow", 0, sow()); done <- err }()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("command didn't enter")
	}
	for range 2 {
		s.TickMovement()
	}
	got := getPose(t, s, l2)
	if got.X != p2.X+2*MovementStepPixels {
		t.Fatal("other farm blocked", got)
	}
	close(b.unblock)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got = getPose(t, s, l)
	if got.X != p.X || got.Revision != 1 {
		t.Fatal("tick raced durable action", got)
	}
}

func TestMovementPortalChecksAndCheckpoint(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	snap, st := stateAt(t, repo, owner, farmID)
	gate := r.FarmTownGate().Center()
	if !st.FarmSweepClear(gate, gate) {
		t.Fatal("fixture gate unavailable")
	}
	// Trusted QA fixture only: position at gate, no network teleport.
	f, err := domain.CheckpointPose(ctx, fromSnapshot(snap), gate)
	if err != nil {
		t.Fatal(err)
	}
	repo.farms[farmID] = withFarm(snap, f)
	l, _ := openTest(t, s, owner, farmID, "session-a")
	if err = s.ExitFarmAtPortal(ctx, l); err != nil {
		t.Fatal("actual portal rejected", err)
	}
	if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("portal retained lease")
	}
	l, _ = openTest(t, s, owner, farmID, "session-a")
	repo.mu.Lock()
	ext := repo.farms[farmID]
	ext.Revision++
	repo.farms[farmID] = ext
	repo.mu.Unlock()
	if err = s.ExitFarmAtPortal(ctx, l); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("stale clean portal", err)
	}
}

// Simulate a future typed placement command with the existing validated
// River Place API, serialized in the exact same actor/transaction lane.
// The registry for placement is a separate M2 task; no endpoint is added.
func TestMovementCommittedPlacementRebuildsCollisionView(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	l, p := openTest(t, s, owner, farmID, "session-a")
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	origin := world.Vec{X: p.X, Y: p.Y}
	var candidate storage.Snapshot
	placed := false
	// Find a real placeable fence on the northward walking segment.
	for row := 58; row >= 54 && !placed; row-- {
		snap, st := stateAt(t, repo, owner, farmID)
		o := r.Object{Kind: r.Fence, Foot: r.At(row, 93)}
		if st.Place(o, -1, true) != "" {
			continue
		}
		oldPos, newPos := origin, origin
		for i := 0; i < 20; i++ {
			q := newPos.Add(world.Vec{Y: -MovementStepPixels})
			if !e.actor.view.FarmSweepClear(oldPos, q) {
				break
			}
			if !st.FarmSweepClear(newPos, q) {
				placed = true
				break
			}
			oldPos = q
			newPos = q
		}
		if !placed {
			continue
		}
		if err = st.Validate(); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		candidate = snap
		candidate.Data = data
	}
	if !placed {
		s.movement.release(farmID, e)
		t.Fatal("no real fence on movement path")
	}
	// Candidate is not published before commit.
	if e.actor.rev != 0 {
		s.movement.release(farmID, e)
		t.Fatal("premature revision")
	}
	rec, err := repo.Apply(ctx, owner, farmID, "qa-placement", 0, [32]byte{1}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		return candidate, []byte(`{"placed":true}`), nil
	})
	if err != nil {
		s.movement.release(farmID, e)
		t.Fatal(err)
	}
	e.publish(candidate, rec.Revision)
	s.movement.release(farmID, e)
	_, oracle := stateAt(t, repo, owner, farmID)
	blocked := false
	for i := 0; i < 20; i++ {
		prior := oracle.Player
		oracle.Move(0, -MovementStepPixels)
		q := move(t, s, l, uint64(i+1), protocol.DirectionUp, 1)
		if q.Y != oracle.Player.Y || q.X != oracle.Player.X || q.Revision != 1 {
			t.Fatal("cached geometry not refreshed", q, oracle.Player)
		}
		if oracle.Player == prior {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatal("actor crossed new fence")
	}
}
func TestMovementConcurrentTickInputAndExactLogout(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testService(t)
	l, _ := openTest(t, s, owner, farmID, "session-a")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for n := 0; n < 25; n++ {
				_ = s.MoveInput(l, uint64(i*25+n+1), protocol.DirectionLeft)
				s.TickMovement()
				_ = s.TouchMovement(l)
			}
		}(i)
	}
	wg.Wait()
	if p := getPose(t, s, l); p.AckSeq != 200 {
		t.Fatal("max sequence lost", p)
	}
	if err := s.CancelMovementSession(ctx, owner, farmID, "session-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("logout failed", err)
	}
	for i := 0; i < MaxMovementFarms; i++ {
		key := fmt.Sprintf("bounded-%d", i)
		s.movement.entries[key] = &movementEntry{keep: true}
	}
	if _, err := s.movement.acquire("one-too-many", true, false); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("unbounded actor map", err)
	}
}

type ambiguousMovementRepo struct {
	*fakeRepo
	once sync.Once
}

func (b *ambiguousMovementRepo) Apply(ctx context.Context, who, id, req string, rev int64, hash [32]byte, fn storage.Mutator) (storage.Receipt, error) {
	rec, err := b.fakeRepo.Apply(ctx, who, id, req, rev, hash, fn)
	if err == nil && req == "ambiguous" {
		lost := false
		b.once.Do(func() { lost = true })
		if lost {
			return storage.Receipt{}, storage.ErrUnavailable
		}
	}
	return rec, err
}
func TestMovementAmbiguousCommitFreezesStaleGeometry(t *testing.T) {
	ctx := context.Background()
	_, repo, clock := testService(t)
	s, err := New(&ambiguousMovementRepo{fakeRepo: repo}, clock)
	if err != nil {
		t.Fatal(err)
	}
	l, _ := openTest(t, s, owner, farmID, "session-a")
	before := move(t, s, l, 1, protocol.DirectionRight, 1)
	if _, err = s.CommandForSession(ctx, owner, farmID, "session-a", "ambiguous", 0, sow()); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("lost commit", err)
	}
	snap, st := stateAt(t, repo, owner, farmID)
	if snap.Revision != 1 || st.Player.X != before.X {
		t.Fatal("test did not durably commit")
	}
	if err = s.MoveInput(l, 2, protocol.DirectionLeft); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("ambiguous geometry accepted movement", err)
	}
	for range 4 {
		s.TickMovement()
	}
	pose := getPose(t, s, l)
	if pose.X != before.X || pose.Moving || pose.Revision != 0 {
		t.Fatal("unknown commit published/moved", pose)
	}
	rec, err := s.CommandForSession(ctx, owner, farmID, "session-a", "ambiguous", 0, sow())
	if err != nil || !rec.Replayed || rec.Revision != 1 {
		t.Fatal("receipt recovery", err)
	}
	if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("outdated lease survived replay")
	}
	_, restored := openTest(t, s, owner, farmID, "session-a")
	if restored.X != before.X || restored.Revision != 1 || repo.commits != 1 {
		t.Fatal("reopen lost/multiplied commit")
	}
}

func TestMovementAccountReceiptReplaysAcrossLeaseHandoff(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	a, _ := openTest(t, s, owner, farmID, "session-a")
	move(t, s, a, 1, protocol.DirectionRight, 1)
	rec, err := s.CommandForSession(ctx, owner, farmID, "session-a", "handoff-sow", 0, sow())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := openTest(t, s, owner, farmID, "session-b")
	before := move(t, s, b, 1, protocol.DirectionLeft, 1)
	snap, _ := stateAt(t, repo, owner, farmID)
	commits := repo.commits
	// A remains authenticated but no longer owns the movement lease.
	for _, session := range []string{"session-a", "session-b", "session-c", ""} {
		dup, err := s.CommandForSession(ctx, owner, farmID, session, "handoff-sow", 0, sow())
		if err != nil || !dup.Replayed || !bytes.Equal(dup.Response, rec.Response) || dup.Revision != rec.Revision {
			t.Fatal("account receipt did not replay", session, err)
		}
	}
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "handoff-sow", 0, water()); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("changed request replayed", err)
	}
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "new-water", snap.Revision, water()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("old session consumed current pose", err)
	}
	if _, err := s.CommandForSession(ctx, stranger, farmID, "session-a", "handoff-sow", 0, sow()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("foreign owner replayed", err)
	}
	after, _ := stateAt(t, repo, owner, farmID)
	if getPose(t, s, b) != before || after.Revision != snap.Revision || !bytes.Equal(after.Data, snap.Data) || repo.commits != commits {
		t.Fatal("replay or rejected command modified state")
	}
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-b", "new-water", snap.Revision, water()); err != nil {
		t.Fatal("current session could not mutate", err)
	}
}

// Failure injection is scoped to the follow-up stale-revision read; Apply
// still returns the repository's normal stale revision result.
type staleReadFailureRepo struct {
	storage.FarmRepository
	fail      bool
	attempted int
}

func (r *staleReadFailureRepo) GetFarm(ctx context.Context, who, id string) (storage.Snapshot, error) {
	if r.fail {
		r.attempted++
		return storage.Snapshot{}, storage.ErrUnavailable
	}
	return r.FarmRepository.GetFarm(ctx, who, id)
}
func TestMovementAlternateStaleRequestCannotSuspendActiveSession(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	wrapped := &staleReadFailureRepo{FarmRepository: repo}
	s.repo = wrapped
	active, _ := openTest(t, s, owner, farmID, "session-b")
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-b", "committed-sow", 0, sow()); err != nil {
		t.Fatal(err)
	}
	before := getPose(t, s, active)
	wrapped.fail = true
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-a", "alternate-new-stale", 0, water()); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("expected stale request", err)
	}
	if wrapped.attempted != 0 {
		t.Fatal("alternate session performed live reconciliation")
	}
	if getPose(t, s, active) != before {
		t.Fatal("alternate session changed active pose")
	}
	if err := s.MoveInput(active, 1, protocol.DirectionRight); err != nil {
		t.Fatal("alternate stale request suspended active", err)
	}
	s.TickMovement()
	if getPose(t, s, active).X <= before.X {
		t.Fatal("active session could no longer move")
	}
	// Preserve the fail-closed reconciliation behavior for a genuinely stale
	// request from the current movement session.
	if _, err := s.CommandForSession(ctx, owner, farmID, "session-b", "current-new-stale", 0, water()); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("expected current stale request", err)
	}
	if wrapped.attempted != 1 {
		t.Fatal("current session did not reconcile")
	}
	if err := s.MoveInput(active, 2, protocol.DirectionLeft); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("uncertain current geometry remained active", err)
	}
}

func TestFarmRestartGenerationAndEntropyFailClosed(t *testing.T) {
	_, repo, clock := testService(t)
	for _, entropy := range [][]byte{nil, {1, 2}, make([]byte, 8)} {
		if s, err := newWithGeneration(repo, clock, bytes.NewReader(entropy)); s != nil || !errors.Is(err, storage.ErrUnavailable) {
			t.Fatal("invalid entropy created movement service", err)
		}
	}
	a, err := newWithGeneration(repo, clock, bytes.NewReader([]byte("abcdefgh")))
	if err != nil {
		t.Fatal(err)
	}
	b, err := newWithGeneration(repo, clock, bytes.NewReader([]byte("ijklmnop")))
	if err != nil {
		t.Fatal(err)
	}
	old, p := openTest(t, a, owner, farmID, "same-durable-session")
	live, q := openTest(t, b, owner, farmID, "same-durable-session")
	if old.generation == live.generation || p.Revision != q.Revision || p.X != q.X || p.Y != q.Y {
		t.Fatal("restart lease alias")
	}
	if _, err = b.MovementPose(old); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("old generation admitted", err)
	}
}
