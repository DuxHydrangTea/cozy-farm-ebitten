package farmservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

type fingerprintRepo struct {
	*fakeRepo
	full, meta atomic.Int64
	failMeta   atomic.Bool
}

func (f *fingerprintRepo) GetFarm(ctx context.Context, who, id string) (storage.Snapshot, error) {
	f.full.Add(1)
	return f.fakeRepo.GetFarm(ctx, who, id)
}
func (f *fingerprintRepo) GetOwnedFarmFingerprint(ctx context.Context, who, id string) (storage.FarmFingerprint, error) {
	f.meta.Add(1)
	if f.failMeta.Load() {
		return storage.FarmFingerprint{}, storage.ErrUnavailable
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.farms[id]
	if !ok || v.OwnerID != who {
		return storage.FarmFingerprint{}, storage.ErrForbidden
	}
	fp := storage.FarmFingerprint{OwnerID: v.OwnerID, FarmID: v.FarmID, SchemaVersion: v.SchemaVersion, Revision: v.Revision, LastSimulatedAt: v.LastSimulatedAt, Representation: v.Representation}
	if v.Representation == (storage.RepresentationFingerprint{}) {
		fp.Size, fp.Digest = len(v.Data), sha256.Sum256(v.Data)
	}
	return fp, nil
}
func conditionalFixture(t *testing.T) (*Service, *fingerprintRepo, *realtime.FakeClock) {
	t.Helper()
	s, repo, clock := testService(t)
	w := &fingerprintRepo{fakeRepo: repo}
	s.repo = w
	return s, w, clock
}
func issueTestView(t *testing.T, s *Service, owner, farm string) string {
	t.Helper()
	v, e := s.ReadConditional(context.Background(), owner, farm, "init", 1)
	if e != nil || v.Unchanged || len(v.Snapshot.Data) == 0 {
		t.Fatal(e)
	}
	token := s.IssueProjectedView(v)
	if !protocol.ValidFarmViewToken(token) {
		t.Fatal("missing valid token")
	}
	return token
}
func TestConditionalReadFreshOwnedMetadataAndLegacy(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	legacy, e := s.Read(ctx, owner, farmID)
	if e != nil || s.IssueProjectedView(legacy) != "" {
		t.Fatal(e)
	}
	token := issueTestView(t, s, owner, farmID)
	raw, _ := repo.fakeRepo.GetFarm(ctx, owner, farmID)
	clock.Advance(15 * time.Second)
	for i := 0; i < 3; i++ {
		v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
		if e != nil || !v.Unchanged || v.Snapshot.Data != nil || v.Snapshot.Revision != 0 || v.ViewToken != token || !v.ServerTime.Equal(clock.Now()) || !v.Snapshot.LastSimulatedAt.Equal(raw.LastSimulatedAt) {
			t.Fatal(e, v)
		}
	}
	if repo.full.Load() != 2 || repo.meta.Load() != 3 || repo.commits != 0 {
		t.Fatal("did not use fresh metadata only")
	}
	other, e := s.ReadConditional(ctx, stranger, strangerFarm, token, 1)
	if e != nil || other.Unchanged || other.Snapshot.OwnerID != stranger || s.IssueProjectedView(other) == token {
		t.Fatal("cross-owner cache", e)
	}
	if _, e = s.ReadConditional(ctx, stranger, farmID, token, 1); !errors.Is(e, storage.ErrForbidden) {
		t.Fatal("ownership bypass", e)
	}
}
func TestConditionalReadSameRevisionTamper(t *testing.T) {
	for _, tc := range []string{"valid", "json", "state", "cursor", "schema", "owner"} {
		t.Run(tc, func(t *testing.T) {
			s, repo, _ := conditionalFixture(t)
			ctx := context.Background()
			token := issueTestView(t, s, owner, farmID)
			raw, _ := repo.fakeRepo.GetFarm(ctx, owner, farmID)
			st, e := domain.Decode(fromSnapshot(raw))
			if e != nil {
				t.Fatal(e)
			}
			switch tc {
			case "valid":
				st.Coins += 11
				raw.Data, e = json.Marshal(st)
			case "json":
				raw.Data = []byte("[")
			case "state":
				st.Coins = -1
				raw.Data, e = json.Marshal(st)
			case "cursor":
				raw.LastSimulatedAt = raw.LastSimulatedAt.Add(time.Nanosecond)
			case "schema":
				raw.SchemaVersion++
			case "owner":
				raw.OwnerID = stranger
			}
			if e != nil {
				t.Fatal(e)
			}
			repo.mu.Lock()
			repo.farms[farmID] = cloneSnapshot(raw)
			repo.mu.Unlock()
			v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
			if tc == "valid" {
				if e != nil || v.Unchanged || !bytes.Equal(v.Snapshot.Data, raw.Data) || s.IssueProjectedView(v) == token {
					t.Fatal("valid drift suppressed", e)
				}
				return
			}
			want := domain.ErrSnapshot
			if tc == "owner" {
				want = storage.ErrForbidden
			}
			if !errors.Is(e, want) || v.Unchanged || v.Snapshot.Data != nil || s.IssueProjectedView(v) != "" || repo.commits != 0 {
				t.Fatal("corrupt or foreign unchanged", e)
			}
		})
	}
}
func TestConditionalReadClockRollbackAndDueCatchup(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	token := issueTestView(t, s, owner, farmID)
	clock.Advance(-time.Second)
	if v, e := s.ReadConditional(ctx, owner, farmID, token, 1); !errors.Is(e, domain.ErrClockBackwards) || v.Unchanged {
		t.Fatal(e)
	}
	clock.Advance(61 * time.Second)
	repo.failCommit = true
	if v, e := s.ReadConditional(ctx, owner, farmID, token, 1); !errors.Is(e, storage.ErrUnavailable) || v.Unchanged || repo.commits != 0 {
		t.Fatal(e)
	}
	repo.failCommit = false
	v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
	if e != nil || v.Unchanged || v.Snapshot.Revision != 1 || repo.commits != 1 || !v.Snapshot.LastSimulatedAt.Equal(clock.Now()) || s.IssueProjectedView(v) == token {
		t.Fatal("due work suppressed", e)
	}
}
func TestConditionalReadEvictionRestartProjectionVersionAndFallback(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	s.views = newViewMemo(1)
	token := issueTestView(t, s, owner, farmID)
	issueTestView(t, s, stranger, strangerFarm)
	v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
	if e != nil || v.Unchanged {
		t.Fatal("evicted hit", e)
	}
	newer := s.IssueProjectedView(v)
	if newer == token {
		t.Fatal("reused evicted token")
	}
	v, e = s.ReadConditional(ctx, owner, farmID, newer, 2)
	if e != nil || v.Unchanged || s.IssueProjectedView(v) == newer {
		t.Fatal("old projection hit", e)
	}
	restart, e := New(repo, clock)
	if e != nil {
		t.Fatal(e)
	}
	v, e = restart.ReadConditional(ctx, owner, farmID, newer, 1)
	if e != nil || v.Unchanged {
		t.Fatal("restart hit", e)
	}
	legacy, e := New(repo.fakeRepo, clock)
	if e != nil {
		t.Fatal(e)
	}
	v, e = legacy.ReadConditional(ctx, owner, farmID, newer, 1)
	if e != nil || v.Unchanged || legacy.IssueProjectedView(v) != "" || len(v.Snapshot.Data) == 0 {
		t.Fatal("unsupported repo not full", e)
	}
	if newViewMemo(900).capacity != 512 {
		t.Fatal("unbounded LRU")
	}
}
func TestConditionalReadLiveMovementPreservesPoseAndDueReconcile(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	lease, _ := openTest(t, s, owner, farmID, "one")
	token := issueTestView(t, s, owner, farmID)
	before := getPose(t, s, lease)
	after := move(t, s, lease, 1, protocol.DirectionRight, 2)
	if before.X == after.X {
		t.Fatal("fixture didn't move")
	}
	v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
	if e != nil || !v.Unchanged || getPose(t, s, lease).X != after.X || repo.commits != 0 {
		t.Fatal("conditional clobbered live pose", e)
	}
	clock.Advance(time.Minute)
	v, e = s.ReadConditional(ctx, owner, farmID, token, 1)
	if e != nil || v.Unchanged || v.Snapshot.Revision != 1 {
		t.Fatal("didn't reconcile", e)
	}
	st, e := domain.Decode(fromSnapshot(v.Snapshot))
	if e != nil || st.Player.X != after.X {
		t.Fatal("lost dirty pose", e)
	}
}

func TestConditionalViewMemoBoundedAndContentKey(t *testing.T) {
	s, _, _ := conditionalFixture(t)
	ctx := context.Background()
	result, e := s.ReadConditional(ctx, owner, farmID, "init", 1)
	if e != nil || result.proof == nil {
		t.Fatal(e)
	}
	memo := newViewMemo(512)
	p := *result.proof
	first := memo.put(p)
	for i := 1; i < 2048; i++ {
		p.key.revision = int64(i)
		if memo.put(p) == "" {
			t.Fatal("token entropy unavailable")
		}
	}
	if len(memo.byToken) != 512 || len(memo.byKey) != 512 || memo.lru.Len() != 512 {
		t.Fatal("unbounded memo")
	}
	if _, ok := memo.get(first); ok {
		t.Fatal("old view retained")
	}
	s.views = memo
	p = *result.proof
	p.key.content[0] ^= 1
	old := memo.put(p)
	next, e := s.ReadConditional(ctx, owner, farmID, old, 1)
	if e != nil || next.Unchanged || len(next.Snapshot.Data) == 0 {
		t.Fatal("changed content validator accepted", e)
	}
}

func TestConditionalKnownProofFingerprintErrorRejectsStalePose(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "identical_keeps_actor", true: "out_of_band_drift_drops_actor"}[changed], func(t *testing.T) {
			s, repo, clock := conditionalFixture(t)
			ctx := context.Background()
			lease, _ := openTest(t, s, owner, farmID, "one")
			token := issueTestView(t, s, owner, farmID)
			moved := move(t, s, lease, 1, protocol.DirectionRight, 2)
			initial, _ := repo.fakeRepo.GetFarm(ctx, owner, farmID)
			wanted := r.FarmTownGate().Center()
			if changed {
				replacement, e := domain.CheckpointPose(ctx, fromSnapshot(initial), wanted)
				if e != nil {
					t.Fatal(e)
				}
				initial.Data = replacement.Data
				repo.mu.Lock()
				repo.farms[farmID] = cloneSnapshot(initial)
				repo.mu.Unlock()
			}
			// Optional SQL metadata failure forces the complete owned fallback.
			repo.failMeta.Store(true)
			clock.Advance(time.Minute)
			v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
			if e != nil || v.Unchanged || v.Snapshot.Revision != 1 || repo.commits != 1 {
				t.Fatal("fallback failed", e)
			}
			st, e := domain.Decode(fromSnapshot(v.Snapshot))
			if e != nil {
				t.Fatal(e)
			}
			if changed {
				if st.Player != wanted {
					t.Fatal("stale RAM overwritten private valid checkpoint", st.Player, wanted)
				}
				if _, e = s.MovementPose(lease); !errors.Is(e, storage.ErrUnauthenticated) {
					t.Fatal("stale actor retained", e)
				}
			} else {
				if st.Player.X != moved.X || st.Player.Y != moved.Y {
					t.Fatal("identical snapshot lost dirty pose")
				}
				if _, e = s.MovementPose(lease); e != nil {
					t.Fatal("identical actor cleared", e)
				}
			}
		})
	}
}

