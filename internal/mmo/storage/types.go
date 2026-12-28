// Package storage persists authoritative MMO state. It never interprets client
// requests as prices, currency, or game state. The domain mutator receives a
// detached snapshot after ownership, request replay, and revision checks.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"
)

const SnapshotLimit = 16 << 20
const ResponseLimit = 16 << 20
const RequestIDLimit = 128

var (
	ErrInvalid         = errors.New("invalid storage input")
	ErrNotFound        = errors.New("record not found")
	ErrForbidden       = errors.New("record not owned")
	ErrConflict        = errors.New("record conflict")
	ErrStaleRevision   = errors.New("stale farm revision")
	ErrRequestConflict = errors.New("request ID reused with different command")
	ErrUnauthenticated = errors.New("invalid or expired session")
	ErrUnavailable     = errors.New("storage unavailable")
)

type Account struct {
	ID, Username, UsernameNorm string
	PasswordHash               string `json:"-"`
	CreatedAt                  time.Time
}
type Session struct {
	ID, AccountID        string
	RefreshDigest        [32]byte `json:"-"`
	CreatedAt, ExpiresAt time.Time
	RevokedAt            *time.Time
}

// RepresentationFingerprint identifies the exact currently read storage rows.
// A zero value denotes the legacy single BYTEA representation. Nonzero
// values must be minted from the same coherent read as the validated snapshot,
// not copied from a previous revision or derived from client bytes.
type RepresentationFingerprint struct {
	Layout, Codec, Framing uint16
	Rows                   uint32
	Size                   int64
	Digest                 [32]byte
}

const MaxRepresentationRows = 1 << 16
const MaxRepresentationBytes = 64 << 20

func (v RepresentationFingerprint) Valid() bool {
	return v.Layout == 2 && (v.Codec == 1 || v.Codec == 2) && v.Framing == 1 &&
		v.Rows > 0 && v.Rows <= MaxRepresentationRows &&
		v.Size > 0 && v.Size <= MaxRepresentationBytes &&
		v.Digest != ([32]byte{})
}

type Snapshot struct {
	FarmID, OwnerID string
	SchemaVersion   int
	Revision        int64
	LastSimulatedAt time.Time
	Data            []byte
	Representation  RepresentationFingerprint `json:"-"`
}
type Receipt struct {
	RequestID              string
	BaseRevision, Revision int64
	Response               []byte
	Replayed               bool
}

// Mutator must be deterministic and perform no external side effects. It may
// use the server-observed clock carried by its closure, never client time.
// Return the next durable snapshot and complete immutable response bytes.
// Storage owns identity and revision: the returned snapshot must retain the
// input owner/farm and revision; storage advances the revision itself.
type Mutator func(Snapshot) (Snapshot, []byte, error)

type AccountRepository interface {
	CreateAccountAndFarm(context.Context, Account, Snapshot) error
	AccountByUsername(context.Context, string) (Account, error)
	AccountByID(context.Context, string) (Account, error)
}
type SessionRepository interface {
	CreateSession(context.Context, Session) error
	SessionByID(context.Context, string) (Session, error)
	SessionByRefreshDigest(context.Context, [32]byte) (Session, error)
	RotateRefresh(ctx context.Context, oldDigest, newDigest [32]byte, now, expiresAt time.Time) (Session, error)
	RevokeSession(ctx context.Context, ownerID, sessionID string, now time.Time) error
}

// FarmIdentityRepository is a narrow metadata-only lookup for auth/profile
// callers. Kept separate from FarmRepository so existing domain adapters need
// not implement an unrelated metadata method.
type FarmIdentityRepository interface {
	FarmIDByOwner(ctx context.Context, ownerID string) (string, error)
}

type FarmRepository interface {
	GetFarm(ctx context.Context, ownerID, farmID string) (Snapshot, error)
	FarmByOwner(ctx context.Context, ownerID string) (Snapshot, error)
	Apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, mutate Mutator) (Receipt, error)
}
type Repository interface {
	AccountRepository
	SessionRepository
	FarmRepository
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range []byte(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return s != "00000000-0000-0000-0000-000000000000"
}

func validateSnapshot(v Snapshot) error {
	if !validUUID(v.FarmID) || !validUUID(v.OwnerID) || v.SchemaVersion <= 0 || int64(v.SchemaVersion) > math.MaxInt32 || v.Revision < 0 || v.LastSimulatedAt.IsZero() || len(v.Data) == 0 || len(v.Data) > SnapshotLimit || !json.Valid(v.Data) {
		return ErrInvalid
	}
	return nil
}
