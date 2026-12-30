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

type probeAuthRepo struct {
	*memoryAuthRepo
	blockID      string
	entered      chan struct{}
	unblock      chan struct{}
	once         sync.Once
	sessionReads atomic.Int64
	accountReads atomic.Int64
	farmReads    atomic.Int64
}

func (r *probeAuthRepo) SessionByID(ctx context.Context, id string) (storage.Session, error) {
	r.sessionReads.Add(1)
	if id == r.blockID {
		r.once.Do(func() { close(r.entered) })
		select {
		case <-r.unblock:
		case <-ctx.Done():
			return storage.Session{}, ctx.Err()
		}
	}
	return r.memoryAuthRepo.SessionByID(ctx, id)
}
func (r *probeAuthRepo) AccountByID(ctx context.Context, id string) (storage.Account, error) {
	r.accountReads.Add(1)
	return r.memoryAuthRepo.AccountByID(ctx, id)
}
func (r *probeAuthRepo) FarmIDByOwner(ctx context.Context, id string) (string, error) {
	r.farmReads.Add(1)
	return r.memoryAuthRepo.FarmIDByOwner(ctx, id)
}
func TestSessionTurnIsolatesUnrelatedAccountsAndCancels(t *testing.T) {
	ctx := context.Background()
	repo := &probeAuthRepo{memoryAuthRepo: newMemoryAuthRepo(), entered: make(chan struct{}), unblock: make(chan struct{})}
	s, err := NewService(repo, fixtureFarm, ServiceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a, b := seedAuthSession(t, s, repo, 1), seedAuthSession(t, s, repo, 2)
	repo.blockID = a.SessionID
	done := make(chan error, 1)
	var unblocked sync.Once
	unblock := func() { unblocked.Do(func() { close(repo.unblock) }) }
	defer unblock()
	go func() { _, e := s.Authenticate(ctx, a.AccessToken); done <- e }()
	select {
	case <-repo.entered:
	case <-time.After(time.Second):
		t.Fatal("no first SQL read")
	}
	// A held SQL read may not block another farm or its logout.
	deadline, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	id, profile, err := s.AuthenticateProfile(deadline, b.AccessToken)
	if err != nil || id.SessionID != b.SessionID || profile.FarmID != b.FarmID || profile.Username != b.Username {
		t.Fatal("unrelated account did not authenticate", err)
	}
	if repo.accountReads.Load() != 0 || repo.farmReads.Load() != 0 {
		t.Fatal("re-read immutable profile")
	}
	// The same session waits for its exact turn, then honors cancellation.
	short, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stop()
	if _, e := s.Authenticate(short, a.AccessToken); !errors.Is(e, ErrUnavailable) {
		t.Fatal("canceled waiter", e)
	}
	if repo.sessionReads.Load() != 2 {
		t.Fatal("canceled waiter queried DB")
	}
	if e := s.Logout(deadline, b.AccessToken); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Authenticate(ctx, b.AccessToken); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal(e)
	}
	unblock()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if len(s.turns) != 0 {
		t.Fatal("session turn retained")
	}
}

func TestSessionTurnExternalRefreshAndRevoke(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	a := fixtureService(t, repo, ServiceOptions{})
	b := fixtureService(t, repo, ServiceOptions{})
	original := seedAuthSession(t, a, repo, 1)
	update, err := b.Refresh(ctx, testPeer, original.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, p, err := a.AuthenticateProfile(ctx, original.AccessToken); !errors.Is(err, ErrUnauthenticated) || p != (Profile{}) {
		t.Fatal("stale cross-process profile", err)
	}
	if err := a.Logout(ctx, original.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("stale logout", err)
	}
	if id, p, err := b.AuthenticateProfile(ctx, update.AccessToken); err != nil || id.SessionID != original.SessionID || p.FarmID != original.FarmID {
		t.Fatal("rotated session failed", err)
	}
	// Revoke directly in the shared authoritative repository, as another service would.
	if err := repo.RevokeSession(ctx, update.AccountID, update.SessionID, b.now()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Authenticate(ctx, update.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("persisted revoke ignored", err)
	}
	if _, err := a.Refresh(ctx, testPeer, update.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("revoked refresh accepted", err)
	}
}
