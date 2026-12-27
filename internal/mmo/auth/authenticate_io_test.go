package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/storage"
)

// Capture the durable result before blocking its return. This witnesses an
// old SQL read completing after a local refresh/revoke/eviction, not merely
// the case where a later read sees the already-changed row.
type blockedSessionRepo struct {
	*memoryAuthRepo
	entered     chan string
	gate        chan struct{}
	blockCount  int32
	calls       atomic.Int32
	releaseOnce sync.Once
	blockErr    error
}

func blockedRepo(n int32, err error) *blockedSessionRepo {
	return &blockedSessionRepo{memoryAuthRepo: newMemoryAuthRepo(), entered: make(chan string, 8), gate: make(chan struct{}), blockCount: n, blockErr: err}
}
func (r *blockedSessionRepo) release() { r.releaseOnce.Do(func() { close(r.gate) }) }
func (r *blockedSessionRepo) SessionByID(ctx context.Context, id string) (storage.Session, error) {
	v, err := r.memoryAuthRepo.SessionByID(ctx, id)
	if r.calls.Add(1) <= r.blockCount {
		r.entered <- id
		select {
		case <-r.gate:
		case <-ctx.Done():
			return storage.Session{}, ctx.Err()
		}
		if r.blockErr != nil {
			return storage.Session{}, r.blockErr
		}
	}
	return v, err
}

func authIOFixture(t testing.TB, repo Repository, opts ServiceOptions) *Service {
	t.Helper()
	s, err := NewService(repo, fixtureFarm, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func awaitValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("operation blocked behind unrelated session I/O")
		var zero T
		return zero
	}
}
func authAsync(s *Service, token string) <-chan error {
	out := make(chan error, 1)
	go func() { _, err := s.Authenticate(context.Background(), token); out <- err }()
	return out
}

func TestAuthenticateIndependentSessionsLookupConcurrently(t *testing.T) {
	repo := blockedRepo(2, nil)
	defer repo.release()
	s := authIOFixture(t, repo, ServiceOptions{})
	a := registerFixture(t, s, "UserOne")
	b := registerFixture(t, s, "UserTwo")
	x, y := authAsync(s, a.AccessToken), authAsync(s, b.AccessToken)
	id1, id2 := awaitValue(t, repo.entered), awaitValue(t, repo.entered)
	if id1 == id2 || !(id1 == a.SessionID || id1 == b.SessionID) || !(id2 == a.SessionID || id2 == b.SessionID) {
		t.Fatal("unexpected session lookups")
	}
	repo.release()
	if err := awaitValue(t, x); err != nil {
		t.Fatal(err)
	}
	if err := awaitValue(t, y); err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticateBlockedRefreshCannotRemoveNewGrant(t *testing.T) {
	for _, staleErr := range []error{nil, storage.ErrNotFound, storage.ErrUnavailable} {
		t.Run("stale_result", func(t *testing.T) {
			repo := blockedRepo(1, staleErr)
			defer repo.release()
			s := authIOFixture(t, repo, ServiceOptions{})
			a := registerFixture(t, s, "UserOne")
			old := authAsync(s, a.AccessToken)
			if id := awaitValue(t, repo.entered); id != a.SessionID {
				t.Fatal("wrong blocked session")
			}
			type refreshAnswer struct {
				result AuthResult
				err    error
			}
			refresh := make(chan refreshAnswer, 1)
			go func() {
				v, err := s.Refresh(context.Background(), testPeer, a.RefreshToken)
				refresh <- refreshAnswer{v, err}
			}()
			b := awaitValue(t, refresh)
			if b.err != nil || b.result.SessionID != a.SessionID {
				t.Fatal(b.err)
			}
			repo.release()
			if err := awaitValue(t, old); !errors.Is(err, ErrUnauthenticated) {
				t.Fatal("stale read authenticated or exposed storage error", err)
			}
			if _, err := s.Authenticate(context.Background(), b.result.AccessToken); err != nil {
				t.Fatal("new grant removed", err)
			}
		})
	}
}

func TestAuthenticateBlockedLogoutRejectsOldRead(t *testing.T) {
	repo := blockedRepo(1, nil)
	defer repo.release()
	s := authIOFixture(t, repo, ServiceOptions{})
	a := registerFixture(t, s, "UserOne")
	old := authAsync(s, a.AccessToken)
	awaitValue(t, repo.entered)
	logout := make(chan error, 1)
	go func() { logout <- s.Logout(context.Background(), a.AccessToken) }()
	if err := awaitValue(t, logout); err != nil {
		t.Fatal(err)
	}
	repo.release()
	if err := awaitValue(t, old); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal(err)
	}
	if _, err := s.Refresh(context.Background(), testPeer, a.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("revoked refresh revived", err)
	}
}