func TestConditionalUnknownTokenPreservesActivePoseWithNormalRevision(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	lease, _ := openTest(t, s, owner, farmID, "one")
	old := issueTestView(t, s, owner, farmID)
	moved := move(t, s, lease, 1, protocol.DirectionRight, 2)
	// Eviction/restart of only the optional memo does not invalidate
	// legitimate active movement; normal owned writes advance revision.
	s.views = newViewMemo(1)
	clock.Advance(time.Minute)
	v, e := s.ReadConditional(ctx, owner, farmID, old, 1)
	if e != nil || v.Unchanged || v.Snapshot.Revision != 1 || repo.commits != 1 {
		t.Fatal(e)
	}
	st, e := domain.Decode(fromSnapshot(v.Snapshot))
	if e != nil || st.Player.X != moved.X || st.Player.Y != moved.Y {
		t.Fatal("unknown view discarded RAM pose", e)
	}
	if _, e = s.MovementPose(lease); e != nil {
		t.Fatal("unknown view cleared actor", e)
	}
}

type lockedDriftRepo struct {
	*fingerprintRepo
	replacement storage.Snapshot
	once        atomic.Bool
}

func (rp *lockedDriftRepo) Apply(ctx context.Context, who, id, req string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	if !rp.once.Swap(true) {
		rp.mu.Lock()
		rp.farms[id] = cloneSnapshot(rp.replacement)
		rp.mu.Unlock()
	}
	return rp.fakeRepo.Apply(ctx, who, id, req, rev, hash, mutate)
}
func TestConditionalKnownProofDriftBetweenReadAndRowLock(t *testing.T) {
	s, repo, clock := conditionalFixture(t)
	ctx := context.Background()
	lease, _ := openTest(t, s, owner, farmID, "one")
	token := issueTestView(t, s, owner, farmID)
	move(t, s, lease, 1, protocol.DirectionRight, 2)
	initial, _ := repo.fakeRepo.GetFarm(ctx, owner, farmID)
	wanted := r.FarmTownGate().Center()
	replacement, e := domain.CheckpointPose(ctx, fromSnapshot(initial), wanted)
	if e != nil {
		t.Fatal(e)
	}
	initial.Data = replacement.Data
	s.repo = &lockedDriftRepo{fingerprintRepo: repo, replacement: initial}
	repo.failMeta.Store(true)
	clock.Advance(time.Minute)
	v, e := s.ReadConditional(ctx, owner, farmID, token, 1)
	if e != nil || v.Unchanged || v.Snapshot.Revision != 1 {
		t.Fatal(e)
	}
	st, e := domain.Decode(fromSnapshot(v.Snapshot))
	if e != nil || st.Player != wanted {
		t.Fatal("locked drift accepted stale actor", e)
	}
	if _, e = s.MovementPose(lease); !errors.Is(e, storage.ErrUnauthenticated) {
		t.Fatal("obsolete actor retained", e)
	}
}

