package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/storage"
)

type precomputeRepo struct {
	*fakeRepo
	once        sync.Once
	beforeApply func(context.Context, string, string, string, int64, [32]byte)
	applyCalls  int
}

func (r *precomputeRepo) Apply(ctx context.Context, owner, id, req string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	r.applyCalls++
	r.once.Do(func() {
		if r.beforeApply != nil {
			r.beforeApply(ctx, owner, id, req, rev, hash)
		}
	})
	return r.fakeRepo.Apply(ctx, owner, id, req, rev, hash, mutate)
}
func TestReadPrecomputeExactOwnedBytesAndStages(t *testing.T) {
	s, repo, clock := testService(t)
	original, _ := repo.GetFarm(context.Background(), owner, farmID)
	at := clock.Advance(2*time.Minute + time.Second)
	want, e := domain.Sync(context.Background(), fromSnapshot(original), at)
	if e != nil {
		t.Fatal(e)
	}
	rec := &perf.Recorder{}
	ctx := perf.WithRecorder(context.Background(), rec)
	actual, e := s.Read(ctx, owner, farmID)
	if e != nil || actual.Snapshot.Revision != 1 || !actual.Snapshot.LastSimulatedAt.Equal(at) || !bytes.Equal(want.Farm.Data, actual.Snapshot.Data) || repo.commits != 1 {
		t.Fatal(e)
	}
	stages := rec.Snapshot().Stages
	if stages[perf.DomainDecode].Count != 2 || stages[perf.FarmPlan].Count != 2 || stages[perf.DomainCatchup].Count != 1 || stages[perf.FarmSyncPrepare].Count != 1 || stages[perf.FarmSyncCompare].Count != 1 {
		t.Fatal("duplicate decode or missing compare", stages)
	}
	if again, e := s.Read(ctx, owner, farmID); e != nil || !bytes.Equal(again.Snapshot.Data, actual.Snapshot.Data) || repo.commits != 1 {
		t.Fatal("repeated commit", e)
	}
}
func TestReadPrecomputeSameRevisionTamperRejectReplan(t *testing.T) {
	for _, tc := range []string{"valid_changed", "invalid_state", "invalid_json", "invalid_cursor", "invalid_schema", "changed_owner"} {
		t.Run(tc, func(t *testing.T) {
			s, repo, clock := testService(t)
			at := clock.Advance(2 * time.Minute)
			original, _ := repo.GetFarm(context.Background(), owner, farmID)
			changed := cloneSnapshot(original)
			st, e := domain.Decode(fromSnapshot(changed))
			if e != nil {
				t.Fatal(e)
			}
			switch tc {
			case "valid_changed":
				st.Coins += 17
				changed.Data, e = json.Marshal(st)
			case "invalid_state":
				st.Coins = -9
				changed.Data, e = json.Marshal(st)
			case "invalid_json":
				changed.Data = []byte("[")
			case "invalid_schema":
				changed.SchemaVersion++
			case "invalid_cursor":
				changed.LastSimulatedAt = changed.LastSimulatedAt.Add(time.Nanosecond)
			case "changed_owner":
				changed.OwnerID = stranger
			}
			if e != nil {
				t.Fatal(e)
			}
			wrapped := &precomputeRepo{fakeRepo: repo, beforeApply: func(context.Context, string, string, string, int64, [32]byte) {
				repo.mu.Lock()
				repo.farms[farmID] = cloneSnapshot(changed)
				repo.mu.Unlock()
			}}
			s.repo = wrapped
			result, e := s.Read(context.Background(), owner, farmID)
			if tc == "valid_changed" {
				want, ee := domain.Sync(context.Background(), fromSnapshot(changed), at)
				if e != nil || ee != nil || !bytes.Equal(result.Snapshot.Data, want.Farm.Data) || result.Snapshot.Revision != 1 || wrapped.applyCalls != 2 || repo.commits != 1 {
					t.Fatal("stale candidate or no replan", e, ee, repo.commits, wrapped.applyCalls)
				}
			} else {
				want := domain.ErrSnapshot
				if tc == "changed_owner" {
					want = storage.ErrForbidden
				}
				if !errors.Is(e, want) || result.Snapshot.Data != nil || repo.commits != 0 || len(repo.receipts) != 0 {
					t.Fatal("corrupt row committed", e)
				}
			}
		})
	}
}
func TestReadPrecomputeRollbackCancellationReplay(t *testing.T) {
	t.Run("rollback", func(t *testing.T) {
		s, repo, clock := testService(t)
		old, _ := repo.GetFarm(context.Background(), owner, farmID)
		clock.Advance(3 * time.Minute)
		repo.failCommit = true
		if got, e := s.Read(context.Background(), owner, farmID); !errors.Is(e, storage.ErrUnavailable) || got.Snapshot.Data != nil {
			t.Fatal(e)
		}
		if now, _ := repo.GetFarm(context.Background(), owner, farmID); !sameReadSnapshot(now, old) || len(repo.receipts) != 0 || repo.commits != 0 {
			t.Fatal("rollback changed row")
		}
		repo.failCommit = false
		if _, e := s.Read(context.Background(), owner, farmID); e != nil || repo.commits != 1 {
			t.Fatal(e)
		}
	})
	t.Run("cancel before compare", func(t *testing.T) {
		s, repo, clock := testService(t)
		clock.Advance(time.Minute)
		old, _ := repo.GetFarm(context.Background(), owner, farmID)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s.repo = &precomputeRepo{fakeRepo: repo, beforeApply: func(context.Context, string, string, string, int64, [32]byte) { cancel() }}
		if got, e := s.Read(ctx, owner, farmID); !errors.Is(e, context.Canceled) || got.Snapshot.Data != nil {
			t.Fatal(e)
		}
		if now, _ := repo.GetFarm(context.Background(), owner, farmID); !sameReadSnapshot(now, old) || len(repo.receipts) != 0 || repo.commits != 0 {
			t.Fatal("canceled committed")
		}
	})
	t.Run("earlier concurrent exact receipt", func(t *testing.T) {
		s, repo, clock := testService(t)
		at := clock.Advance(time.Minute)
		var prior storage.Receipt
		s.repo = &precomputeRepo{fakeRepo: repo, beforeApply: func(ctx context.Context, who, id, req string, rev int64, hash [32]byte) {
			var e error
			prior, e = repo.Apply(ctx, who, id, req, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
				x, err := domain.Sync(ctx, fromSnapshot(before), at)
				if err != nil {
					return storage.Snapshot{}, nil, err
				}
				return withFarm(before, x.Farm), []byte(`{"synced":true}`), nil
			})
			if e != nil {
				t.Fatal(e)
			}
		}}
		rec := &perf.Recorder{}
		got, e := s.Read(perf.WithRecorder(context.Background(), rec), owner, farmID)
		if e != nil || got.Snapshot.Revision != 1 || repo.commits != 1 || !got.Snapshot.LastSimulatedAt.Equal(at) || !bytes.Equal(prior.Response, []byte(`{"synced":true}`)) || rec.Snapshot().Stages[perf.FarmSyncCompare].Count != 0 {
			t.Fatal("prior replay did not bypass callback", e)
		}
	})
}
func TestReadPrecomputeBoundedCatchupNoLastCandidate(t *testing.T) {
	s, repo, clock := testService(t)
	clock.Advance(5 * 24 * time.Hour)
	rec := &perf.Recorder{}
	got, e := s.Read(perf.WithRecorder(context.Background(), rec), owner, farmID)
	count := rec.Snapshot().Stages
	if !errors.Is(e, domain.ErrCatchupRequired) || got.Snapshot.Revision != 8 || got.RemainingMinutes != 1440 || repo.commits != 8 || count[perf.DomainDecode].Count != 9 || count[perf.FarmSyncPrepare].Count != 8 || count[perf.FarmSyncCompare].Count != 8 {
		t.Fatal("budget changed", e, got.RemainingMinutes, repo.commits)
	}
}
func BenchmarkReadSyncLockWork(b *testing.B) {
	ctx := context.Background()
	f, e := domain.NewFarm(ctx, start)
	if e != nil {
		b.Fatal(e)
	}
	at := start.Add(time.Minute)
	original := storage.Snapshot{OwnerID: owner, FarmID: farmID, SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}
	before := cloneSnapshot(original)
	candidate, e := domain.PrepareReadSync(ctx, f, at, true)
	if e != nil || candidate.StageError != nil {
		b.Fatal(e, candidate.StageError)
	}
	b.Run("old_total_initial_decode_plan_plus_locked_sync", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			st, e := domain.DecodeContext(ctx, f)
			if e != nil {
				b.Fatal(e)
			}
			plan, e := st.Realtime.Plan(at, domain.MaxSyncMinutes)
			if e != nil || plan.Minutes != 1 {
				b.Fatal(e)
			}
			x, e := domain.Sync(ctx, fromSnapshot(before), at)
			if e != nil || !x.Changed {
				b.Fatal(e)
			}
		}
	})

	b.Run("old_locked_decode_stage_encode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			x, e := domain.Sync(ctx, fromSnapshot(before), at)
			if e != nil || !x.Changed {
				b.Fatal(e)
			}
		}
	})
	b.Run("new_outside_lock_validate_plan_stage", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			x, e := domain.PrepareReadSync(ctx, f, at, true)
			if e != nil || x.StageError != nil || !x.Candidate.Changed {
				b.Fatal(e, x.StageError)
			}
		}
	})
	b.Run("new_locked_compare", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if !sameReadSnapshot(original, before) {
				b.Fatal("different")
			}
			x := withFarm(before, candidate.Candidate.Farm)
			if len(x.Data) == 0 {
				b.Fatal("missing")
			}
		}
	})
}

