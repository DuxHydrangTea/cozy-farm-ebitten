package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/netip"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/storage"
)

var (
	ErrInvalidRegistration = errors.New("invalid registration")
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrUsernameTaken       = errors.New("username unavailable")
	ErrUnauthenticated     = errors.New("authentication required")
	ErrRateLimited         = errors.New("too many authentication requests")
	ErrUnavailable         = errors.New("authentication temporarily unavailable")
)

// Repository extends the common storage contract with a read-only lookup.
// Preflight the account/farm before rotating so a failed read never consumes
// the caller's only refresh credential. RotateRefresh remains authoritative.
type Repository interface {
	storage.Repository
	storage.FarmIdentityRepository
	SessionByRefreshDigest(context.Context, [sha256.Size]byte) (storage.Session, error)
}

// NewFarmFunc returns a server-created initial snapshot. The auth service
// supplies identity and revision; the factory derives its exact durable
// simulation cursor from the supplied observed UTC instant.
type NewFarmFunc func(context.Context, time.Time) (storage.Snapshot, error)

type ServiceOptions struct {
	Now                                          func() time.Time
	AccessTTL, RefreshTTL                        time.Duration
	KDFConcurrency, MaxAccessGrants, MaxRateKeys int
	RateWindow                                   time.Duration
	IPAttempts, UsernameAttempts                 int
}

type Identity struct {
	AccountID, SessionID string
}
type Profile struct {
	AccountID, Username, FarmID string
}
type AuthResult struct {
	AccountID, Username, FarmID, SessionID string
	AccessToken, RefreshToken              string
	AccessExpiresAt, RefreshExpiresAt      time.Time
}

type accessGrant struct {
	identity      Identity
	profile       Profile
	refreshDigest [sha256.Size]byte
	expiresAt     time.Time
}
type rateCounter struct {
	hits  int
	reset time.Time
}

// Service stores only digests in RAM; plaintext access and refresh tokens
// are generated for the caller's response and never retained here.
type Service struct {
	repo      Repository
	newFarm   NewFarmFunc
	opts      ServiceOptions
	dummyHash string
	kdfSlots  chan struct{}
	rateMu    sync.Mutex
	rates     map[string]rateCounter
	// Only RAM bookkeeping is protected by grantMu. Exact session turns
	// serialize persisted authentication/rotation/revocation for that session,
	// never SQL for unrelated sessions.
	grantMu  sync.RWMutex
	grants   map[[sha256.Size]byte]accessGrant
	reserved map[[sha256.Size]byte]struct{}
	turnMu   sync.Mutex
	turns    map[string]*sessionTurn
}