// The caller holds account/mode serialization. A read, proven unchanged,
// rejected candidate, or failed CAS must not disturb the fishing attempt.
func TestConditionalSyncHookOnlyNewChangedCatchup(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := conditionalFixture(t)
	calls := 0
	hook := func() { calls++ }
	legacy, err := s.ReadBeforeSync(ctx, owner, farmID, hook)
	if err != nil || legacy.RemainingMinutes != 0 || calls != 0 {
		t.Fatal("legacy no-op hook", err, calls)
	}
	full, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, "init", 1, hook)
	token := s.IssueProjectedView(full)
	if err != nil || !protocol.ValidFarmViewToken(token) || calls != 0 {
		t.Fatal("init no-op hook", err, calls)
	}
	clock.Advance(15 * time.Second)
	hit, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, hook)
	if err != nil || !hit.Unchanged || calls != 0 {
		t.Fatal("unchanged hook", err, calls)
	}
	// Same revision drift failing locked validation never cancels a cast.
	raw, err := repo.fakeRepo.GetFarm(ctx, owner, farmID)
	if err != nil {
		t.Fatal(err)
	}
	bad := cloneSnapshot(raw)
	bad.Data = []byte("{}")
	s.repo = &lockedDriftRepo{fingerprintRepo: repo, replacement: bad}
	repo.failMeta.Store(true)
	clock.Advance(time.Minute)
	if _, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, hook); !errors.Is(err, domain.ErrSnapshot) || calls != 0 || repo.commits != 0 {
		t.Fatal("failed locked validation cancelled or wrote", err, calls, repo.commits)
	}
	// Restore isolated fake state. A fresh CAS-locked changed sync calls once.
	repo.mu.Lock()
	repo.farms[farmID] = cloneSnapshot(raw)
	repo.mu.Unlock()
	s.repo = repo
	repo.failMeta.Store(false)
	next, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, hook)
	if err != nil || next.Unchanged || next.Snapshot.Revision != 1 || calls != 1 || repo.commits != 1 {
		t.Fatal("changed sync hook", err, calls, repo.commits)
	}
	nextToken := s.IssueProjectedView(next)
	if hit, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, nextToken, 1, hook); err != nil || !hit.Unchanged || calls != 1 {
		t.Fatal("post-commit hit cancelled again", err, calls)
	}
	// A subsequent SQL error after a valid new candidate cancels
	// conservatively; no durable progress is invented.
	clock.Advance(time.Minute)
	repo.failCommit = true
	if _, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, nextToken, 1, hook); !errors.Is(err, storage.ErrUnavailable) || calls != 2 || repo.commits != 1 {
		t.Fatal("ambiguous DB failure behavior", err, calls, repo.commits)
	}
}

