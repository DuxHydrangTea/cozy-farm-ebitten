package farmservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

const owner = "00000000-0000-4000-8000-000000000101"
const farmID = "00000000-0000-4000-8000-000000000102"
const stranger = "00000000-0000-4000-8000-000000000201"
const strangerFarm = "00000000-0000-4000-8000-000000000202"

var start = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

type savedReceipt struct {
	hash    [32]byte
	receipt storage.Receipt
}

// The fake implements the documented storage contract for focused service
// tests only. Real Postgres tests are independent and required for M1.
type fakeRepo struct {
	mu         sync.Mutex
	farms      map[string]storage.Snapshot
	receipts   map[string]savedReceipt
	failCommit bool
	commits    int
}

func cloneSnapshot(s storage.Snapshot) storage.Snapshot { s.Data = bytes.Clone(s.Data); return s }
func cloneReceipt(s storage.Receipt) storage.Receipt    { s.Response = bytes.Clone(s.Response); return s }
func (f *fakeRepo) GetFarm(_ context.Context, who, id string) (storage.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.farms[id]
	if !ok || s.OwnerID != who {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return cloneSnapshot(s), nil
}
func (f *fakeRepo) FarmByOwner(_ context.Context, who string) (storage.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.farms {
		if s.OwnerID == who {
			return cloneSnapshot(s), nil
		}
	}
	return storage.Snapshot{}, storage.ErrNotFound
}
func (f *fakeRepo) Apply(ctx context.Context, who, id, req string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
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
		rec := cloneReceipt(saved.receipt)
		rec.Replayed = true
		return rec, nil
	}
	if cur.Revision != rev {
		return storage.Receipt{}, storage.ErrStaleRevision
	}
	next, response, err := mutate(cloneSnapshot(cur))
	if err != nil {
		return storage.Receipt{}, err
	}
	if err = ctx.Err(); err != nil {
		return storage.Receipt{}, err
	}
	if f.failCommit {
		return storage.Receipt{}, storage.ErrUnavailable
	}
	if next.Revision != cur.Revision || next.OwnerID != cur.OwnerID || next.FarmID != cur.FarmID {
		return storage.Receipt{}, storage.ErrInvalid
	}
	next.Revision++
	rec := storage.Receipt{RequestID: req, BaseRevision: rev, Revision: next.Revision, Response: response}
	f.farms[id] = cloneSnapshot(next)
	f.receipts[key] = savedReceipt{hash, cloneReceipt(rec)}
	f.commits++
	return cloneReceipt(rec), nil
}

func testService(t *testing.T) (*Service, *fakeRepo, *realtime.FakeClock) {
	t.Helper()
	repo := &fakeRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]savedReceipt{}}
	clock := realtime.NewFakeClock(start)
	s, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{owner, farmID}, {stranger, strangerFarm}} {
		snap, err := s.Starter(context.Background(), pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		repo.farms[snap.FarmID] = snap
	}
	return s, repo, clock
}
func sow() domain.Command {
	return domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}
}
func water() domain.Command {
	return domain.Command{Type: "water", Payload: json.RawMessage(`{"row":59,"col":94}`)}
}
func harvest() domain.Command {
	return domain.Command{Type: "harvest", Payload: json.RawMessage(`{"row":59,"col":94}`)}
}
func stateAt(t *testing.T, repo storage.FarmRepository, who, id string) (storage.Snapshot, *r.State) {
	t.Helper()
	snap, err := repo.GetFarm(context.Background(), who, id)
	if err != nil {
		t.Fatal(err)
	}
	st, err := domain.Decode(fromSnapshot(snap))
	if err != nil {
		t.Fatal(err)
	}
	return snap, st
}

