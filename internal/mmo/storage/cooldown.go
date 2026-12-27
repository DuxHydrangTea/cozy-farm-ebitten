package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const MaxActionRecovery = 400 * time.Millisecond

var (
	ErrActionCooldown = errors.New("farm action recovery active")
	ErrClockBackwards = errors.New("server clock moved backwards")
)

// ActionCooldownError supplies a trusted UTC retry deadline. Its message is
// intentionally generic; callers can use errors.As and a structured DTO.
type ActionCooldownError struct {
	RetryAt time.Time
}

func (e *ActionCooldownError) Error() string { return ErrActionCooldown.Error() }
func (e *ActionCooldownError) Unwrap() error { return ErrActionCooldown }

// CooldownPolicy is server-only metadata, never decoded from a client.
// Now must be a nonblocking trusted observation and must not touch storage.
// Recovery is the remaining native swing recovery after scheduled impact;
// the actor also keeps its in-process monotonic recovery after commit.
type CooldownPolicy struct {
	Now      func() time.Time
	Recovery time.Duration
}

// CadenceRepository is the narrow MMO tool-impact extension. Existing
// farm adapters, sync and non-tool commands retain their original contract.
type CadenceRepository interface {
	ApplyWithCooldown(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, policy CooldownPolicy, mutate Mutator) (Receipt, error)
	NextActionNotBefore(ctx context.Context, ownerID, farmID string) (time.Time, error)
}

var _ CadenceRepository = (*Postgres)(nil)

// ApplyWithCooldown uses the same owner/receipt/CAS transaction as Apply.
// A committed retry precedes the cooldown check and never invokes Now or
// mutate. Failed commands, canceled mutations and stale revisions cannot
// consume recovery. The legacy Apply remains only for sync/non-tool callers;
// authoritative M2 transport must route all tool impacts through this method.
func (p *Postgres) ApplyWithCooldown(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, policy CooldownPolicy, mutate Mutator) (Receipt, error) {
	if policy.Now == nil || policy.Recovery <= 0 || policy.Recovery > MaxActionRecovery {
		return Receipt{}, ErrInvalid
	}
	return p.apply(ctx, ownerID, farmID, requestID, expectedRevision, requestHash, &policy, mutate)
}

// NextActionNotBefore reads only the owned farm's durable recovery metadata.
// A NULL deadline on a migrated/new farm is represented by zero time. This
// is advisory for admission; ApplyWithCooldown rechecks under the row lock.
func (p *Postgres) NextActionNotBefore(ctx context.Context, ownerID, farmID string) (time.Time, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return time.Time{}, ErrInvalid
	}
	var deadline sql.NullTime
	err := p.db.QueryRowContext(ctx, "SELECT next_action_not_before FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID).Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrForbidden
	}
	if err != nil {
		return time.Time{}, dbError(err)
	}
	if !deadline.Valid {
		return time.Time{}, nil
	}
	return deadline.Time.UTC(), nil
}

// PostgreSQL timestamptz has microsecond precision. Round upward so a
// sub-microsecond server deadline is never made early by serialization.
func ceilPostgresMicros(t time.Time) time.Time {
	t = t.UTC()
	u := t.Truncate(time.Microsecond)
	if u.Before(t) {
		u = u.Add(time.Microsecond)
	}
	return u
}
