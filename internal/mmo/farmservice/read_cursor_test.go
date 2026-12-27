package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

type countedFarmRepository struct {
	storage.FarmRepository
	gets atomic.Int64
}

func (r *countedFarmRepository) GetFarm(ctx context.Context, ownerID, farmID string) (storage.Snapshot, error) {
	r.gets.Add(1)
	return r.FarmRepository.GetFarm(ctx, ownerID, farmID)
}
func memoLen(m *readCursorMemo) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) != m.lru.Len() {
		panic("memo LRU mismatch")
	}
	return len(m.entries)
}
func storedReadSnapshot(t *testing.T, repo *fakeRepo, ownerID, farmID string) storage.Snapshot {
	t.Helper()
	s, err := repo.GetFarm(context.Background(), ownerID, farmID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func putReadSnapshot(repo *fakeRepo, s storage.Snapshot) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	repo.farms[s.FarmID] = cloneSnapshot(s)
}
func assertReadStages(t *testing.T, rec *perf.Recorder, hits, misses, decodes uint64) {
	t.Helper()
	stages := rec.Snapshot().Stages
	if stages[perf.FarmCursorHit].Count != hits || stages[perf.FarmCursorMiss].Count != misses ||
		stages[perf.DomainDecode].Count != decodes || stages[perf.FarmCursorHash].Count != hits+misses {
		t.Fatalf("stages hit=%d miss=%d decode=%d hash=%d", stages[perf.FarmCursorHit].Count, stages[perf.FarmCursorMiss].Count, stages[perf.DomainDecode].Count, stages[perf.FarmCursorHash].Count)
	}
}

func TestReadCursorMemoUsesFreshRepositoryBytesEveryTime(t *testing.T) {
	s, repo, clock := testService(t)
	counted := &countedFarmRepository{FarmRepository: repo}
	s.repo = counted
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	old := storedReadSnapshot(t, repo, owner, farmID)
	first, err := s.Read(ctx, owner, farmID)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(30 * time.Second)
	again, err := s.Read(ctx, owner, farmID)
	if err != nil {
		t.Fatal(err)
	}
	if counted.gets.Load() != 2 || !bytes.Equal(first.Snapshot.Data, again.Snapshot.Data) || !bytes.Equal(old.Data, again.Snapshot.Data) ||
		again.Snapshot.Revision != old.Revision || !again.ServerTime.Equal(clock.Now()) || repo.commits != 0 {
		t.Fatal("memo changed GET semantics")
	}
	assertReadStages(t, rec, 1, 1, 1)
	// Returned snapshot is detached from cache and repository. A caller
	// changing its response bytes cannot alter subsequent validated reads.
	again.Snapshot.Data[0] = '['
	if got, err := s.Read(ctx, owner, farmID); err != nil || !bytes.Equal(got.Snapshot.Data, old.Data) {
		t.Fatal(err)
	}
	assertReadStages(t, rec, 2, 1, 1)
	// Same revision and cursor, but a different valid byte representation
	// must undergo full Decode+ValidateLoaded and return the actual new bytes.
	changed := cloneSnapshot(old)
	changed.Data = append([]byte(" "), changed.Data...)
	putReadSnapshot(repo, changed)
	got, err := s.Read(ctx, owner, farmID)
	if err != nil || !bytes.Equal(changed.Data, got.Snapshot.Data) {
		t.Fatal(err)
	}
	assertReadStages(t, rec, 2, 2, 2)
	// A valid changed gameplay state at the same metadata also misses.
	state, err := domain.Decode(fromSnapshot(old))
	if err != nil {
		t.Fatal(err)
	}
	state.Coins++
	changed.Data, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	putReadSnapshot(repo, changed)
	got, err = s.Read(ctx, owner, farmID)
	if err != nil || !bytes.Equal(changed.Data, got.Snapshot.Data) {
		t.Fatal(err)
	}
	assertReadStages(t, rec, 2, 3, 3)
}

func TestReadCursorMemoRejectsSameRevisionCorruptionAndMetadataDrift(t *testing.T) {
	s, repo, _ := testService(t)
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	base := storedReadSnapshot(t, repo, owner, farmID)
	if _, err := s.Read(ctx, owner, farmID); err != nil {
		t.Fatal(err)
	}
	st, err := domain.Decode(fromSnapshot(base))
	if err != nil {
		t.Fatal(err)
	}
	st.Coins = -1
	badData, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []storage.Snapshot{
		func() storage.Snapshot { v := cloneSnapshot(base); v.Data = badData; return v }(),
		func() storage.Snapshot { v := cloneSnapshot(base); v.SchemaVersion++; return v }(),
		func() storage.Snapshot {
			v := cloneSnapshot(base)
			v.LastSimulatedAt = v.LastSimulatedAt.Add(time.Nanosecond)
			return v
		}(),
		func() storage.Snapshot {
			v := cloneSnapshot(base)
			v.LastSimulatedAt = v.LastSimulatedAt.Add(time.Second)
			return v
		}(),
	} {
		putReadSnapshot(repo, bad)
		if _, err = s.Read(ctx, owner, farmID); !errors.Is(err, domain.ErrSnapshot) {
			t.Fatalf("same-revision corruption accepted: %v", err)
		}
		if memoLen(s.readCursors) != 1 {
			t.Fatal("invalid snapshot memoized")
		}
	}
	assertReadStages(t, rec, 0, 5, 5)
	// Version/owner/farm/revision/cursor identity is part of the key, not just
	// the JSON digest. Exact bytes at a later valid revision must decode anew.
	later := cloneSnapshot(base)
	later.Revision++
	putReadSnapshot(repo, later)
	if _, err = s.Read(ctx, owner, farmID); err != nil {
		t.Fatal(err)
	}
	other := cloneSnapshot(base)
	other.OwnerID = stranger
	other.FarmID = strangerFarm
	putReadSnapshot(repo, other)
	if _, err = s.Read(ctx, stranger, strangerFarm); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(ctx, stranger, farmID); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("cross-owner read", err)
	}
	assertReadStages(t, rec, 0, 7, 7)
}

