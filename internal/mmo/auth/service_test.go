package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/storage"
)

type memoryAuthRepo struct {
	mu                                                          sync.Mutex
	accounts                                                    map[string]storage.Account
	farms                                                       map[string]storage.Snapshot
	sessions                                                    map[string]storage.Session
	fullSnapshotReads                                           int
	farmErr, sessionErr, rotateErr, revokeErr, createSessionErr error
}

func newMemoryAuthRepo() *memoryAuthRepo {
	return &memoryAuthRepo{accounts: map[string]storage.Account{}, farms: map[string]storage.Snapshot{}, sessions: map[string]storage.Session{}}
}
func (r *memoryAuthRepo) CreateAccountAndFarm(_ context.Context, a storage.Account, f storage.Snapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.accounts[a.UsernameNorm]; ok {
		return storage.ErrConflict
	}
	if f.OwnerID != a.ID || f.Revision != 0 {
		return storage.ErrInvalid
	}
	r.accounts[a.UsernameNorm] = a
	r.farms[a.ID] = f
	return nil
}
func (r *memoryAuthRepo) AccountByUsername(_ context.Context, norm string) (storage.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.accounts[norm]
	if !ok {
		return a, storage.ErrNotFound
	}
	return a, nil
}
func (r *memoryAuthRepo) AccountByID(_ context.Context, id string) (storage.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return storage.Account{}, storage.ErrNotFound
}
func (r *memoryAuthRepo) FarmByOwner(_ context.Context, id string) (storage.Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fullSnapshotReads++
	if r.farmErr != nil {
		return storage.Snapshot{}, r.farmErr
	}
	f, ok := r.farms[id]
	if !ok {
		return f, storage.ErrNotFound
	}
	return f, nil
}
func (r *memoryAuthRepo) FarmIDByOwner(_ context.Context, id string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.farmErr != nil {
		return "", r.farmErr
	}
	f, ok := r.farms[id]
	if !ok || f.OwnerID != id {
		return "", storage.ErrNotFound
	}
	return f.FarmID, nil
}
func (r *memoryAuthRepo) GetFarm(ctx context.Context, owner, id string) (storage.Snapshot, error) {
	f, err := r.FarmByOwner(ctx, owner)
	if err == nil && f.FarmID != id {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return f, err
}
func (r *memoryAuthRepo) Apply(context.Context, string, string, string, int64, [32]byte, storage.Mutator) (storage.Receipt, error) {
	return storage.Receipt{}, storage.ErrUnavailable
}
func (r *memoryAuthRepo) CreateSession(_ context.Context, v storage.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.createSessionErr != nil {
		return r.createSessionErr
	}
	if _, ok := r.sessions[v.ID]; ok {
		return storage.ErrConflict
	}
	r.sessions[v.ID] = v
	return nil
}
func (r *memoryAuthRepo) SessionByID(_ context.Context, id string) (storage.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessionErr != nil {
		return storage.Session{}, r.sessionErr
	}
	v, ok := r.sessions[id]
	if !ok {
		return v, storage.ErrNotFound
	}
	return v, nil
}
func (r *memoryAuthRepo) SessionByRefreshDigest(_ context.Context, digest [32]byte) (storage.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessionErr != nil {
		return storage.Session{}, r.sessionErr
	}
	for _, v := range r.sessions {
		if v.RefreshDigest == digest {
			return v, nil
		}
	}
	return storage.Session{}, storage.ErrNotFound
}
func (r *memoryAuthRepo) RotateRefresh(_ context.Context, old, next [32]byte, now, expiry time.Time) (storage.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rotateErr != nil {
		return storage.Session{}, r.rotateErr
	}
	for id, v := range r.sessions {
		if v.RefreshDigest == old && v.RevokedAt == nil && now.Before(v.ExpiresAt) && !now.Before(v.CreatedAt) {
			v.RefreshDigest = next
			v.ExpiresAt = expiry
			r.sessions[id] = v
			return v, nil
		}
	}
	return storage.Session{}, storage.ErrUnauthenticated
}
func (r *memoryAuthRepo) RevokeSession(_ context.Context, owner, id string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revokeErr != nil {
		return r.revokeErr
	}
	v, ok := r.sessions[id]
	if !ok {
		return storage.ErrNotFound
	}
	if v.AccountID != owner {
		return storage.ErrForbidden
	}
	if v.RevokedAt == nil {
		v.RevokedAt = &now
		r.sessions[id] = v
	}
	return nil
}
func fixtureFarm(_ context.Context, now time.Time) (storage.Snapshot, error) {
	return storage.Snapshot{SchemaVersion: 12, Revision: 999, Data: []byte(`{"fixture":true}`), LastSimulatedAt: now.Truncate(time.Second)}, nil
}
func fixtureService(t *testing.T, repo *memoryAuthRepo, opts ServiceOptions) *Service {
	t.Helper()
	s, err := NewService(repo, fixtureFarm, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const testPassword = "fixture-only-password"
const testPeer = "127.0.0.1:45000"

func registerFixture(t *testing.T, s *Service, name string) AuthResult {
	t.Helper()
	a, err := s.Register(context.Background(), testPeer, name, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestServiceRegisterLoginRefreshLogout(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	now := time.Date(2026, 12, 27, 12, 0, 0, 123456789, time.UTC)
	s := fixtureService(t, repo, ServiceOptions{Now: func() time.Time { return now }})
	a := registerFixture(t, s, "Dung_01")
	account, _ := repo.AccountByUsername(ctx, "dung_01")
	farm, _ := repo.FarmByOwner(ctx, a.AccountID)
	if account.PasswordHash == testPassword || !VerifyPassword(testPassword, account.PasswordHash) || a.Username != "Dung_01" || farm.OwnerID != a.AccountID || farm.FarmID != a.FarmID || farm.Revision != 0 || farm.LastSimulatedAt != now.Truncate(time.Second) {
		t.Fatal("register data mismatch")
	}
	rd, _ := DigestToken(a.RefreshToken)
	session, _ := repo.SessionByID(ctx, a.SessionID)
	if session.RefreshDigest != rd || session.AccountID != a.AccountID || a.AccessToken == a.RefreshToken {
		t.Fatal("session data mismatch")
	}
	if id, err := s.Authenticate(ctx, a.AccessToken); err != nil || id.AccountID != a.AccountID || id.SessionID != a.SessionID {
		t.Fatal(id, err)
	}
	if _, err := s.Authenticate(ctx, a.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("refresh accepted as access")
	}
	if _, err := s.Register(ctx, testPeer, "dUNG_01", testPassword); !errors.Is(err, ErrUsernameTaken) {
		t.Fatal(err)
	}
	for _, name := range []string{"Dung_01", "NeverExists"} {
		if _, err := s.Login(ctx, testPeer, name, "incorrect-password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	b, err := s.Login(ctx, testPeer, "DUNG_01", testPassword)
	if err != nil || b.AccountID != a.AccountID || b.SessionID == a.SessionID || b.FarmID != a.FarmID {
		t.Fatal(err)
	}
	c, err := s.Refresh(ctx, testPeer, a.RefreshToken)
	if err != nil || c.SessionID != a.SessionID || c.FarmID != a.FarmID || c.RefreshToken == a.RefreshToken || c.AccessToken == a.AccessToken {
		t.Fatal(err)
	}
	if _, err = s.Refresh(ctx, testPeer, a.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("refresh replay accepted", err)
	}
	if _, err = s.Authenticate(ctx, a.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("old access accepted")
	}
	if _, err = s.Authenticate(ctx, c.AccessToken); err != nil {
		t.Fatal(err)
	}
	if wrong, e := s.LogoutIdentity(ctx, a.AccessToken); !errors.Is(e, ErrUnauthenticated) || wrong != (Identity{}) {
		t.Fatal("stale access disclosed/revoked an identity", e)
	}
	revoked, err := s.LogoutIdentity(ctx, c.AccessToken)
	if err != nil || revoked.AccountID != c.AccountID || revoked.SessionID != c.SessionID {
		t.Fatal("logout identity did not match the atomically revoked session", err)
	}
	if _, err = s.Authenticate(ctx, c.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal(err)
	}
	if _, err = s.Refresh(ctx, testPeer, c.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, b.AccessToken); err != nil {
		t.Fatal("other session revoked", err)
	}
}
func TestServiceRestartExpiryCapacity(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	now := time.Now().UTC()
	opts := ServiceOptions{Now: func() time.Time { return now }, AccessTTL: 2 * time.Second, RefreshTTL: 10 * time.Second, MaxAccessGrants: 1}
	s := fixtureService(t, repo, opts)
	a := registerFixture(t, s, "Alice")
	now = now.Add(time.Second)
	b := registerFixture(t, s, "Bobby")
	if len(s.grants) != 1 {
		t.Fatal("map overflow")
	}
	if _, err := s.Authenticate(ctx, a.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("evicted grant accepted")
	}
	restarted := fixtureService(t, repo, opts)
	if _, err := restarted.Authenticate(ctx, b.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("access survived restart")
	}
	c, err := restarted.Refresh(ctx, testPeer, a.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, err = restarted.Authenticate(ctx, c.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("exact expiry accepted")
	}
	d, err := restarted.Refresh(ctx, testPeer, c.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Second)
	if _, err = restarted.Refresh(ctx, testPeer, d.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("expired refresh accepted")
	}
}
func TestServiceRefreshAndLogoutConcurrency(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	s := fixtureService(t, repo, ServiceOptions{})
	a := registerFixture(t, s, "Alice")
	type answer struct {
		value AuthResult
		err   error
	}
	start := make(chan struct{})
	out := make(chan answer, 2)
	for range 2 {
		go func() { <-start; v, e := s.Refresh(ctx, testPeer, a.RefreshToken); out <- answer{v, e} }()
	}
	close(start)
	x, y := <-out, <-out
	if x.err == nil {
		x, y = y, x
	}
	if !errors.Is(x.err, ErrUnauthenticated) || y.err != nil {
		t.Fatal("not exactly one refresh winner", x.err, y.err)
	}
	start = make(chan struct{})
	done := make(chan error, 1)
	go func() { <-start; done <- s.Logout(ctx, y.value.AccessToken) }()
	go func() { <-start; v, e := s.Refresh(ctx, testPeer, y.value.RefreshToken); out <- answer{v, e} }()
	close(start)
	logoutErr := <-done
	res := <-out
	if logoutErr == nil {
		if !errors.Is(res.err, ErrUnauthenticated) {
			t.Fatal("refresh restored revoked session", res.err)
		}
	} else {
		if !errors.Is(logoutErr, ErrUnauthenticated) || res.err != nil {
			t.Fatal(logoutErr, res.err)
		}
		if _, err := s.Authenticate(ctx, res.value.AccessToken); err != nil {
			t.Fatal(err)
		}
	}
}
func TestServiceStorageFailuresDoNotConsumeRefresh(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	s := fixtureService(t, repo, ServiceOptions{})
	a := registerFixture(t, s, "Alice")
	repo.farmErr = errors.New("private DB detail")
	if _, err := s.Refresh(ctx, testPeer, a.RefreshToken); !errors.Is(err, ErrUnavailable) || err.Error() != "authentication temporarily unavailable" {
		t.Fatal("unexpected storage error")
	}
	repo.farmErr = nil
	repo.rotateErr = storage.ErrUnavailable
	if _, err := s.Refresh(ctx, testPeer, a.RefreshToken); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	repo.rotateErr = nil
	b, err := s.Refresh(ctx, testPeer, a.RefreshToken)
	if err != nil {
		t.Fatal("old refresh consumed", err)
	}
	repo.sessionErr = storage.ErrUnavailable
	if _, err = s.Authenticate(ctx, b.AccessToken); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	repo.sessionErr = nil
	repo.revokeErr = storage.ErrUnavailable
	if err = s.Logout(ctx, b.AccessToken); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	repo.revokeErr = nil
	if _, err = s.Authenticate(ctx, b.AccessToken); err != nil {
		t.Fatal("failed revoke invalidated grant", err)
	}
	repo.createSessionErr = storage.ErrUnavailable
	if _, err = s.Login(ctx, testPeer, "Alice", testPassword); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
func TestServiceRateAndKDFBounds(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	now := time.Now().UTC()
	s := fixtureService(t, repo, ServiceOptions{Now: func() time.Time { return now }, IPAttempts: 20, UsernameAttempts: 2, MaxRateKeys: 3, RateWindow: time.Minute, KDFConcurrency: 1})
	if !s.allow(now, "127.0.0.1:1000", "alice", true) || !s.allow(now, "127.0.0.1:2000", "alice", true) || s.allow(now, "127.0.0.1:3000", "alice", true) {
		t.Fatal("username limit")
	}
	if s.allow(now, "127.0.0.2:1000", "bob", true) || len(s.rates) > 3 {
		t.Fatal("new-key cap")
	}
	now = now.Add(time.Minute)
	if !s.allow(now, "127.0.0.2:1000", "bob", true) {
		t.Fatal("window not reset")
	}
	if !s.acquireKDF(ctx) || s.acquireKDF(ctx) {
		t.Fatal("KDF concurrency not bounded")
	}
	s.releaseKDF()
}

func TestServiceRegisterRejectsInvalidFactoryCursor(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 987654321, time.UTC)
	for _, cursor := range []time.Time{time.Time{}, now.Add(time.Nanosecond)} {
		repo := newMemoryAuthRepo()
		s, err := NewService(repo, func(context.Context, time.Time) (storage.Snapshot, error) {
			return storage.Snapshot{SchemaVersion: 12, LastSimulatedAt: cursor, Data: []byte(`{"fixture":true}`)}, nil
		}, ServiceOptions{Now: func() time.Time { return now }})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Register(ctx, testPeer, "Alice", testPassword); !errors.Is(err, ErrUnavailable) || len(repo.accounts) != 0 || len(repo.farms) != 0 || len(repo.sessions) != 0 {
			t.Fatal("invalid cursor published account/farm", err)
		}
	}
}

func TestServiceSaturatedIPCannotExhaustUsernameBuckets(t *testing.T) {
	repo := newMemoryAuthRepo()
	now := time.Now().UTC()
	s := fixtureService(t, repo, ServiceOptions{
		Now: func() time.Time { return now }, IPAttempts: 2, UsernameAttempts: 10, MaxRateKeys: 4, RateWindow: time.Minute,
	})
	if !s.allow(now, "127.0.0.1", "alice", true) || !s.allow(now, "127.0.0.1", "alice", true) {
		t.Fatal("could not saturate first peer")
	}
	for _, name := range []string{"bob", "charlie", "david", "erin", "frank", "george", "hannah"} {
		if s.allow(now, "127.0.0.1", name, true) {
			t.Fatal("saturated IP admitted")
		}
	}
	if len(s.rates) != 2 {
		t.Fatalf("saturated peer allocated %d new buckets", len(s.rates)-2)
	}
	if !s.allow(now, "127.0.0.2", "legitimate", true) || len(s.rates) != 4 {
		t.Fatal("unrelated eligible peer denied")
	}
	if !s.allow(now, "127.0.0.2", "legitimate", true) || len(s.rates) != 4 {
		t.Fatal("existing eligible buckets denied at capacity")
	}
	if s.allow(now, "127.0.0.3", "third", true) || len(s.rates) != 4 {
		t.Fatal("bounded map exceeded capacity")
	}
	now = now.Add(time.Minute)
	if !s.allow(now, "127.0.0.3", "third", true) || len(s.rates) != 2 {
		t.Fatal("expired map entries not reclaimed")
	}
}

func TestAuthProfileDoesNotReadSnapshot(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryAuthRepo()
	service := fixtureService(t, repo, ServiceOptions{})
	a := registerFixture(t, service, "ProfileOnly")
	profile, err := service.Profile(ctx, a.AccountID)
	if err != nil || profile.FarmID != a.FarmID {
		t.Fatal("profile metadata mismatch", err)
	}
	if _, err := service.Login(ctx, testPeer, "ProfileOnly", testPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Refresh(ctx, testPeer, a.RefreshToken); err != nil {
		t.Fatal(err)
	}
	repo.mu.Lock()
	count := repo.fullSnapshotReads
	repo.mu.Unlock()
	if count != 0 {
		t.Fatalf("auth/profile fetched %d full snapshots", count)
	}
}
