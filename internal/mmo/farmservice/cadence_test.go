package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

// Test-only repository mirrors #80 ordering, with atomic recovery on
// successful commits. Real Postgres witnesses separately exercise SQL.
type cadenceFakeRepo struct {
	*fakeRepo
	cooldownMu sync.Mutex
	deadlines  map[string]time.Time
	gateCalls  int
	lost       bool
}

func (f *cadenceFakeRepo) ApplyWithCooldown(ctx context.Context, who, id, req string, rev int64, hash [32]byte, p storage.CooldownPolicy, mutate storage.Mutator) (storage.Receipt, error) {
	if p.Now == nil || p.Recovery <= 0 || p.Recovery > storage.MaxActionRecovery {
		return storage.Receipt{}, storage.ErrInvalid
	}
	f.cooldownMu.Lock()
	defer f.cooldownMu.Unlock()
	var nextAt time.Time
	rec, err := f.fakeRepo.Apply(ctx, who, id, req, rev, hash, func(s storage.Snapshot) (storage.Snapshot, []byte, error) {
		f.gateCalls++
		gate := p.Now().UTC()
		if gate.Before(s.LastSimulatedAt) {
			return storage.Snapshot{}, nil, storage.ErrClockBackwards
		}
		if due := f.deadlines[id]; gate.Before(due) {
			return storage.Snapshot{}, nil, &storage.ActionCooldownError{RetryAt: due}
		}
		next, response, err := mutate(s)
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		observed := p.Now().UTC()
		if observed.Before(gate) || observed.Before(next.LastSimulatedAt) {
			return storage.Snapshot{}, nil, storage.ErrClockBackwards
		}
		nextAt = observed.Add(p.Recovery)
		return next, response, nil
	})
	if err == nil && !rec.Replayed {
		f.deadlines[id] = nextAt
		if f.lost {
			f.lost = false
			return storage.Receipt{}, storage.ErrUnavailable
		}
	}
	return rec, err
}
func (f *cadenceFakeRepo) NextActionNotBefore(ctx context.Context, who, id string) (time.Time, error) {
	if _, err := f.GetFarm(ctx, who, id); err != nil {
		return time.Time{}, err
	}
	f.cooldownMu.Lock()
	defer f.cooldownMu.Unlock()
	return f.deadlines[id], nil
}
func testCadence(t *testing.T, gate ImpactGate) (*Service, *cadenceFakeRepo, *realtime.FakeClock) {
	t.Helper()
	_, repo, clock := testService(t)
	f := &cadenceFakeRepo{fakeRepo: repo, deadlines: map[string]time.Time{}}
	if gate == nil {
		gate = func(ctx context.Context, owner, farm, session string, run func() error) error { return run() }
	}
	s, err := NewWithCadence(f, clock, CadenceOptions{MonotonicNow: clock.Now, ImpactGate: gate})
	if err != nil {
		t.Fatal(err)
	}
	return s, f, clock
}
func toolReq(n int, rev int64, kind, payload string) protocol.ToolActionRequest {
	return protocol.ToolActionRequest{RequestID: fmt.Sprintf("00000000-0000-4000-8000-%012d", n), ExpectedRevision: rev, Type: protocol.CommandType(kind), Payload: json.RawMessage(payload)}
}
func armTest(t *testing.T, s *Service, l MovementLease, req protocol.ToolActionRequest) *protocol.FarmActionAck {
	t.Helper()
	out, err := s.ArmAction(context.Background(), l.owner, l.farm, l.session, l, req)
	if err != nil || out.Ack == nil || out.Receipt != nil || out.Ack.Phase != protocol.ActionArmed {
		t.Fatal("arm", out, err)
	}
	return out.Ack
}
func releaseTest(t *testing.T, s *Service, l MovementLease, req protocol.ToolActionRequest) *protocol.FarmActionAck {
	t.Helper()
	out, err := s.ReleaseAction(context.Background(), l.owner, l.farm, l.session, l, req)
	if err != nil || out.Ack == nil || out.Receipt != nil || out.Ack.Phase != protocol.ActionScheduled {
		t.Fatal("release", out, err)
	}
	return out.Ack
}
func TestToolCadenceTimingReplayAndNoDirectBypass(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testCadence(t, nil)
	l, p := openTest(t, s, owner, farmID, "a")
	req := toolReq(1, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	if _, err := s.CommandForSession(ctx, owner, farmID, "a", "legacy-direct", 0, sow()); !errors.Is(err, ErrCadenceRequired) {
		t.Fatal("direct M2 bypass", err)
	}
	if _, err := s.Command(ctx, owner, farmID, "legacy-no-session", 0, sow()); !errors.Is(err, ErrCadenceRequired) {
		t.Fatal("legacy M2 bypass", err)
	}
	ack := armTest(t, s, l, req)
	clock.Advance(100 * time.Millisecond)
	duplicate := armTest(t, s, l, req)
	if !duplicate.ExpiresAt.Equal(*ack.ExpiresAt) {
		t.Fatal("arm reset hold")
	}
	other := toolReq(2, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	if _, err := s.ArmAction(ctx, owner, farmID, "a", l, other); !errors.Is(err, ErrActionBusy) {
		t.Fatal("parallel action", err)
	}
	scheduled := releaseTest(t, s, l, req)
	clock.Advance(10 * time.Millisecond)
	rel := releaseTest(t, s, l, req)
	if !rel.ImpactAt.Equal(*scheduled.ImpactAt) {
		t.Fatal("release reset deadline")
	}
	intent, _ := domain.PrepareToolIntent(req)
	clock.Advance(intent.ImpactDelay() - 10*time.Millisecond - time.Nanosecond)
	for range 8 {
		s.TickMovement()
	}
	if len(s.RunDueActions(ctx, 1)) != 0 || repo.commits != 0 {
		t.Fatal("early commit")
	}
	// Timer based on trusted elapsed time, not client packet or tick count.
	clock.Advance(time.Nanosecond)
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
		t.Fatal("impact failed", done)
	}
	receipt := done[0].Receipt
	snap, st := stateAt(t, repo, owner, farmID)
	if snap.Revision != 1 || !st.Fields[r.At(59, 94).ID()].Planted || repo.commits != 1 || getPose(t, s, l).X != p.X {
		t.Fatal("impact not atomic")
	}
	due, _ := repo.NextActionNotBefore(ctx, owner, farmID)
	if !due.Equal(clock.Now().Add(intent.Recovery())) {
		t.Fatal("recovery mismatch", due)
	}
	// Old authenticated session can replay after handoff; no clock or
	// cooldown consumption and no successor pose mutation.
	b, _ := openTest(t, s, owner, farmID, "b")
	before := getPose(t, s, b)
	gates := repo.gateCalls
	for _, session := range []string{"a", "b", "other"} {
		out, err := s.StatusAction(ctx, owner, farmID, session, MovementLease{}, req)
		if err != nil || out.Receipt == nil || !out.Receipt.Replayed || !bytes.Equal(out.Receipt.Response, receipt.Response) {
			t.Fatal("replay", err)
		}
	}
	if repo.gateCalls != gates || repo.commits != 1 || getPose(t, s, b) != before {
		t.Fatal("replay consumed recovery/pose")
	}
	changed := req
	changed.Payload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
	if _, err := s.StatusAction(ctx, owner, farmID, "b", b, changed); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("changed intent", err)
	}
	if _, err := s.StatusAction(ctx, stranger, farmID, "x", MovementLease{}, req); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("foreign replay", err)
	}
	next := toolReq(3, 1, "water", `{"row":59,"col":94}`)
	if _, err := s.ArmAction(ctx, owner, farmID, "b", b, next); !errors.Is(err, storage.ErrActionCooldown) {
		t.Fatal("cooldown bypass", err)
	}
	move(t, s, b, 1, protocol.DirectionRight, 1)
	if getPose(t, s, b).X != before.X {
		t.Fatal("moved during recovery")
	}
	clock.Advance(intent.Recovery() - time.Nanosecond)
	if _, err := s.ArmAction(ctx, owner, farmID, "b", b, next); !errors.Is(err, storage.ErrActionCooldown) {
		t.Fatal("early next action", err)
	}
	clock.Advance(time.Nanosecond)
	armTest(t, s, b, next)
}
func TestToolCadenceCancelExpiryAuthGateAndUnknownCommit(t *testing.T) {
	ctx := context.Background()
	var denied bool
	gate := func(ctx context.Context, owner, farm, session string, run func() error) error {
		if denied {
			return storage.ErrUnauthenticated
		}
		return run()
	}
	s, repo, clock := testCadence(t, gate)
	l, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(11, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	move(t, s, l, 1, protocol.DirectionRight, 1)
	out, err := s.StatusAction(ctx, owner, farmID, "a", l, req)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("movement didn't cancel", out, err)
	}
	if rel, err := s.ReleaseAction(ctx, owner, farmID, "a", l, req); err != nil || rel.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("cancelled revived", rel, err)
	}
	req = toolReq(12, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	clock.Advance(MaxToolArmTime)
	if out, err = s.ReleaseAction(ctx, owner, farmID, "a", l, req); err != nil || out.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("expired revived", out, err)
	}
	req = toolReq(13, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	releaseTest(t, s, l, req)
	i, _ := domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	denied = true
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnauthenticated) || repo.commits != 0 {
		t.Fatal("revoked auth committed", done)
	}
	denied = false
	if out, err = s.StatusAction(ctx, owner, farmID, "a", l, req); err != nil || out.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("denied pending not cancelled", out, err)
	}
	req = toolReq(14, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	releaseTest(t, s, l, req)
	clock.Advance(i.ImpactDelay())
	repo.lost = true
	done = s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnavailable) || repo.commits != 1 {
		t.Fatal("ambiguous witness", done)
	}
	if err = s.MoveInput(l, 2, protocol.DirectionLeft); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("stale after lost ack", err)
	}
	out, err = s.StatusAction(ctx, owner, farmID, "a", l, req)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || repo.commits != 1 {
		t.Fatal("lost result recovery", out, err)
	}
}
func TestToolCadenceRollbackHandoffAndClock(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testCadence(t, nil)
	a, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(21, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, a, req)
	b, _ := openTest(t, s, owner, farmID, "b")
	out, err := s.StatusAction(ctx, owner, farmID, "b", b, req)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionNotPending {
		t.Fatal("handoff pending", out, err)
	}
	if len(s.RunDueActions(ctx, 1)) != 0 {
		t.Fatal("handoff executed")
	}
	req = toolReq(22, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, b, req)
	releaseTest(t, s, b, req)
	i, _ := domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	repo.failCommit = true
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnavailable) || repo.commits != 0 {
		t.Fatal("rollback", done)
	}
	due, _ := repo.NextActionNotBefore(ctx, owner, farmID)
	if !due.IsZero() {
		t.Fatal("rollback consumed cooldown")
	}
	repo.failCommit = false
	// A verified read and new lease recover the suspended actor.
	c, _ := openTest(t, s, owner, farmID, "c")
	req = toolReq(23, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, c, req)
	clock.Advance(-time.Nanosecond)
	if _, err = s.ReleaseAction(ctx, owner, farmID, "c", c, req); !errors.Is(err, storage.ErrClockBackwards) {
		t.Fatal("backward monotonic clock", err)
	}
	if repo.commits != 0 {
		t.Fatal("clock rollback committed")
	}
}