// Exercise the same service+repository contract with fake and real PG.
func exerciseLifecycle(t *testing.T, s *Service, repo storage.FarmRepository, clock *realtime.FakeClock) {
	t.Helper()
	ctx := context.Background()
	first, err := s.Command(ctx, owner, farmID, "plant-1", 0, sow())
	if err != nil || first.Revision != 1 {
		t.Fatal("sow", err, first)
	}
	if _, err = s.Command(ctx, stranger, farmID, "plant-1", 0, sow()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("cross-account replay", err)
	}
	if _, err = s.Command(ctx, owner, strangerFarm, "plant-1", 0, sow()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("cross-account mutate", err)
	}
	if _, err = s.Command(ctx, owner, farmID, "plant-1", 0, domain.Command{Type: "water", Payload: water().Payload}); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("reuse ID changed action", err)
	}
	if _, err = s.Command(ctx, owner, farmID, "water-1", 0, water()); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("CAS not enforced", err)
	}
	second, err := s.Command(ctx, owner, farmID, "water-1", 1, water())
	if err != nil || second.Revision != 2 {
		t.Fatal("water", err)
	}
	replayed, err := s.Command(ctx, owner, farmID, "plant-1", 0, sow())
	if err != nil || !replayed.Replayed || replayed.Revision != first.Revision || !bytes.Equal(replayed.Response, first.Response) {
		t.Fatal("lost response replay", err)
	}
	clock.Advance(299 * time.Minute)
	if _, err = s.Command(ctx, owner, farmID, "early-1", 2, harvest()); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("early harvest", err)
	}
	before, _ := stateAt(t, repo, owner, farmID)
	if before.Revision != 2 {
		t.Fatal("invalid action persisted catch-up")
	}
	clock.Advance(2 * time.Minute)
	forged := domain.Command{Type: "harvest", Payload: json.RawMessage(`{"row":59,"col":94,"quantity":1000000}`)}
	if _, err = s.Command(ctx, owner, farmID, "forged", 2, forged); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("forged yield", err)
	}
	got, err := s.Command(ctx, owner, farmID, "reap-1", 2, harvest())
	if err != nil || got.Revision != 3 {
		t.Fatal("harvest", err, got)
	}
	var result domain.Result
	var envelope CommandResponse
	if err = json.Unmarshal(got.Response, &envelope); err != nil || envelope.Revision != 3 || !envelope.ServerTime.Equal(clock.Now()) {
		t.Fatal("invalid receipt envelope", err, envelope)
	}
	if err = json.Unmarshal(envelope.Result, &result); err != nil || result.Quantity != 100 {
		t.Fatal("V12 yield mismatch", result, err)
	}
	// Return identical immutable receipt even after a new state observation.
	clock.Advance(time.Second)
	dup, err := s.Command(ctx, owner, farmID, "reap-1", 2, harvest())
	if err != nil || !dup.Replayed || !bytes.Equal(got.Response, dup.Response) {
		t.Fatal("duplicate receipt mismatch", err)
	}
	final, st := stateAt(t, repo, owner, farmID)
	if final.Revision != 3 || st.BagQty(r.ProduceItem(r.CropWheat)) != 100 {
		t.Fatal("double credit", final.Revision)
	}
	if _, err = s.Command(ctx, owner, farmID, "new-reap", 3, harvest()); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("double harvest via new ID", err)
	}
	if _, err = s.Command(ctx, owner, farmID, internalSyncPrefix+"forged", 3, sow()); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("reserved sync namespace accessible", err)
	}
	if _, err = s.Command(ctx, owner, farmID, "overflow", math.MaxInt64, sow()); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("revision overflow accepted", err)
	}
	other, otherState := stateAt(t, repo, stranger, strangerFarm)
	if other.Revision != 0 || otherState.BagQty(r.ProduceItem(r.CropWheat)) != 0 {
		t.Fatal("foreign farm changed")
	}
}
func TestServiceOwnershipReplayAndYield(t *testing.T) {
	s, repo, clock := testService(t)
	exerciseLifecycle(t, s, repo, clock)
}
func TestServiceRollbackRetryAndReadCheckpoint(t *testing.T) {
	s, repo, clock := testService(t)
	ctx := context.Background()
	repo.failCommit = true
	if _, err := s.Command(ctx, owner, farmID, "retry", 0, sow()); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal("expected injected rollback", err)
	}
	before, st := stateAt(t, repo, owner, farmID)
	if before.Revision != 0 || st.Fields[r.At(59, 94).ID()].Planted {
		t.Fatal("rollback changed durable state")
	}
	repo.failCommit = false
	if _, err := s.Command(ctx, owner, farmID, "retry", 0, sow()); err != nil {
		t.Fatal(err)
	}
	clock.Advance(30 * time.Second)
	read, err := s.Read(ctx, owner, farmID)
	if err != nil || read.Snapshot.Revision != 1 {
		t.Fatal("subminute read wrote DB", err)
	}
	clock.Advance(24 * time.Hour)
	read, err = s.Read(ctx, owner, farmID)
	if err != nil || read.Snapshot.Revision != 3 || !read.Snapshot.LastSimulatedAt.Equal(clock.Now()) || read.RemainingMinutes != 0 {
		t.Fatal("24h bounded read", err, read.RemainingMinutes, read.Snapshot.Revision)
	}
	again, err := s.Read(ctx, owner, farmID)
	if err != nil || again.Snapshot.Revision != read.Snapshot.Revision {
		t.Fatal("identical read committed twice")
	}
	clock.Advance(-time.Minute)
	if _, err = s.Read(ctx, owner, farmID); !errors.Is(err, domain.ErrClockBackwards) {
		t.Fatal("rollback not frozen", err)
	}
}
func TestServiceConcurrentSameRequestOnlyOneCommit(t *testing.T) {
	s, repo, _ := testService(t)
	var wg sync.WaitGroup
	results := make(chan storage.Receipt, 20)
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := s.Command(context.Background(), owner, farmID, "simultaneous", 0, sow())
			results <- rec
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	winners := 0
	for rec := range results {
		if rec.Revision != 1 {
			t.Fatal("wrong revision")
		}
		if !rec.Replayed {
			winners++
		}
	}
	if winners != 1 || repo.commits != 1 {
		t.Fatal("duplicate commit", winners, repo.commits)
	}
}