func TestAuthenticateBlockedEvictionAndExpiry(t *testing.T) {
	t.Run("eviction", func(t *testing.T) {
		repo := blockedRepo(1, nil)
		defer repo.release()
		s := authIOFixture(t, repo, ServiceOptions{MaxAccessGrants: 1})
		a := registerFixture(t, s, "UserOne")
		old := authAsync(s, a.AccessToken)
		awaitValue(t, repo.entered)
		type answer struct {
			result AuthResult
			err    error
		}
		issued := make(chan answer, 1)
		go func() {
			v, err := s.Register(context.Background(), testPeer, "UserTwo", testPassword)
			issued <- answer{v, err}
		}()
		b := awaitValue(t, issued)
		if b.err != nil {
			t.Fatal(b.err)
		}
		repo.release()
		if err := awaitValue(t, old); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal(err)
		}
		if _, err := s.Authenticate(context.Background(), b.result.AccessToken); err != nil {
			t.Fatal("eviction removed replacement grant", err)
		}
	})
	t.Run("expiry", func(t *testing.T) {
		repo := blockedRepo(1, nil)
		defer repo.release()
		var clock atomic.Int64
		clock.Store(time.Now().Unix())
		s := authIOFixture(t, repo, ServiceOptions{Now: func() time.Time { return time.Unix(clock.Load(), 0) }, AccessTTL: time.Second, RefreshTTL: time.Minute})
		a := registerFixture(t, s, "UserOne")
		old := authAsync(s, a.AccessToken)
		awaitValue(t, repo.entered)
		clock.Add(1)
		repo.release()
		if err := awaitValue(t, old); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal("exact expiry accepted", err)
		}
		if len(s.grants) != 0 {
			t.Fatal("expired grant retained")
		}
		if _, err := s.Refresh(context.Background(), testPeer, a.RefreshToken); err != nil {
			t.Fatal("durable refresh incorrectly revoked", err)
		}
	})
}

func TestAuthenticatePersistedSessionErrorAndExternalRotation(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	s := authIOFixture(t, repo, ServiceOptions{})
	a := registerFixture(t, s, "UserOne")
	repo.sessionErr = storage.ErrUnavailable
	if _, err := s.Authenticate(ctx, a.AccessToken); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	repo.sessionErr = nil
	if _, err := s.Authenticate(ctx, a.AccessToken); err != nil {
		t.Fatal("temporary DB error removed valid grant", err)
	}
	// Rotate outside this service, as a second process would. The local
	// grant is still in RAM but must fail the fresh persisted digest check.
	old, _ := DigestToken(a.RefreshToken)
	token, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	next, _ := DigestToken(token)
	now := s.now()
	if _, err = repo.RotateRefresh(ctx, old, next, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, a.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("durable rotation ignored", err)
	}
	if _, err = s.Refresh(ctx, testPeer, token); err != nil {
		t.Fatal("new durable credentials lost", err)
	}
}

type delayedSessionRepo struct {
	*memoryAuthRepo
	delay time.Duration
}

func (r delayedSessionRepo) SessionByID(ctx context.Context, id string) (storage.Session, error) {
	timer := time.NewTimer(r.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return storage.Session{}, ctx.Err()
	}
	return r.memoryAuthRepo.SessionByID(ctx, id)
}

// This controlled fake illustrates lock contention independently from PG,
// network, KDF and domain throughput. Both paths perform one same delayed
// persisted read per attempt. OldSerialized is the retained atomic helper
// used by Logout, not a bypass or production mode.
func BenchmarkAuthenticateControlledDB(b *testing.B) {
	ctx := context.Background()
	repo := delayedSessionRepo{newMemoryAuthRepo(), time.Millisecond}
	s := authIOFixture(b, repo, ServiceOptions{})
	var tokens [2]string
	for i, name := range []string{"UserOne", "UserTwo"} {
		v, err := s.Register(ctx, testPeer, name, testPassword)
		if err != nil {
			b.Fatal(err)
		}
		tokens[i] = v.AccessToken
	}
	for _, tc := range []struct {
		name       string
		serialized bool
	}{{"OldSerialized", true}, {"UnlockedIO", false}} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetParallelism(4)
			var i atomic.Uint64
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					token := tokens[i.Add(1)%2]
					var err error
					if tc.serialized {
						digest, _ := DigestToken(token)
						s.sessionMu.Lock()
						_, err = s.authenticateLocked(ctx, digest)
						s.sessionMu.Unlock()
					} else {
						_, err = s.Authenticate(ctx, token)
					}
					if err != nil {
						b.Error(err)
					}
				}
			})
		})
	}
}
