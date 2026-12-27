package fishingservice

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
	r "cozyfarm.local/golang/internal/world/river"
)

var identity = Identity{"10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002", "10000000-0000-4000-8000-000000000003"}

func req(n int) string { return fmt.Sprintf("10000000-0000-4000-8000-%012d", n) }

type receiptRecord struct {
	hash    [32]byte
	receipt storage.Receipt
}
type repo struct {
	mu                 sync.Mutex
	snap               storage.Snapshot
	receipts           map[string]receiptRecord
	applies, mutations int
	fail, ambiguous    bool
}

func (r *repo) GetFarm(_ context.Context, owner, farm string) (storage.Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner != r.snap.OwnerID || farm != r.snap.FarmID {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	s := r.snap
	s.Data = bytes.Clone(s.Data)
	return s, nil
}
func (r *repo) FarmByOwner(ctx context.Context, owner string) (storage.Snapshot, error) {
	return r.GetFarm(ctx, owner, r.snap.FarmID)
}
func (r *repo) Apply(ctx context.Context, owner, farm, id string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applies++
	if owner != r.snap.OwnerID || farm != r.snap.FarmID {
		return storage.Receipt{}, storage.ErrForbidden
	}
	if prior, ok := r.receipts[id]; ok {
		if prior.hash != hash || prior.receipt.BaseRevision != rev {
			return storage.Receipt{}, storage.ErrRequestConflict
		}
		v := prior.receipt
		v.Response = bytes.Clone(v.Response)
		v.Replayed = true
		return v, nil
	}
	if r.snap.Revision != rev {
		return storage.Receipt{}, storage.ErrStaleRevision
	}
	before := r.snap
	before.Data = bytes.Clone(before.Data)
	r.mutations++
	next, reply, e := mutate(before)
	if e != nil {
		return storage.Receipt{}, e
	}
	if e = ctx.Err(); e != nil {
		return storage.Receipt{}, e
	}
	if r.fail {
		return storage.Receipt{}, storage.ErrUnavailable
	}
	if next.OwnerID != owner || next.FarmID != farm || next.Revision != rev || next.LastSimulatedAt.Before(before.LastSimulatedAt) {
		return storage.Receipt{}, storage.ErrInvalid
	}
	next.Revision++
	next.Data = bytes.Clone(next.Data)
	r.snap = next
	result := storage.Receipt{RequestID: id, BaseRevision: rev, Revision: rev + 1, Response: bytes.Clone(reply)}
	r.receipts[id] = receiptRecord{hash, result}
	if r.ambiguous {
		return storage.Receipt{}, storage.ErrUnavailable
	}
	result.Response = bytes.Clone(result.Response)
	return result, nil
}

type mockClock struct{ now time.Time }

func (c *mockClock) Now() time.Time { return c.now }

type witness struct {
	c                                  *Controller
	repo                               *repo
	clock                              *mockClock
	mu                                 sync.Mutex
	auth                               Authority
	allowed                            bool
	beforeLand                         func() error
	published, invalidated, admissions int
}

func setup(t *testing.T) *witness {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	f, e := domain.NewFarm(ctx, now)
	if e != nil {
		t.Fatal(e)
	}
	s, e := domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	s.Player = r.FarmTownGate().Center()
	s.Player.X++
	f.Data, e = json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	w := &witness{repo: &repo{snap: storage.Snapshot{FarmID: identity.Farm, OwnerID: identity.Owner, SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}, receipts: make(map[string]receiptRecord)}, clock: &mockClock{now}, auth: Authority{Town: true, Generation: 22, Position: r.At(32, 119).Center(), Facing: protocol.DirectionUp}, allowed: true}
	w.c, e = New(w.repo, w.clock, func(_ context.Context, id Identity, run func(Admission) error) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		return run(Admission{Admit: func() (Authority, error) {
			w.admissions++
			if !w.allowed || id != identity {
				return Authority{}, storage.ErrForbidden
			}
			return w.auth, nil
		}, Publish: func(s storage.Snapshot) {
			w.published++
			w.auth.Revision = s.Revision
			if !bytes.Equal(s.Data, w.repo.snap.Data) {
				t.Error("published wrong bytes")
			}
		}, Invalidate: func() { w.invalidated++ }, BeforeLand: func() error {
			if w.beforeLand != nil {
				return w.beforeLand()
			}
			return nil
		}})
	})
	if e != nil {
		t.Fatal(e)
	}
	return w
}
func (w *witness) state(t *testing.T) *r.State {
	t.Helper()
	s, e := domain.Decode(from(w.repo.snap))
	if e != nil {
		t.Fatal(e)
	}
	if s.InTown() || s.InInterior() {
		t.Fatal("durable transient pose")
	}
	return s
}
func (w *witness) intro(t *testing.T) {
	t.Helper()
	v, e := w.c.Action(context.Background(), identity, req(1), 0, domain.FishingIntent{Action: domain.FishingIntroduce, Confirm: true})
	if e != nil || v.Revision != 1 || w.state(t).Fishing.Seed == 0 {
		t.Fatal(v, e)
	}
}
func (w *witness) start(t *testing.T, n int, rev int64) Handle {
	t.Helper()
	v, e := w.c.Start(context.Background(), identity, req(n), rev, r.FishingEasy)
	if e != nil || v.Handle.Generation == 0 || v.Receipt.Revision != rev+1 {
		t.Fatal(v, e)
	}
	return v.Handle
}
func (w *witness) bite(t *testing.T, h Handle) {
	t.Helper()
	ctx := context.Background()
	ok, e := w.c.Input(ctx, h, 1, false)
	if e != nil || !ok {
		t.Fatal(ok, e)
	}
	before := w.repo.applies
	for n := 0; n < 100; n++ {
		if _, e = w.c.Input(ctx, h, uint64(n+2), false); e != nil {
			t.Fatal(e)
		}
	}
	if w.repo.applies != before {
		t.Fatal("input SQL")
	}
	for n := 0; n < 800; n++ {
		w.clock.now = w.clock.now.Add(time.Second / 60)
		v, e := w.c.Tick(ctx, h)
		if e != nil || v.View == nil {
			t.Fatal(n, v, e)
		}
		if v.View.Pending != nil || v.Landed != nil || v.Receipt != nil || w.repo.applies != before {
			t.Fatal("premature result or SQL")
		}
		if v.View.Phase == r.FishingBite {
			ok, e = w.c.Input(ctx, h, 200, true)
			if e != nil || !ok {
				t.Fatal(ok, e)
			}
			return
		}
	}
	t.Fatal("no bite")
}
func TestControllerTownSerialReplayLandClaim(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	gate := w.state(t).Player
	w.intro(t)
	h := w.start(t, 2, 1)
	if w.state(t).Fishing.Progress.CastSerial != 1 {
		t.Fatal("serial")
	}
	a := w.admissions
	retry, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy)
	if e != nil || !retry.Receipt.Replayed || retry.Handle != h || w.admissions != a+1 {
		t.Fatal(retry, e)
	}
	other := identity
	other.Session = req(999)
	retry, e = w.c.Start(ctx, other, req(2), 1, r.FishingEasy)
	if e != nil || !retry.Receipt.Replayed || retry.Handle != (Handle{}) {
		t.Fatal("other session replay", retry, e)
	}
	w.allowed = true
	w.bite(t, h)
	w.clock.now = w.clock.now.Add(time.Second / 60)
	v, e := w.c.Tick(ctx, h)
	if e != nil || v.Landed == nil || v.Receipt == nil || v.Receipt.Revision != 3 || len(w.c.Active()) != 0 {
		t.Fatal(v, e)
	}
	s := w.state(t)
	if s.Player != gate || s.Fishing.Progress.Pending == nil || *s.Fishing.Progress.Pending != *v.Landed {
		t.Fatal("wrong committed landing")
	}
	item, _ := r.FishingItemForSpecies(v.Landed.Species)
	qty := s.BagQty(item)
	claim := domain.FishingIntent{Action: domain.FishingClaim, CastID: v.Landed.CastID}
	out, e := w.c.Action(ctx, identity, req(3), 3, claim)
	if e != nil || w.state(t).BagQty(item) != qty+1 {
		t.Fatal(out, e)
	}
	again, e := w.c.Action(ctx, identity, req(3), 3, claim)
	if e != nil || !again.Replayed || !bytes.Equal(out.Response, again.Response) || w.state(t).BagQty(item) != qty+1 {
		t.Fatal(again, e)
	}
	if _, e = w.c.Action(ctx, identity, req(4), 4, claim); !errors.Is(e, domain.ErrInvalidAction) {
		t.Fatal(e)
	}
	if _, e = w.c.Action(ctx, identity, landPrefix+req(2), 2, claim); !errors.Is(e, storage.ErrInvalid) {
		t.Fatal("internal namespace", e)
	}
}
func TestControllerRollbackAndAmbiguousCommit(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	before := bytes.Clone(w.repo.snap.Data)
	w.repo.fail = true
	if _, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy); !errors.Is(e, storage.ErrUnavailable) || len(w.c.Active()) != 0 || !bytes.Equal(before, w.repo.snap.Data) || w.invalidated != 1 {
		t.Fatal(e)
	}
	w.repo.fail = false
	w.repo.ambiguous = true
	if _, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy); !errors.Is(e, storage.ErrUnavailable) || len(w.c.Active()) != 0 || w.state(t).Fishing.Progress.CastSerial != 1 {
		t.Fatal(e)
	}
	w.repo.ambiguous = false
	w.auth.Revision = 2
	v, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy)
	if e != nil || !v.Receipt.Replayed || v.Handle != (Handle{}) {
		t.Fatal(v, e)
	}
	h := w.start(t, 3, 2)
	w.bite(t, h)
	w.repo.fail = true
	before = bytes.Clone(w.repo.snap.Data)
	step, e := w.c.Tick(ctx, h)
	if !errors.Is(e, storage.ErrUnavailable) || step.Landed != nil || len(w.c.Active()) != 0 || !bytes.Equal(before, w.repo.snap.Data) {
		t.Fatal(step, e)
	}
	w.repo.fail = false
	h = w.start(t, 4, 3)
	w.bite(t, h)
	w.repo.ambiguous = true
	step, e = w.c.Tick(ctx, h)
	if !errors.Is(e, storage.ErrUnavailable) || step.Landed != nil || len(w.c.Active()) != 0 || w.state(t).Fishing.Progress.Pending == nil {
		t.Fatal(step, e)
	}
}
func TestControllerCancelMovementClockExpiryAndCAS(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	h := w.start(t, 2, 1)
	w.auth.Position.X++
	if _, e := w.c.Tick(ctx, h); !errors.Is(e, domain.ErrFishingLease) || len(w.c.Active()) != 0 {
		t.Fatal(e)
	}
	w.auth.Position.X--
	h = w.start(t, 3, 2)
	w.clock.now = w.clock.now.Add(-time.Second)
	if _, e := w.c.Tick(ctx, h); !errors.Is(e, domain.ErrFishingLease) || len(w.c.Active()) != 0 {
		t.Fatal(e)
	}
	w.clock.now = w.clock.now.Add(time.Second)
	h = w.start(t, 4, 3)
	w.allowed = false
	if _, e := w.c.Tick(ctx, h); !errors.Is(e, domain.ErrFishingLease) || len(w.c.Active()) != 0 {
		t.Fatal(e)
	}
	w.allowed = true
	h = w.start(t, 5, 4)
	w.clock.now = w.clock.now.Add(MaxAttempt)
	if _, e := w.c.Tick(ctx, h); !errors.Is(e, domain.ErrFishingLease) || len(w.c.Active()) != 0 {
		t.Fatal(e)
	}
	h = w.start(t, 6, 5)
	w.mu.Lock()
	old := identity
	old.Session = req(999)
	if w.c.CancelHeld(Handle{Identity: old, Generation: h.Generation, StartRequestID: h.StartRequestID}) || !w.c.CancelFarmHeld(identity.Owner, identity.Farm) {
		t.Fatal("wrong cancel scope")
	}
	w.mu.Unlock()
	h = w.start(t, 7, 6)
	w.bite(t, h)
	w.repo.snap.Revision++ // independent conflicting storage commit; no caller gate integration
	step, e := w.c.Tick(ctx, h)
	if !errors.Is(e, storage.ErrStaleRevision) || step.Landed != nil || len(w.c.Active()) != 0 || w.state(t).Fishing.Progress.Pending != nil {
		t.Fatal(step, e)
	}
}

