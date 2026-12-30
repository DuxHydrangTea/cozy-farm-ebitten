package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"crypto/subtle"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const farmMetadataColumns = "farm_id::text, owner_id::text, schema_version, revision, last_simulated_at"
const farmColumns = farmMetadataColumns + ", snapshot"

type scanner interface{ Scan(...any) error }

func scanSnapshot(row scanner) (Snapshot, error) {
	var v Snapshot
	err := row.Scan(&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt, &v.Data)
	if err != nil {
		return Snapshot{}, dbError(err)
	}
	v.LastSimulatedAt = v.LastSimulatedAt.UTC()
	if err = validateSnapshot(v); err != nil {
		return Snapshot{}, ErrUnavailable
	}
	v.Data = bytes.Clone(v.Data)
	return v, nil
}
func (p *Postgres) GetFarm(ctx context.Context, ownerID, farmID string) (Snapshot, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return Snapshot{}, ErrInvalid
	}
	return p.getFarmRelationalAware(ctx, false, ownerID, farmID)
}
func (p *Postgres) FarmByOwner(ctx context.Context, ownerID string) (Snapshot, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) {
		return Snapshot{}, ErrInvalid
	}
	return p.getFarmRelationalAware(ctx, true, ownerID, "")
}

// FarmIDByOwner is the metadata-only ownership lookup for authentication.
// The owner ID must come from the authenticated account, never the client.
// It avoids selecting, validating, or copying the potentially large snapshot.
func (p *Postgres) FarmIDByOwner(ctx context.Context, ownerID string) (string, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) {
		return "", ErrInvalid
	}
	var farmID string
	if err := p.db.QueryRowContext(ctx, "SELECT farm_id::text FROM farms WHERE owner_id=$1", ownerID).Scan(&farmID); err != nil {
		return "", dbError(err)
	}
	if !validUUID(farmID) {
		return "", ErrUnavailable
	}
	return farmID, nil
}

func validRequest(id string) bool {
	return len(id) > 0 && len(id) <= RequestIDLimit && utf8.ValidString(id) && strings.TrimSpace(id) == id && !strings.ContainsRune(id, '\x00')
}

// FarmCommandMetadata is the durable identity, revision and clock observed
// while holding the owned farm row lock. It is deliberately NOT a Snapshot:
// there are no bytes to accidentally pass to a domain decoder or mutator.
type FarmCommandMetadata struct {
	FarmID, OwnerID string
	SchemaVersion   int
	Revision        int64
	LastSimulatedAt time.Time
}

func (m FarmCommandMetadata) valid() bool {
	return validUUID(m.FarmID) && validUUID(m.OwnerID) && m.SchemaVersion > 0 &&
		int64(m.SchemaVersion) <= math.MaxInt32 && m.Revision >= 0 && !m.LastSimulatedAt.IsZero()
}

// FarmCommandProber is an optional, read-only extension for trusted callers
// that already have validated state at the exact revision and only need a
// durable receipt/CAS/cooldown check. A nil receipt and nil error mean no
// receipt exists and the supplied check passed under the row lock. A replay
// bypasses the check and the clock. Nothing is written or reserved in the DB;
// any later mutation still has to pass Apply/ApplyWithCooldown. The callback
// must not perform external writes or call back into storage.
type FarmCommandProber interface {
	ProbeFarmCommand(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, check func(FarmCommandMetadata) error) (*Receipt, error)
}

var _ FarmCommandProber = (*Postgres)(nil)

func (p *Postgres) validCommand(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, cooldown *CooldownPolicy) bool {
	return p != nil && p.db != nil && ctx != nil && validUUID(ownerID) && validUUID(farmID) &&
		validRequest(requestID) && expectedRevision >= 0 &&
		(cooldown == nil || cooldown.Now != nil && cooldown.Recovery > 0 && cooldown.Recovery <= MaxActionRecovery)
}