type concurrentReadPrecomputeRepo struct {
	*fakeRepo
	entered chan struct{}
	release chan struct{}
}

func (r *concurrentReadPrecomputeRepo) Apply(ctx context.Context, who, id, request string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	if rev == 0 {
		r.entered <- struct{}{}
		<-r.release
	}
	return r.fakeRepo.Apply(ctx, who, id, request, rev, hash, mutate)
}
func TestReadPrecomputeConcurrentSameRevisionOneCommit(t *testing.T) {
	s, repo, clock := testService(t)
	clock.Advance(time.Minute)
	wrapped := &concurrentReadPrecomputeRepo{fakeRepo: repo, entered: make(chan struct{}, 2), release: make(chan struct{})}
	s.repo = wrapped
	out := make(chan ReadResult, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { v, e := s.Read(context.Background(), owner, farmID); out <- v; errs <- e }()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-wrapped.entered:
		case <-time.After(10 * time.Second):
			close(wrapped.release)
			t.Fatal("missing precompute admission")
		}
	}
	close(wrapped.release)
	a, b := <-out, <-out
	e1, e2 := <-errs, <-errs
	if e1 != nil || e2 != nil || a.Snapshot.Revision != 1 || b.Snapshot.Revision != 1 || !bytes.Equal(a.Snapshot.Data, b.Snapshot.Data) || repo.commits != 1 || len(repo.receipts) != 1 {
		t.Fatal("duplicate sync", e1, e2)
	}
}