type concurrentSyncRepo struct {
	*fingerprintRepo
	observed time.Time
	once     atomic.Bool
}

func (rp *concurrentSyncRepo) Apply(ctx context.Context, who, id, req string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	if !rp.once.Swap(true) {
		// Another actor completed this exact sync before our row lock.
		// Its receipt is now durable; our caller's hook must never run.
		if _, err := rp.fakeRepo.Apply(ctx, who, id, req, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			v, e := domain.Sync(ctx, fromSnapshot(before), rp.observed)
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			if !v.Changed {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			return withFarm(before, v.Farm), []byte(`{"synced":true}`), nil
		}); err != nil {
			return storage.Receipt{}, err
		}
	}
	return rp.fakeRepo.Apply(ctx, who, id, req, rev, hash, mutate)
}
func TestConditionalSyncHookReplayDoesNotCancel(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := conditionalFixture(t)
	token := issueTestView(t, s, owner, farmID)
	clock.Advance(time.Minute)
	s.repo = &concurrentSyncRepo{fingerprintRepo: repo, observed: clock.Now()}
	calls := 0
	got, e := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, func() { calls++ })
	if e != nil || got.Unchanged || got.Snapshot.Revision != 1 || calls != 0 || repo.commits != 1 {
		t.Fatal("receipt replay ran hook", e, calls, repo.commits)
	}
}