func TestReadCursorMemoBoundedLRU(t *testing.T) {
	s, repo, _ := testService(t)
	s.readCursors = newReadCursorMemo(2)
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	base := storedReadSnapshot(t, repo, owner, farmID)
	readRev := func(revision int64) {
		t.Helper()
		v := cloneSnapshot(base)
		v.Revision = revision
		putReadSnapshot(repo, v)
		got, err := s.Read(ctx, owner, farmID)
		if err != nil || got.Snapshot.Revision != revision {
			t.Fatal(err)
		}
		if memoLen(s.readCursors) > 2 {
			t.Fatal("unbounded memo")
		}
	}
	readRev(0)
	readRev(1)
	readRev(0)
	readRev(2)
	// 1 was least recent; 0 is retained, while 1 now needs a full validation.
	readRev(0)
	readRev(1)
	assertReadStages(t, rec, 2, 4, 4)
	if memoLen(s.readCursors) != 2 {
		t.Fatal("bad bound")
	}
	// Upper bound and zero-capacity fallback cannot be bypassed.
	if newReadCursorMemo(readCursorCapacity+1).limit != readCursorCapacity {
		t.Fatal("unbounded capacity")
	}
	s.readCursors = newReadCursorMemo(0)
	readRev(1)
	if memoLen(s.readCursors) != 0 {
		t.Fatal("disabled memo stored an entry")
	}
}

func TestReadCursorMemoConcurrentIndependentOwners(t *testing.T) {
	s, repo, _ := testService(t)
	counted := &countedFarmRepository{FarmRepository: repo}
	s.repo = counted
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	pairs := [][2]string{{owner, farmID}, {stranger, strangerFarm}}
	snapshots := map[string][]byte{}
	for _, p := range pairs {
		got, err := s.Read(ctx, p[0], p[1])
		if err != nil {
			t.Fatal(err)
		}
		snapshots[p[1]] = bytes.Clone(got.Snapshot.Data)
	}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		p := pairs[i%len(pairs)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.Read(ctx, p[0], p[1])
			if err != nil || got.Snapshot.FarmID != p[1] || got.Snapshot.OwnerID != p[0] || !bytes.Equal(snapshots[p[1]], got.Snapshot.Data) {
				t.Errorf("concurrent read %v", err)
			}
			if len(got.Snapshot.Data) > 0 {
				got.Snapshot.Data[0] = '['
			}
		}()
	}
	wg.Wait()
	if counted.gets.Load() != 42 || memoLen(s.readCursors) != 2 || repo.commits != 0 {
		t.Fatal("read isolation/call count")
	}
	assertReadStages(t, rec, 40, 2, 2)
}

func TestReadCursorMemoFailedCatchupNeverMemoizesCandidate(t *testing.T) {
	s, repo, clock := testService(t)
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	base := storedReadSnapshot(t, repo, owner, farmID)
	if _, err := s.Read(ctx, owner, farmID); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Minute)
	repo.failCommit = true
	if _, err := s.Read(ctx, owner, farmID); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatal(err)
	}
	if memoLen(s.readCursors) != 1 || repo.commits != 0 {
		t.Fatal("failed candidate memoized")
	}
	if got := storedReadSnapshot(t, repo, owner, farmID); !bytes.Equal(got.Data, base.Data) {
		t.Fatal("failed catchup changed snapshot")
	}
	repo.failCommit = false
	got, err := s.Read(ctx, owner, farmID)
	if err != nil || got.Snapshot.Revision != 1 || !got.Snapshot.LastSimulatedAt.Equal(clock.Now()) || memoLen(s.readCursors) != 2 {
		t.Fatal(got.Snapshot.Revision, err)
	}
	clock.Advance(-time.Minute)
	if _, err = s.Read(ctx, owner, farmID); !errors.Is(err, domain.ErrClockBackwards) {
		t.Fatal("warm backwards clock", err)
	}
}