func TestFarmStartUsesServerPoseAndRelease(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	// Emulate authenticated movement actor reaching the actual authored pier;
	// persisted gate checkpoint intentionally remains elsewhere until start CAS.
	w.auth.Town = false
	w.auth.Position = r.At(94, 145).Center()
	w.auth.Facing = protocol.DirectionDown
	raw := bytes.Clone(w.repo.snap.Data)
	if _, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy); !errors.Is(e, domain.ErrInvalidAction) || !bytes.Equal(raw, w.repo.snap.Data) {
		t.Fatal(e)
	}
	w.auth.Facing = protocol.DirectionUp
	h := w.start(t, 2, 1)
	if w.state(t).Player != w.auth.Position {
		t.Fatal("actual server pose not checkpointed")
	}
	w.bite(t, h)
	v, e := w.c.Tick(ctx, h)
	if e != nil || v.Landed == nil || v.Landed.Spot != r.FishingLakePier {
		t.Fatal(v, e)
	}
	s := w.state(t)
	item, _ := r.FishingItemForSpecies(v.Landed.Species)
	qty, coins := s.BagQty(item), s.Coins
	release := domain.FishingIntent{Action: domain.FishingRelease, CastID: v.Landed.CastID, Confirm: true}
	if _, e = w.c.Action(ctx, identity, req(3), 3, release); e != nil {
		t.Fatal(e)
	}
	s = w.state(t)
	if s.Fishing.Progress.Pending != nil || s.BagQty(item) != qty || s.Coins != coins {
		t.Fatal("release created reward")
	}
}
func TestConcurrentStartOneAtomicSerialAndBoundedRuntime(t *testing.T) {
	w := setup(t)
	w.intro(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var results [2]StartResult
	var errs [2]error
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i], errs[i] = w.c.Start(ctx, identity, req(2), 1, r.FishingEasy) }(i)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || results[0].Receipt.Replayed == results[1].Receipt.Replayed || results[0].Handle != results[1].Handle || w.state(t).Fishing.Progress.CastSerial != 1 {
		t.Fatal(results, errs)
	}
	if !bytes.Equal(results[0].Receipt.Response, results[1].Receipt.Response) {
		t.Fatal("recomputed receipt")
	}
	w.mu.Lock()
	w.c.CancelFarmHeld(identity.Owner, identity.Farm)
	w.mu.Unlock()
	for i := 0; i < MaxActive; i++ {
		id := identity
		id.Farm = req(i + 1000)
		if _, e := w.c.reserve(id, w.auth, req(2), 1, w.clock.now); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := w.c.reserve(identity, w.auth, req(2), 1, w.clock.now); !errors.Is(e, storage.ErrUnavailable) || len(w.c.Active()) != MaxActive {
		t.Fatal(e)
	}
	for _, h := range w.c.Active() {
		w.c.CancelHeld(h)
	}
	if len(w.c.Active()) != 0 {
		t.Fatal("registry did not retire")
	}
}