func NewService(repo Repository, newFarm NewFarmFunc, opts ServiceOptions) (*Service, error) {
	if repo == nil || newFarm == nil {
		return nil, ErrUnavailable
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.AccessTTL == 0 {
		opts.AccessTTL = 15 * time.Minute
	}
	if opts.RefreshTTL == 0 {
		opts.RefreshTTL = 30 * 24 * time.Hour
	}
	if opts.KDFConcurrency == 0 {
		opts.KDFConcurrency = 2
	}
	if opts.MaxAccessGrants == 0 {
		opts.MaxAccessGrants = 4096
	}
	if opts.MaxRateKeys == 0 {
		opts.MaxRateKeys = 8192
	}
	if opts.RateWindow == 0 {
		opts.RateWindow = time.Minute
	}
	if opts.IPAttempts == 0 {
		opts.IPAttempts = 30
	}
	if opts.UsernameAttempts == 0 {
		opts.UsernameAttempts = 10
	}
	if opts.AccessTTL <= 0 || opts.AccessTTL > 24*time.Hour || opts.RefreshTTL <= opts.AccessTTL || opts.RefreshTTL > 90*24*time.Hour || opts.KDFConcurrency < 1 || opts.KDFConcurrency > 8 || opts.MaxAccessGrants < 1 || opts.MaxAccessGrants > 100000 || opts.MaxRateKeys < 2 || opts.MaxRateKeys > 100000 || opts.RateWindow <= 0 || opts.RateWindow > time.Hour || opts.IPAttempts < 1 || opts.UsernameAttempts < 1 {
		return nil, ErrUnavailable
	}
	dummy, err := GenerateToken()
	if err != nil {
		return nil, ErrUnavailable
	}
	dummyHash, err := HashPassword(dummy)
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Service{repo: repo, newFarm: newFarm, opts: opts, dummyHash: dummyHash, kdfSlots: make(chan struct{}, opts.KDFConcurrency), rates: make(map[string]rateCounter), grants: make(map[[sha256.Size]byte]accessGrant), reserved: make(map[[sha256.Size]byte]struct{}), turns: make(map[string]*sessionTurn)}, nil
}

func (s *Service) now() time.Time { return s.opts.Now().UTC() }

func peerKey(peer string) string {
	// The HTTP caller supplies the trusted socket peer, never XFF or a
	// client-provided identifier. Accept a bare address or host:port.
	if addr, err := netip.ParseAddr(peer); err == nil {
		return addr.WithZone("").Unmap().String()
	}
	if ap, err := netip.ParseAddrPort(peer); err == nil {
		return ap.Addr().WithZone("").Unmap().String()
	}
	return "unknown"
}

func (s *Service) allow(now time.Time, peer, username string, credential bool) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	for key, v := range s.rates {
		if !now.Before(v.reset) {
			delete(s.rates, key)
		}
	}
	ipKey := "ip:" + peerKey(peer)
	// A peer that exhausted its window must not allocate new username
	// buckets. Otherwise changing the supplied username could fill the
	// bounded global map and deny unrelated legitimate peers.
	if v, ok := s.rates[ipKey]; ok && v.hits >= s.opts.IPAttempts {
		return false
	}
	keys := []string{ipKey}
	limits := []int{s.opts.IPAttempts}
	if credential {
		if username == "" {
			username = "!invalid"
		}
		keys = append(keys, "user:"+username)
		limits = append(limits, s.opts.UsernameAttempts)
	}
	missing := 0
	for _, key := range keys {
		if _, ok := s.rates[key]; !ok {
			missing++
		}
	}
	if len(s.rates)+missing > s.opts.MaxRateKeys {
		return false
	}
	allowed := true
	// Count both buckets even if one is already saturated, without
	// extending its reset or allowing integer overflow.
	for i, key := range keys {
		v, ok := s.rates[key]
		if !ok {
			v.reset = now.Add(s.opts.RateWindow)
		}
		if v.hits >= limits[i] {
			allowed = false
		} else {
			v.hits++
		}
		s.rates[key] = v
	}
	return allowed
}

func (s *Service) acquireKDF(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case s.kdfSlots <- struct{}{}:
		return true
	default:
		return false
	}
}
func (s *Service) releaseKDF() { <-s.kdfSlots }

func (s *Service) profile(ctx context.Context, account storage.Account) (Profile, error) {
	farmID, err := s.repo.FarmIDByOwner(ctx, account.ID)
	if err != nil || farmID == "" {
		return Profile{}, ErrUnavailable
	}
	return Profile{AccountID: account.ID, Username: account.Username, FarmID: farmID}, nil
}

// Profile fetches no credential material into the returned value. The
// caller must authenticate the account ID before using this read method.
func (s *Service) Profile(ctx context.Context, accountID string) (Profile, error) {
	a, err := s.repo.AccountByID(ctx, accountID)
	if err != nil || a.ID != accountID {
		return Profile{}, ErrUnavailable
	}
	return s.profile(ctx, a)
}