// Simulate a receipt written by M1 before the command registry was introduced.
// The farm is already at a newer revision; exact retries must return stored
// bytes without running the gameplay mutation or consulting a new clock.
func TestReplayStoredM1ReceiptAcrossRegistryUpgrade(t *testing.T) {
	s, repo, clock := testService(t)
	const id = "00000000-0000-4000-8000-000000000701"
	snap := repo.farms[farmID]
	snap.Revision = 2
	repo.farms[farmID] = snap
	old := storage.Receipt{RequestID: id, BaseRevision: 0, Revision: 1, Response: []byte(`{"revision":1,"server_time":"2026-12-28T00:00:00Z","result":{"affected":1}}`)}
	oldHash := sha256.Sum256([]byte(`{"version":1,"revision":0,"type":"sow","row":59,"col":94,"crop_id":0}`))
	repo.receipts[farmID+"|"+id] = savedReceipt{hash: oldHash, receipt: old}
	clock.Advance(time.Hour)
	got, err := s.Command(context.Background(), owner, farmID, id, 0, domain.Command{Type: "sow", Payload: json.RawMessage(`{"crop_id":0,"col":94,"row":59}`)})
	if err != nil || !got.Replayed || !bytes.Equal(old.Response, got.Response) || repo.commits != 0 {
		t.Fatal(got, err, repo.commits)
	}
	if _, err = s.Command(context.Background(), owner, farmID, id, 1, sow()); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("revision conflict", err)
	}
	if _, err = s.Command(context.Background(), owner, farmID, id, 0, water()); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("type conflict", err)
	}
}
