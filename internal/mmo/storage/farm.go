package storage

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

func (p *Postgres) GetFarm(ctx context.Context, ownerID, farmID string) (Snapshot, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return Snapshot{}, ErrInvalid
	}
	v, err := p.readCanonical(ctx, "farm_id=$1 AND owner_id=$2", farmID, ownerID)
	if errors.Is(err, ErrNotFound) {
		return Snapshot{}, ErrForbidden
	}
	return v, err
}
func (p *Postgres) FarmByOwner(ctx context.Context, ownerID string) (Snapshot, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) {
		return Snapshot{}, ErrInvalid
	}
	return p.readCanonical(ctx, "owner_id=$1", ownerID)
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

// lockReceiptGate is shared by mutations and trusted pending-action probes.
// Caller holds the transaction until the receipt or current row is resolved.
// No reconstruction, clock observation or writes take place here.
func lockReceiptGate(ctx context.Context, tx *sql.Tx, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte) (farmHeader, *Receipt, error) {
	h, err := scanFarmHeader(tx.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 FOR UPDATE", farmID, ownerID))
	if errors.Is(err, ErrNotFound) {
		return farmHeader{}, nil, ErrForbidden
	}
	if err != nil {
		return farmHeader{}, nil, err
	}
	var prior Receipt
	var hash []byte
	err = tx.QueryRowContext(ctx, "SELECT request_id,request_hash,base_revision,result_revision,response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", farmID, requestID).Scan(&prior.RequestID, &hash, &prior.BaseRevision, &prior.Revision, &prior.Response)
	if err == nil {
		if len(hash) != len(requestHash) || subtle.ConstantTimeCompare(hash, requestHash[:]) != 1 || prior.BaseRevision != expectedRevision {
			return farmHeader{}, nil, ErrRequestConflict
		}
		if prior.BaseRevision < 0 || prior.BaseRevision == math.MaxInt64 || prior.Revision != prior.BaseRevision+1 || len(prior.Response) == 0 || len(prior.Response) > ResponseLimit {
			return farmHeader{}, nil, ErrUnavailable
		}
		prior.Response = bytes.Clone(prior.Response)
		prior.Replayed = true
		return h, &prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return farmHeader{}, nil, dbError(err)
	}
	if h.Revision != expectedRevision {
		return farmHeader{}, nil, ErrStaleRevision
	}
	if h.Revision == math.MaxInt64 {
		return farmHeader{}, nil, ErrConflict
	}
	return h, nil, nil
}

// Apply serializes commands per owned farm. Ownership precedes receipt
// lookup. A committed receipt is checked before the expected revision: a
// retry whose first response was lost still succeeds after later commands.
// The callback runs inside the row lock and must not make external writes.
func (p *Postgres) Apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, mutate Mutator) (Receipt, error) {
	return p.apply(ctx, ownerID, farmID, requestID, expectedRevision, requestHash, nil, mutate)
}

func (p *Postgres) apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, mutate Mutator) (Receipt, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) || !validRequest(requestID) || expectedRevision < 0 || mutate == nil {
		return Receipt{}, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, dbError(err)
	}
	defer tx.Rollback()
	h, prior, err := lockReceiptGate(ctx, tx, ownerID, farmID, requestID, expectedRevision, requestHash)
	if err != nil {
		return Receipt{}, err
	}
	if prior != nil {
		if err = tx.Commit(); err != nil {
			return Receipt{}, dbError(err)
		}
		return *prior, nil
	}
	current, deadline := h.Snapshot, h.deadline
	// Receipt and CAS have already been checked. Time is observed only for a
	// new action, while the owned farm row is locked. A replay never consults
	// the clock and cannot extend a recovery deadline.
	var gate time.Time
	if cooldown != nil {
		gate = cooldown.Now().UTC()
		if gate.IsZero() || gate.Before(current.LastSimulatedAt) {
			return Receipt{}, ErrClockBackwards
		}
		if deadline.Valid && gate.Before(deadline.Time) {
			return Receipt{}, &ActionCooldownError{RetryAt: deadline.Time.UTC()}
		}
	}
	// Receipt/CAS/cooldown precede potentially expensive canonical reconstruction.
	current, before, err := p.loadCanonical(ctx, tx, h)
	if err != nil {
		return Receipt{}, err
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
	if h.layout == layoutEconomy {
		// Split trusted domain output, not client dirty IDs. All validation and
		// writes are still rollback-able before the final clock observation.
		projected, e := p.splitCanonical(next)
		if e != nil {
			return Receipt{}, e
		}
		if e = updateProjection(ctx, tx, h, requestID, before, projected); e != nil {
			return Receipt{}, e
		}
	}
	var nextAt time.Time
	if cooldown != nil {
		after := cooldown.Now().UTC()
		if after.IsZero() || after.Before(gate) || after.Before(next.LastSimulatedAt) {
			return Receipt{}, ErrClockBackwards
		}
		nextAt = ceilPostgresMicros(after.Add(cooldown.Recovery))
	}
	var result sql.Result
	if h.layout == layoutEconomy {
		if cooldown == nil {
			result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3 WHERE farm_id=$4 AND owner_id=$5 AND revision=$6 AND storage_schema_version=2", next.SchemaVersion, next.Revision, next.LastSimulatedAt, farmID, ownerID, current.Revision)
		} else {
			result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,next_action_not_before=$7 WHERE farm_id=$4 AND owner_id=$5 AND revision=$6 AND storage_schema_version=2", next.SchemaVersion, next.Revision, next.LastSimulatedAt, farmID, ownerID, current.Revision, nextAt)
		}
	} else if cooldown == nil {
		result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,snapshot=$4 WHERE farm_id=$5 AND owner_id=$6 AND revision=$7 AND storage_schema_version=1", next.SchemaVersion, next.Revision, next.LastSimulatedAt, data, farmID, ownerID, current.Revision)
	} else {
		result, err = tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,snapshot=$4,next_action_not_before=$8 WHERE farm_id=$5 AND owner_id=$6 AND revision=$7 AND storage_schema_version=1", next.SchemaVersion, next.Revision, next.LastSimulatedAt, data, farmID, ownerID, current.Revision, nextAt)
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