func (s *Service) Register(ctx context.Context, peer, username, password string) (AuthResult, error) {
	now := s.now()
	norm, err := NormalizeUsername(username)
	if !s.allow(now, peer, norm, true) {
		return AuthResult{}, ErrRateLimited
	}
	if err != nil || !validPassword(password) || now.IsZero() {
		return AuthResult{}, ErrInvalidRegistration
	}
	if !s.acquireKDF(ctx) {
		return AuthResult{}, ErrRateLimited
	}
	hash, err := HashPassword(password)
	s.releaseKDF()
	if err != nil || ctx.Err() != nil {
		return AuthResult{}, ErrUnavailable
	}
	accountID, err := GenerateUUID()
	if err != nil {
		return AuthResult{}, ErrUnavailable
	}
	farmID, err := GenerateUUID()
	if err != nil {
		return AuthResult{}, ErrUnavailable
	}
	snap, err := s.newFarm(ctx, now)
	if err != nil || snap.LastSimulatedAt.IsZero() || snap.LastSimulatedAt.After(now) {
		return AuthResult{}, ErrUnavailable
	}
	// The factory derives its persisted cursor from the gameplay snapshot.
	// Replacing it with the observed nanosecond clock would make an encoded
	// whole-second cursor disagree with its database metadata.
	snap.FarmID, snap.OwnerID, snap.Revision = farmID, accountID, 0
	snap.LastSimulatedAt = snap.LastSimulatedAt.UTC()
	a := storage.Account{ID: accountID, Username: username, UsernameNorm: norm, PasswordHash: hash, CreatedAt: now}
	if err = s.repo.CreateAccountAndFarm(ctx, a, snap); err != nil {
		if errors.Is(err, storage.ErrConflict) {
			return AuthResult{}, ErrUsernameTaken
		}
		return AuthResult{}, ErrUnavailable
	}
	// Account/farm remain valid if session publication fails. The caller
	// may log in again; never claim a successful session without persistence.
	return s.issue(ctx, Profile{AccountID: accountID, Username: username, FarmID: farmID})
}

func (s *Service) Login(ctx context.Context, peer, username, password string) (AuthResult, error) {
	now := s.now()
	norm, normErr := NormalizeUsername(username)
	if !s.allow(now, peer, norm, true) {
		return AuthResult{}, ErrRateLimited
	}
	if !validPassword(password) {
		return AuthResult{}, ErrInvalidCredentials
	}
	if !s.acquireKDF(ctx) {
		return AuthResult{}, ErrRateLimited
	}
	// Nonexistent/invalid usernames and corrupt hashes get the same
	// bounded KDF work. A bad password and unknown username are identical.
	a := storage.Account{}
	lookupErr := storage.ErrNotFound
	if normErr == nil {
		a, lookupErr = s.repo.AccountByUsername(ctx, norm)
	}
	hash := s.dummyHash
	validAccount := lookupErr == nil && a.ID != "" && a.UsernameNorm == norm
	if validAccount {
		if _, _, _, ok := parsePasswordHash(a.PasswordHash); ok {
			hash = a.PasswordHash
		} else {
			validAccount = false
		}
	}
	verified := VerifyPassword(password, hash)
	s.releaseKDF()
	if lookupErr != nil && !errors.Is(lookupErr, storage.ErrNotFound) {
		return AuthResult{}, ErrUnavailable
	}
	if !validAccount || !verified {
		return AuthResult{}, ErrInvalidCredentials
	}
	if ctx.Err() != nil {
		return AuthResult{}, ErrUnavailable
	}
	profile, err := s.profile(ctx, a)
	if err != nil {
		return AuthResult{}, err
	}
	return s.issue(ctx, profile)
}

func newCredentials() (access, refresh string, ad, rd [sha256.Size]byte, err error) {
	access, err = GenerateToken()
	if err != nil {
		return
	}
	refresh, err = GenerateToken()
	if err != nil {
		return
	}
	ad, err = DigestToken(access)
	if err != nil {
		return
	}
	rd, err = DigestToken(refresh)
	if err != nil {
		return
	}
	if ad == rd {
		err = ErrUnavailable
	}
	return
}

func sessionActive(v storage.Session, now time.Time) bool {
	return v.ID != "" && v.AccountID != "" && v.RevokedAt == nil && !now.Before(v.CreatedAt) && now.Before(v.ExpiresAt) && v.RefreshDigest != [sha256.Size]byte{}
}
func digestEqual(a, b [sha256.Size]byte) bool { return subtle.ConstantTimeCompare(a[:], b[:]) == 1 }