// lockFarmCommand is shared by read-only probes and durable mutations. The
// lock and receipt read are separate statements on purpose: under READ
// COMMITTED, a retry waiting on the farm lock must observe the first
// transaction's newly committed receipt, not the lock statement's snapshot.
// No large farm snapshot is selected before the receipt, CAS and cooldown.
func lockFarmCommand(ctx context.Context, tx *sql.Tx, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy) (FarmCommandMetadata, *Receipt, time.Time, error) {
	var m FarmCommandMetadata
	var deadline sql.NullTime
	var err error
	if cooldown == nil {
		err = tx.QueryRowContext(ctx, "SELECT "+farmMetadataColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 FOR UPDATE", farmID, ownerID).
			Scan(&m.FarmID, &m.OwnerID, &m.SchemaVersion, &m.Revision, &m.LastSimulatedAt)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT "+farmMetadataColumns+", next_action_not_before FROM farms WHERE farm_id=$1 AND owner_id=$2 FOR UPDATE", farmID, ownerID).
			Scan(&m.FarmID, &m.OwnerID, &m.SchemaVersion, &m.Revision, &m.LastSimulatedAt, &deadline)
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return FarmCommandMetadata{}, nil, time.Time{}, ErrForbidden
	case err != nil:
		return FarmCommandMetadata{}, nil, time.Time{}, dbError(err)
	case !m.valid():
		return FarmCommandMetadata{}, nil, time.Time{}, ErrUnavailable
	}
	m.LastSimulatedAt = m.LastSimulatedAt.UTC()
	var prior Receipt
	var hash []byte
	err = tx.QueryRowContext(ctx, "SELECT request_id,request_hash,base_revision,result_revision,response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", farmID, requestID).Scan(&prior.RequestID, &hash, &prior.BaseRevision, &prior.Revision, &prior.Response)
	if err == nil {
		if len(hash) != len(requestHash) || subtle.ConstantTimeCompare(hash, requestHash[:]) != 1 || prior.BaseRevision != expectedRevision {
			return FarmCommandMetadata{}, nil, time.Time{}, ErrRequestConflict
		}
		if prior.BaseRevision < 0 || prior.BaseRevision == math.MaxInt64 || prior.Revision != prior.BaseRevision+1 || len(prior.Response) == 0 || len(prior.Response) > ResponseLimit {
			return FarmCommandMetadata{}, nil, time.Time{}, ErrUnavailable
		}
		prior.Response = bytes.Clone(prior.Response)
		prior.Replayed = true
		return m, &prior, time.Time{}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return FarmCommandMetadata{}, nil, time.Time{}, dbError(err)
	}
	if m.Revision != expectedRevision {
		return FarmCommandMetadata{}, nil, time.Time{}, ErrStaleRevision
	}
	if m.Revision == math.MaxInt64 {
		return FarmCommandMetadata{}, nil, time.Time{}, ErrConflict
	}
	// A committed retry never consults the clock and cannot extend recovery.
	var gate time.Time
	if cooldown != nil {
		gate = cooldown.Now().UTC()
		if gate.IsZero() || gate.Before(m.LastSimulatedAt) {
			return FarmCommandMetadata{}, nil, time.Time{}, ErrClockBackwards
		}
		if deadline.Valid && gate.Before(deadline.Time) {
			return FarmCommandMetadata{}, nil, time.Time{}, &ActionCooldownError{RetryAt: deadline.Time.UTC()}
		}
	}
	return m, nil, gate, nil
}

func (p *Postgres) ProbeFarmCommand(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, check func(FarmCommandMetadata) error) (*Receipt, error) {
	if !p.validCommand(ctx, ownerID, farmID, requestID, expectedRevision, cooldown) || check == nil {
		return nil, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, dbError(err)
	}
	defer tx.Rollback()
	m, prior, _, err := lockFarmCommand(ctx, tx, ownerID, farmID, requestID, expectedRevision, requestHash, cooldown)
	if err != nil {
		return nil, err
	}
	if prior == nil {
		if err = check(m); err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, dbError(err)
	}
	return prior, nil
}

// Apply serializes commands per owned farm. Ownership precedes receipt
// lookup. A committed receipt is checked before the expected revision: a
// retry whose first response was lost still succeeds after later commands.
// The callback runs inside the row lock and must not make external writes.
func (p *Postgres) Apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, mutate Mutator) (Receipt, error) {
	return p.apply(ctx, ownerID, farmID, requestID, expectedRevision, requestHash, nil, mutate)
}