func TestRestartCannotReuseOldHandleWithSameSessionAndGeneration(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	old := w.start(t, 2, 1)
	oldController := w.c
	// Simulate process loss: same persistent repository and session, new
	// controller/empty registry resets its local generation counter.
	replacement, e := New(w.repo, w.clock, oldController.gate)
	if e != nil {
		t.Fatal(e)
	}
	w.c = replacement
	retry, e := w.c.Start(ctx, identity, req(2), 1, r.FishingEasy)
	if e != nil || !retry.Receipt.Replayed || retry.Handle != (Handle{}) {
		t.Fatal(retry, e)
	}
	current := w.start(t, 3, 2)
	if current.Generation != old.Generation || current.Identity != old.Identity || current.StartRequestID == old.StartRequestID {
		t.Fatal("restart fixture", old, current)
	}
	before := w.repo.applies
	if ok, e := w.c.Input(ctx, old, 900, true); ok || !errors.Is(e, domain.ErrFishingLease) {
		t.Fatal("stale input", ok, e)
	}
	if _, e = w.c.Tick(ctx, old); !errors.Is(e, domain.ErrFishingLease) {
		t.Fatal("stale tick", e)
	}
	if e = w.c.Cancel(ctx, old); !errors.Is(e, domain.ErrFishingLease) {
		t.Fatal("stale cancel", e)
	}
	w.mu.Lock()
	expired := w.c.ExpireDeniedHeld(old)
	w.mu.Unlock()
	if expired || len(w.c.Active()) != 1 || w.c.Active()[0] != current || w.repo.applies != before {
		t.Fatal("stale expiry or write")
	}
	// Stale seq900 must not swallow seq1 or advance simulation.
	if ok, e := w.c.Input(ctx, current, 1, false); !ok || e != nil {
		t.Fatal(ok, e)
	}
	v, e := w.c.Tick(ctx, current)
	if e != nil || v.View == nil || v.View.Tick != 1 {
		t.Fatal(v, e)
	}
	if e = w.c.Cancel(ctx, current); e != nil || len(w.c.Active()) != 0 {
		t.Fatal(e)
	}
	if w.state(t).Fishing.Progress.CastSerial != 2 {
		t.Fatal("serial replay/reroll")
	}
}
func TestLandingRejectsChangedExactStartAtSameRevision(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	h := w.start(t, 2, 1)
	w.bite(t, h)
	// Simulate a nonconforming repository writer changing bytes without CAS.
	// JSON whitespace preserves semantic validity but violates exact commit.
	w.repo.snap.Data = append(bytes.Clone(w.repo.snap.Data), ' ')
	raw := bytes.Clone(w.repo.snap.Data)
	step, e := w.c.Tick(ctx, h)
	if !errors.Is(e, storage.ErrStaleRevision) || step.Landed != nil || len(w.c.Active()) != 0 || !bytes.Equal(w.repo.snap.Data, raw) || w.state(t).Fishing.Progress.Pending != nil {
		t.Fatal(step, e)
	}
}