func (s *Service) issue(ctx context.Context, profile Profile) (AuthResult, error) {
	access, refresh, ad, rd, err := newCredentials()
	if err != nil {
		return AuthResult{}, ErrUnavailable
	}
	id, err := GenerateUUID()
	if err != nil {
		return AuthResult{}, ErrUnavailable
	}
	if !s.reserveGrant(ad) {
		return AuthResult{}, ErrUnavailable
	}
	defer s.unreserveGrant(ad)
	now := s.now()
	v := storage.Session{ID: id, AccountID: profile.AccountID, RefreshDigest: rd, CreatedAt: now, ExpiresAt: now.Add(s.opts.RefreshTTL)}
	if err = s.repo.CreateSession(ctx, v); err != nil {
		return AuthResult{}, ErrUnavailable
	}
	return s.installGrant(now, profile, v, access, refresh, ad), nil
}

// installGrant holds grantMu only for RAM changes, after durable session
// commit. If bounded capacity fills, evict the earliest-expiring access
// grant; its refresh token is still valid and can obtain a new one.
func (s *Service) installGrant(now time.Time, profile Profile, v storage.Session, access, refresh string, ad [sha256.Size]byte) AuthResult {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	s.removeSessionGrants(v.ID)
	for key, g := range s.grants {
		if !now.Before(g.expiresAt) {
			delete(s.grants, key)
		}
	}
	if len(s.grants) >= s.opts.MaxAccessGrants {
		var oldest [sha256.Size]byte
		var expiry time.Time
		for key, g := range s.grants {
			if expiry.IsZero() || g.expiresAt.Before(expiry) {
				oldest, expiry = key, g.expiresAt
			}
		}
		delete(s.grants, oldest)
	}
	expires := now.Add(s.opts.AccessTTL)
	if v.ExpiresAt.Before(expires) {
		expires = v.ExpiresAt
	}
	s.grants[ad] = accessGrant{identity: Identity{AccountID: v.AccountID, SessionID: v.ID}, profile: profile, refreshDigest: v.RefreshDigest, expiresAt: expires}
	return AuthResult{AccountID: profile.AccountID, Username: profile.Username, FarmID: profile.FarmID, SessionID: v.ID, AccessToken: access, RefreshToken: refresh, AccessExpiresAt: expires, RefreshExpiresAt: v.ExpiresAt}
}
func (s *Service) removeSessionGrants(id string) {
	for key, g := range s.grants {
		if g.identity.SessionID == id {
			delete(s.grants, key)
		}
	}
}

func (s *Service) Refresh(ctx context.Context, peer, token string) (AuthResult, error) {
	if !s.allow(s.now(), peer, "", false) {
		return AuthResult{}, ErrRateLimited
	}
	old, err := DigestToken(token)
	if err != nil {
		return AuthResult{}, ErrUnauthenticated
	}
	access, refresh, ad, rd, err := newCredentials()
	if err != nil || rd == old {
		return AuthResult{}, ErrUnavailable
	}
	if !s.reserveGrant(ad) {
		return AuthResult{}, ErrUnavailable
	}
	defer s.unreserveGrant(ad)
	before, err := s.repo.SessionByRefreshDigest(ctx, old)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrUnauthenticated) {
			return AuthResult{}, ErrUnauthenticated
		}
		return AuthResult{}, ErrUnavailable
	}
	if !sessionActive(before, s.now()) || !digestEqual(before.RefreshDigest, old) {
		return AuthResult{}, ErrUnauthenticated
	}
	// The lookup identifies the exact session only. RotateRefresh below
	// atomically validates the old digest against persisted state, even if
	// another process rotated or revoked it while we were waiting.
	release, ok := s.acquireSession(ctx, before.ID)
	if !ok {
		return AuthResult{}, ErrUnavailable
	}
	defer release()
	profile, err := s.Profile(ctx, before.AccountID)
	if err != nil {
		return AuthResult{}, err
	}
	now := s.now()
	if !sessionActive(before, now) {
		return AuthResult{}, ErrUnauthenticated
	}
	v, err := s.repo.RotateRefresh(ctx, old, rd, now, now.Add(s.opts.RefreshTTL))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrUnauthenticated) {
			return AuthResult{}, ErrUnauthenticated
		}
		return AuthResult{}, ErrUnavailable
	}
	if v.ID != before.ID || v.AccountID != before.AccountID || !sessionActive(v, now) || !digestEqual(v.RefreshDigest, rd) {
		return AuthResult{}, ErrUnavailable
	}
	return s.installGrant(now, profile, v, access, refresh, ad), nil
}