func TestReadCursorMemoCatchupBudgetMatchesUncached(t *testing.T) {
	cached, _, clockA := testService(t)
	plain, _, clockB := testService(t)
	plain.readCursors = nil
	ctx := context.Background()
	if _, err := cached.Read(ctx, owner, farmID); err != nil {
		t.Fatal(err)
	}
	clockA.Advance(5 * 24 * time.Hour)
	clockB.Advance(5 * 24 * time.Hour)
	for step := 0; step < 2; step++ {
		a, ea := cached.Read(ctx, owner, farmID)
		b, eb := plain.Read(ctx, owner, farmID)
		if step == 0 {
			if !errors.Is(ea, domain.ErrCatchupRequired) || !errors.Is(eb, domain.ErrCatchupRequired) || a.RemainingMinutes <= 0 {
				t.Fatal(ea, eb, a.RemainingMinutes)
			}
		} else if ea != nil || eb != nil || a.RemainingMinutes != 0 {
			t.Fatal(ea, eb)
		}
		if a.RemainingMinutes != b.RemainingMinutes || a.Snapshot.Revision != b.Snapshot.Revision ||
			!a.Snapshot.LastSimulatedAt.Equal(b.Snapshot.LastSimulatedAt) || !a.ServerTime.Equal(b.ServerTime) || !bytes.Equal(a.Snapshot.Data, b.Snapshot.Data) {
			t.Fatalf("cached/uncached mismatch step %d", step)
		}
	}
}

// CPU-only service benchmark: fake repository returns detached snapshot bytes
// on every call. No PostgreSQL, HTTP, auth, or connection-pool latency claims.
func BenchmarkReadCursorMemoCPU(b *testing.B) {
	for _, cached := range []bool{false, true} {
		name := "uncached"
		if cached {
			name = "cached"
		}
		b.Run(name, func(b *testing.B) {
			repo := &fakeRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]savedReceipt{}}
			clock := realtime.NewFakeClock(start)
			s, err := New(repo, clock)
			if err != nil {
				b.Fatal(err)
			}
			snap, err := s.Starter(context.Background(), owner, farmID)
			if err != nil {
				b.Fatal(err)
			}
			repo.farms[farmID] = snap
			if !cached {
				s.readCursors = nil
			}
			if _, err = s.Read(context.Background(), owner, farmID); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err = s.Read(context.Background(), owner, farmID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Even if a repository adapter mistakenly returns another identity, the
// service's existing owner/farm comparison runs before any memo access.
type wrongIdentityRepository struct {
	storage.FarmRepository
	snapshot storage.Snapshot
}

func (r wrongIdentityRepository) GetFarm(context.Context, string, string) (storage.Snapshot, error) {
	return cloneSnapshot(r.snapshot), nil
}
func TestReadCursorMemoIdentityGuardPrecedesLookup(t *testing.T) {
	s, repo, _ := testService(t)
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	if _, err := s.Read(ctx, owner, farmID); err != nil {
		t.Fatal(err)
	}
	base := storedReadSnapshot(t, repo, owner, farmID)
	for _, foreign := range []storage.Snapshot{
		func() storage.Snapshot { v := cloneSnapshot(base); v.OwnerID = stranger; return v }(),
		func() storage.Snapshot { v := cloneSnapshot(base); v.FarmID = strangerFarm; return v }(),
	} {
		s.repo = wrongIdentityRepository{FarmRepository: repo, snapshot: foreign}
		if _, err := s.Read(ctx, owner, farmID); !errors.Is(err, storage.ErrForbidden) {
			t.Fatal(err)
		}
	}
	assertReadStages(t, rec, 0, 1, 1)
}

func TestReadCursorMemoConcurrentColdMissesAndMaximumMemory(t *testing.T) {
	s, repo, _ := testService(t)
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			who, id := owner, farmID
			if i%2 == 1 {
				who, id = stranger, strangerFarm
			}
			if got, err := s.Read(ctx, who, id); err != nil || got.Snapshot.OwnerID != who {
				t.Errorf("cold read %v", err)
			}
		}()
	}
	wg.Wait()
	stats := rec.Snapshot().Stages
	h, m := stats[perf.FarmCursorHit].Count, stats[perf.FarmCursorMiss].Count
	if h+m != 16 || m < 2 || stats[perf.DomainDecode].Count != m || memoLen(s.readCursors) != 2 || repo.commits != 0 {
		t.Fatal(h, m)
	}
	// Fixed-capacity entries are value-only, and old revisions cannot
	// accumulate beyond the service-wide limit.
	memo := newReadCursorMemo(readCursorCapacity)
	var key readCursorKey
	c, err := realtimeCursorFixture()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < readCursorCapacity*4; i++ {
		key.revision = int64(i)
		memo.put(key, c)
	}
	if memoLen(memo) != readCursorCapacity {
		t.Fatal("maximum memo bound")
	}
	key.revision = 0
	if _, ok := memo.get(key); ok {
		t.Fatal("old entry leaked")
	}
}

func realtimeCursorFixture() (realtime.Cursor, error) {
	c, _, err := realtime.NewCursor(420, start, realtime.Vietnam)
	return c, err
}