func TestToolCadenceWorkerGateDoesNotInvertLocksOrCommitAfterCancel(t *testing.T) {
	ctx := context.Background()
	entered, unblock := make(chan struct{}), make(chan struct{})
	s, repo, clock := testCadence(t, func(_ context.Context, who, id, session string, run func() error) error {
		close(entered)
		<-unblock
		return run()
	})
	l, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(31, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	releaseTest(t, s, l, req)
	i, _ := domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	done := make(chan []ActionCompletion, 1)
	go func() { done <- s.RunDueActions(ctx, 1) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("gate not entered")
	}
	// Worker must not hold the farm lock while waiting for account auth.
	status := make(chan ActionOutcome, 1)
	go func() { out, _ := s.StatusAction(ctx, owner, farmID, "a", l, req); status <- out }()
	select {
	case out := <-status:
		if out.Ack == nil || out.Ack.Phase != protocol.ActionScheduled {
			t.Fatal("in-flight reported terminal", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("farm lock held across account gate")
	}
	if err := s.CancelMovementSession(ctx, owner, farmID, "a"); err != nil {
		t.Fatal(err)
	}
	out, err := s.StatusAction(ctx, owner, farmID, "a", MovementLease{}, req)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionNotPending {
		t.Fatal("cancelled lookup", out, err)
	}
	close(unblock)
	select {
	case result := <-done:
		if len(result) != 0 || repo.commits != 0 {
			t.Fatal("stale worker committed", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker deadlocked")
	}
}

func TestToolCadenceChargeMeasuredAtReleaseNotWorkerDelay(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testCadence(t, nil)
	snap, st := stateAt(t, repo, owner, farmID)
	st.Level = 4
	st.Can = 100
	for id, plot := range st.Fields {
		plot.Moist = 0
		st.Fields[id] = plot
	}
	if err := st.Validate(); err != nil {
		t.Fatal(err)
	}
	var err error
	snap.Data, err = json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	repo.farms[farmID] = snap
	lease, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(41, 0, "water", `{"row":59,"col":94}`)
	armTest(t, s, lease, req)
	clock.Advance(399 * time.Millisecond)
	releaseTest(t, s, lease, req)
	// Worker delayed well beyond full charge. The release timestamp pins
	// the held duration so late SQL/dispatch cannot increase the footprint.
	clock.Advance(2 * time.Second)
	result := s.RunDueActions(ctx, 1)
	if len(result) != 1 || result[0].Err != nil {
		t.Fatal("late worker", result)
	}
	var envelope CommandResponse
	var body domain.Result
	if err = json.Unmarshal(result[0].Receipt.Response, &envelope); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(envelope.Result, &body); err != nil || body.Affected != 1 {
		t.Fatal("late dispatch inflated charge", body, err)
	}
	_, after := stateAt(t, repo, owner, farmID)
	if after.Can != 99 {
		t.Fatal("single water consumed wrong tank", after.Can)
	}
	due, _ := repo.NextActionNotBefore(ctx, owner, farmID)
	if !due.After(clock.Now()) {
		t.Fatal("late impact skipped recovery")
	}
	clock.Advance(due.Sub(clock.Now()))
	next := toolReq(42, 1, "water", `{"row":59,"col":94}`)
	armTest(t, s, lease, next)
	clock.Advance(1600 * time.Millisecond)
	releaseTest(t, s, lease, next)
	intent, _ := domain.PrepareToolIntent(next)
	clock.Advance(intent.ImpactDelay())
	result = s.RunDueActions(ctx, 1)
	if len(result) != 1 || result[0].Err != nil {
		t.Fatal("charged worker", result)
	}
	if err = json.Unmarshal(result[0].Receipt.Response, &envelope); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(envelope.Result, &body); err != nil || body.Affected <= 1 {
		t.Fatal("full server charge not applied", body, err)
	}
	_, final := stateAt(t, repo, owner, farmID)
	if final.Can != 99-body.Affected {
		t.Fatal("charged water inventory", final.Can, body)
	}
}

func TestToolCadenceLateArmCancellationAndBoundedLease(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testCadence(t, nil)
	l, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(500, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	assertPhase := func(out ActionOutcome, err error, phase protocol.ActionPhase, generation uint64) {
		t.Helper()
		if err != nil || out.Receipt != nil || out.Ack == nil || out.Ack.Phase != phase || out.Ack.Generation != generation {
			t.Fatalf("expected %s/%d, got %+v %v", phase, generation, out.Ack, err)
		}
	}
	out, err := s.StatusAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionNotPending, 0)
	out, err = s.CancelAction(ctx, owner, farmID, "a", MovementLease{}, req)
	assertPhase(out, err, protocol.ActionNotPending, 0)
	out, err = s.CancelAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	changed := req
	changed.Payload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
	if _, err = s.CancelAction(ctx, owner, farmID, "a", l, changed); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("changed tombstone", err)
	}
	// Verify exact tombstones survive beyond the former 32-entry eviction.
	for i := 1; i < MaxToolTombstones-1; i++ {
		q := toolReq(500+i, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
		out, err = s.CancelAction(ctx, owner, farmID, "a", l, q)
		assertPhase(out, err, protocol.ActionCancelled, l.generation)
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	out, err = s.ReleaseAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	reserved := toolReq(900, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, reserved)
	overflow := toolReq(901, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	if _, err = s.CancelAction(ctx, owner, farmID, "a", l, overflow); !errors.Is(err, ErrActionLeaseExhausted) {
		t.Fatal("absent cancel consumed pending retirement slot", err)
	}
	out, err = s.CancelAction(ctx, owner, farmID, "a", l, reserved)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	if _, err = s.ArmAction(ctx, owner, farmID, "a", l, overflow); !errors.Is(err, ErrActionLeaseExhausted) {
		t.Fatal("full history allowed new arm", err)
	}
	out, err = s.CancelAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionCancelled, l.generation)
	if repo.commits != 0 || len(s.RunDueActions(ctx, 64)) != 0 {
		t.Fatal("cancelled UUID mutated farm")
	}
	// Reconnect on same session. Old header must be mapped to its old (or
	// zero) lease by transport; never attach the new opaque lease to it.
	next, _ := openTest(t, s, owner, farmID, "a")
	if next.generation == l.generation {
		t.Fatal("reused generation")
	}
	if _, err = s.ArmAction(ctx, owner, farmID, "a", l, req); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("delayed old-generation arm accepted", err)
	}
	out, err = s.ReleaseAction(ctx, owner, farmID, "a", l, req)
	assertPhase(out, err, protocol.ActionNotPending, 0)
	out, err = s.CancelAction(ctx, owner, farmID, "a", l, overflow)
	assertPhase(out, err, protocol.ActionNotPending, 0)
	armTest(t, s, next, overflow)
	if _, err = s.ReleaseAction(ctx, owner, farmID, "a", l, overflow); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("old generation released successor pending", err)
	}
	releaseTest(t, s, next, overflow)
	i, _ := domain.PrepareToolIntent(overflow)
	clock.Advance(i.ImpactDelay())
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil || repo.commits != 1 {
		t.Fatal("new generation unavailable", done)
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, overflow)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || !bytes.Equal(out.Receipt.Response, done[0].Receipt.Response) {
		t.Fatal("old-generation durable replay failed", err)
	}
	// A newly constructed process chooses a fresh unpredictable generation
	// range instead of restarting a deterministic 1.. counter.
	restarted, err := NewWithCadence(repo, clock, CadenceOptions{MonotonicNow: clock.Now, ImpactGate: func(_ context.Context, _, _, _ string, run func() error) error { return run() }})
	if err != nil {
		t.Fatal(err)
	}
	afterRestart, _ := openTest(t, restarted, owner, farmID, "a")
	if afterRestart.generation == l.generation || afterRestart.generation == next.generation {
		t.Fatal("process restart reused lease generation")
	}
}