// authenticateSession holds the exact session turn, never grantMu across SQL.
func (s *Service) authenticateSession(ctx context.Context, digest [sha256.Size]byte, sessionID string) (accessGrant, error) {
	s.grantMu.RLock()
	g, ok := s.grants[digest]
	s.grantMu.RUnlock()
	if !ok || g.identity.SessionID != sessionID {
		return accessGrant{}, ErrUnauthenticated
	}
	now := s.now()
	if !now.Before(g.expiresAt) {
		s.invalidateGrant(digest, g)
		return accessGrant{}, ErrUnauthenticated
	}
	v, err := s.repo.SessionByID(ctx, g.identity.SessionID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrUnauthenticated) {
			s.invalidateGrant(digest, g)
			return accessGrant{}, ErrUnauthenticated
		}
		return accessGrant{}, ErrUnavailable
	}
	if ctx.Err() != nil {
		return accessGrant{}, ErrUnavailable
	}
	now = s.now()
	if !sessionActive(v, now) || !now.Before(g.expiresAt) || v.ID != g.identity.SessionID || v.AccountID != g.identity.AccountID || !digestEqual(v.RefreshDigest, g.refreshDigest) {
		s.invalidateGrant(digest, g)
		return accessGrant{}, ErrUnauthenticated
	}
	// A grant can have been evicted by unrelated session issuance while
	// SQL was in flight. Never resurrect an evicted or changed grant.
	s.grantMu.RLock()
	current, exists := s.grants[digest]
	s.grantMu.RUnlock()
	if !exists || current != g {
		return accessGrant{}, ErrUnauthenticated
	}
	return g, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	id, _, err := s.AuthenticateProfile(ctx, token)
	return id, err
}

// AuthenticateProfile returns the immutable account/farm metadata captured
// at issue/refresh, only after checking the current persisted session.
// No TTL cache bypasses SessionByID, including post-gate revalidation.
func (s *Service) AuthenticateProfile(ctx context.Context, token string) (Identity, Profile, error) {
	digest, err := DigestToken(token)
	if err != nil {
		return Identity{}, Profile{}, ErrUnauthenticated
	}
	sessionID, ok := s.grantSession(digest)
	if !ok {
		return Identity{}, Profile{}, ErrUnauthenticated
	}
	release, ok := s.acquireSession(ctx, sessionID)
	if !ok {
		return Identity{}, Profile{}, ErrUnavailable
	}
	defer release()
	g, err := s.authenticateSession(ctx, digest, sessionID)
	return g.identity, g.profile, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.LogoutIdentity(ctx, token)
	return err
}

// LogoutIdentity returns only the identity whose session was successfully revoked.
// Same-session authentication and refresh/rotation are serialized through revoke.
func (s *Service) LogoutIdentity(ctx context.Context, token string) (Identity, error) {
	digest, err := DigestToken(token)
	if err != nil {
		return Identity{}, ErrUnauthenticated
	}
	sessionID, ok := s.grantSession(digest)
	if !ok {
		return Identity{}, ErrUnauthenticated
	}
	release, ok := s.acquireSession(ctx, sessionID)
	if !ok {
		return Identity{}, ErrUnavailable
	}
	defer release()
	g, err := s.authenticateSession(ctx, digest, sessionID)
	if err != nil {
		return Identity{}, err
	}
	id := g.identity
	if err = s.repo.RevokeSession(ctx, id.AccountID, id.SessionID, s.now()); err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrUnauthenticated) || errors.Is(err, storage.ErrForbidden) {
			s.invalidateGrant(digest, g)
			return Identity{}, ErrUnauthenticated
		}
		return Identity{}, ErrUnavailable
	}
	s.grantMu.Lock()
	s.removeSessionGrants(id.SessionID)
	s.grantMu.Unlock()
	return id, nil
}