func TestLandingFinalAuthDeniedBeforeAnyStorageWrite(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	h := w.start(t, 2, 1)
	w.bite(t, h)
	n := w.repo.applies
	raw := bytes.Clone(w.repo.snap.Data)
	called := 0
	w.beforeLand = func() error { called++; return storage.ErrUnauthenticated }
	step, e := w.c.Tick(ctx, h)
	if !errors.Is(e, storage.ErrUnauthenticated) || called != 1 || w.repo.applies != n || step.Landed != nil || !bytes.Equal(raw, w.repo.snap.Data) || len(w.c.Active()) != 0 {
		t.Fatal(step, e, called)
	}
}
func TestCorruptReplayEnvelopeFailsClosed(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	w.intro(t)
	rec := w.repo.receipts[req(1)]
	rec.receipt.Response = []byte(`{"revision":1,"server_time":"2026-12-27T00:00:00Z","outcome":{"rod":true,"seed":42}}`)
	w.repo.receipts[req(1)] = rec
	v, e := w.c.Action(ctx, identity, req(1), 0, domain.FishingIntent{Action: domain.FishingIntroduce, Confirm: true})
	if !errors.Is(e, storage.ErrUnavailable) || len(v.Response) != 0 {
		t.Fatal("corrupt replay escaped", v, e)
	}
}