func (p *Postgres) apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, mutate Mutator) (Receipt, error) {
	if !p.validCommand(ctx, ownerID, farmID, requestID, expectedRevision, cooldown) || mutate == nil {
		return Receipt{}, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, dbError(err)
	}
	defer tx.Rollback()
	m, prior, gate, err := lockFarmCommand(ctx, tx, ownerID, farmID, requestID, expectedRevision, requestHash, cooldown)
	if err != nil {
		return Receipt{}, err
	}
	if prior != nil {
		// No writes needed for a replay; commit closes row lock cleanly.
		if err = tx.Commit(); err != nil {
			return Receipt{}, dbError(err)
		}
		return *prior, nil
	}
	// Only now fetch and validate the persisted state under the SAME row lock.
	// The explicit owner/revision predicate is defense in depth. A missing
	// row at this point would violate the locked-read invariant.
	current := Snapshot{FarmID: m.FarmID, OwnerID: m.OwnerID, SchemaVersion: m.SchemaVersion, Revision: m.Revision, LastSimulatedAt: m.LastSimulatedAt}
	hasRel := p.hasRelationalSchema(ctx, tx)
	if !hasRel {
		err = tx.QueryRowContext(ctx, "SELECT snapshot FROM farms WHERE farm_id=$1 AND owner_id=$2 AND revision=$3", farmID, ownerID, m.Revision).Scan(&current.Data)
		if errors.Is(err, sql.ErrNoRows) {
			return Receipt{}, ErrUnavailable
		}
		if err != nil {
			return Receipt{}, dbError(err)
		}
		if err = validateSnapshot(current); err != nil {
			return Receipt{}, ErrUnavailable
		}
	} else {
		h, loadErr := scanRelationalHeader(tx.QueryRowContext(ctx, "SELECT "+relationalHeaderColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 AND revision=$3", farmID, ownerID, m.Revision))
		if loadErr != nil {
			return Receipt{}, ErrUnavailable
		}
		if h.format == farmFormatLegacySnapshot {
			current.Data = bytes.Clone(h.snapshot)
			if err = validateSnapshot(current); err != nil {
				return Receipt{}, ErrUnavailable
			}
		} else {
			tiles, objects, childErr := loadRelationalChildrenTx(ctx, tx, farmID)
			if childErr != nil {
				return Receipt{}, childErr
			}
			state, asmErr := assembleValidatedRelationalState(h, tiles, objects)
			if asmErr != nil {
				return Receipt{}, asmErr
			}
			raw, marshalErr := json.Marshal(state)
			if marshalErr != nil || len(raw) == 0 || len(raw) > SnapshotLimit {
				return Receipt{}, ErrUnavailable
			}
			current.Data = raw
		}
	}
	working := current
	working.Data = bytes.Clone(current.Data)
	next, response, err := mutate(working)
	if err != nil {
		return Receipt{}, err
	}
	if err = ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if next.FarmID != current.FarmID || next.OwnerID != current.OwnerID || next.Revision != current.Revision || next.SchemaVersion < current.SchemaVersion || next.LastSimulatedAt.Before(current.LastSimulatedAt) || len(response) == 0 || len(response) > ResponseLimit {
		return Receipt{}, ErrInvalid
	}
	next.Revision = current.Revision + 1
	next.LastSimulatedAt = next.LastSimulatedAt.UTC()
	if err = validateSnapshot(next); err != nil {
		return Receipt{}, err
	}
	data, reply := bytes.Clone(next.Data), bytes.Clone(response)
	var nextAt time.Time
	if cooldown != nil {
		after := cooldown.Now().UTC()
		if after.IsZero() || after.Before(gate) || after.Before(next.LastSimulatedAt) {
			return Receipt{}, ErrClockBackwards
		}
		nextAt = ceilPostgresMicros(after.Add(cooldown.Recovery))
	}
	if hasRel {
		if nextState, ok := tryDecodePlayableV12(data, next.SchemaVersion, next.LastSimulatedAt); ok {
			next.Data = data
			if err = writeFullRelationalFarmTx(ctx, tx, next, nextState, true); err != nil {
				return Receipt{}, err
			}
			if cooldown != nil {
				if _, err = tx.ExecContext(ctx, "UPDATE farms SET next_action_not_before=$1 WHERE farm_id=$2 AND owner_id=$3 AND revision=$4", nextAt, farmID, ownerID, next.Revision); err != nil {
					return Receipt{}, dbError(err)
				}
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO farm_command_receipts(farm_id,request_id,request_hash,base_revision,result_revision,response) VALUES($1,$2,$3,$4,$5,$6)", farmID, requestID, requestHash[:], current.Revision, next.Revision, reply)
			if err != nil {
				return Receipt{}, dbError(err)
			}
			if err = tx.Commit(); err != nil {
				return Receipt{}, dbError(err)
			}
			return Receipt{RequestID: requestID, BaseRevision: current.Revision, Revision: next.Revision, Response: bytes.Clone(reply)}, nil
		}
	}
	var result sql.Result
	if cooldown == nil {
		// Synchronization and non-tool commands do not consume or clear recovery.
		result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,snapshot=$4 WHERE farm_id=$5 AND owner_id=$6 AND revision=$7", next.SchemaVersion, next.Revision, next.LastSimulatedAt, data, farmID, ownerID, current.Revision)
	} else {
		// Same row update and transaction as snapshot, revision and receipt.
		result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,snapshot=$4,next_action_not_before=$8 WHERE farm_id=$5 AND owner_id=$6 AND revision=$7", next.SchemaVersion, next.Revision, next.LastSimulatedAt, data, farmID, ownerID, current.Revision, nextAt)
	}
	if err != nil {
		return Receipt{}, dbError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Receipt{}, ErrUnavailable
	}
	if n != 1 {
		return Receipt{}, ErrStaleRevision
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO farm_command_receipts(farm_id,request_id,request_hash,base_revision,result_revision,response) VALUES($1,$2,$3,$4,$5,$6)", farmID, requestID, requestHash[:], current.Revision, next.Revision, reply)
	if err != nil {
		return Receipt{}, dbError(err)
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, dbError(err)
	}
	return Receipt{RequestID: requestID, BaseRevision: current.Revision, Revision: next.Revision, Response: bytes.Clone(reply)}, nil
}
