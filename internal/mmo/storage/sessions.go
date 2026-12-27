package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func validRefreshDigest(d [32]byte) bool {
	return d != [32]byte{}
}

func validateNewSession(s Session) error {
	if !validUUID(s.ID) || !validUUID(s.AccountID) || !validRefreshDigest(s.RefreshDigest) ||
		s.CreatedAt.IsZero() || s.ExpiresAt.IsZero() || !s.ExpiresAt.After(s.CreatedAt) || s.RevokedAt != nil {
		return ErrInvalid
	}
	return nil
}

const sessionColumns = "session_id::TEXT, account_id::TEXT, refresh_digest, created_at, expires_at, revoked_at"

func scanSession(row accountRowScanner) (Session, error) {
	var s Session
	var digest []byte
	var revoked sql.NullTime
	if err := row.Scan(&s.ID, &s.AccountID, &digest, &s.CreatedAt, &s.ExpiresAt, &revoked); err != nil {
		return Session{}, dbError(err)
	}
	if len(digest) != len(s.RefreshDigest) {
		return Session{}, ErrInvalid
	}
	copy(s.RefreshDigest[:], digest)
	s.CreatedAt, s.ExpiresAt = s.CreatedAt.UTC(), s.ExpiresAt.UTC()
	if revoked.Valid {
		v := revoked.Time.UTC()
		s.RevokedAt = &v
	}
	return s, nil
}

func (p *Postgres) CreateSession(ctx context.Context, s Session) error {
	if p == nil || p.db == nil || ctx == nil {
		return ErrInvalid
	}
	if err := validateNewSession(s); err != nil {
		return err
	}
	_, err := p.db.ExecContext(ctx, `
INSERT INTO sessions (session_id, account_id, refresh_digest, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5)`, s.ID, s.AccountID, s.RefreshDigest[:], s.CreatedAt.UTC(), s.ExpiresAt.UTC())
	return dbError(err)
}

func (p *Postgres) SessionByID(ctx context.Context, id string) (Session, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(id) {
		return Session{}, ErrInvalid
	}
	return scanSession(p.db.QueryRowContext(ctx, "SELECT "+sessionColumns+" FROM sessions WHERE session_id = $1", id))
}

// SessionByRefreshDigest is a read-only lookup for auth service preflight.
// Rotation itself still checks expiry/revocation atomically, so a concurrent
// refresh between profile read and rotation cannot be replayed.
func (p *Postgres) SessionByRefreshDigest(ctx context.Context, digest [32]byte) (Session, error) {
	if p == nil || p.db == nil || ctx == nil {
		return Session{}, ErrInvalid
	}
	if !validRefreshDigest(digest) {
		return Session{}, ErrUnauthenticated
	}
	s, e := scanSession(p.db.QueryRowContext(ctx, "SELECT "+sessionColumns+" FROM sessions WHERE refresh_digest=$1", digest[:]))
	if errors.Is(e, ErrNotFound) {
		return Session{}, ErrUnauthenticated
	}
	return s, e
}

// RotateRefresh consumes a live refresh digest and replaces it in exactly one
// atomic UPDATE. Concurrent attempts with the same old digest serialize under
// PostgreSQL row locks; only the winner can receive the returned session.
// A revoked, expired or already-consumed digest is indistinguishable.
func (p *Postgres) RotateRefresh(ctx context.Context, oldDigest, newDigest [32]byte, now, expiresAt time.Time) (Session, error) {
	if p == nil || p.db == nil || ctx == nil || !validRefreshDigest(oldDigest) ||
		!validRefreshDigest(newDigest) || oldDigest == newDigest || now.IsZero() ||
		expiresAt.IsZero() || !expiresAt.After(now) {
		return Session{}, ErrInvalid
	}
	row := p.db.QueryRowContext(ctx, `
UPDATE sessions
SET refresh_digest = $2, expires_at = $4
WHERE refresh_digest = $1 AND revoked_at IS NULL AND expires_at > $3 AND created_at <= $3
RETURNING `+sessionColumns, oldDigest[:], newDigest[:], now.UTC(), expiresAt.UTC())
	s, err := scanSession(row)
	if errors.Is(err, ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrUnauthenticated
	}
	return s, err
}

// RevokeSession is idempotent once the owning account's session is revoked.
// The owner test and update occur under one row lock; a concurrent rotation
// cannot restore a revoked session. Cross-account revocation is forbidden.
func (p *Postgres) RevokeSession(ctx context.Context, ownerID, sessionID string, now time.Time) error {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(sessionID) || now.IsZero() {
		return ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return dbError(err)
	}
	defer tx.Rollback()
	var existingOwner string
	var created time.Time
	var revoked sql.NullTime
	if err = tx.QueryRowContext(ctx, `
SELECT account_id::TEXT, created_at, revoked_at
FROM sessions WHERE session_id = $1 FOR UPDATE`, sessionID).Scan(&existingOwner, &created, &revoked); err != nil {
		return dbError(err)
	}
	if !strings.EqualFold(existingOwner, ownerID) {
		return ErrForbidden
	}
	if !revoked.Valid {
		if now.Before(created) {
			return ErrInvalid
		}
		if _, err = tx.ExecContext(ctx, "UPDATE sessions SET revoked_at = $2 WHERE session_id = $1", sessionID, now.UTC()); err != nil {
			return dbError(err)
		}
	}
	return dbError(tx.Commit())
}
