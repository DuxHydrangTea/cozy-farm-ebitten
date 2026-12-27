package storage

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/mmo/perf"
)

const farmColumns = "farm_id::text, owner_id::text, schema_version, revision, last_simulated_at, snapshot"

type scanner interface{ Scan(...any) error }

func scanSnapshot(ctx context.Context, row scanner) (Snapshot, error) {
	var v Snapshot
	err := row.Scan(&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt, &v.Data)
	if err != nil {
		return Snapshot{}, dbError(err)
	}
	v.LastSimulatedAt = v.LastSimulatedAt.UTC()
	finish := perf.Start(ctx, perf.StorageSnapshotValidate)
	err = validateSnapshot(v)
	finish()
	if err != nil {
		return Snapshot{}, ErrUnavailable
	}
	finish = perf.Start(ctx, perf.StorageSnapshotCopy)
	v.Data = bytes.Clone(v.Data)
	finish()
	return v, nil
}
func (p *Postgres) GetFarm(ctx context.Context, ownerID, farmID string) (Snapshot, error) {
	if p == nil || p.db == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return Snapshot{}, ErrInvalid
	}
	defer perf.Start(ctx, perf.StorageGetFarm)()
	defer perf.SamplePool(ctx, p.db)
	finish := perf.Start(ctx, perf.StorageGetFarmLookup)
	v, err := scanSnapshot(ctx, p.db.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID))
	finish()
	if errors.Is(err, ErrNotFound) {
		return Snapshot{}, ErrForbidden
	}
	return v, err
}
func (p *Postgres) FarmByOwner(ctx context.Context, ownerID string) (Snapshot, error) {
	if p == nil || p.db == nil || !validUUID(ownerID) {
		return Snapshot{}, ErrInvalid
	}
	return scanSnapshot(ctx, p.db.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE owner_id=$1", ownerID))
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

// Apply serializes commands per owned farm. Ownership precedes receipt
// lookup. A committed receipt is checked before the expected revision: a
// retry whose first response was lost still succeeds after later commands.
// The callback runs inside the row lock and must not make external writes.
func (p *Postgres) Apply(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, mutate Mutator) (Receipt, error) {
	if p == nil || p.db == nil || !validUUID(ownerID) || !validUUID(farmID) || !validRequest(requestID) || expectedRevision < 0 || mutate == nil {
		return Receipt{}, ErrInvalid
	}
	defer perf.Start(ctx, perf.StorageApply)()
	defer perf.SamplePool(ctx, p.db)
	finish := perf.Start(ctx, perf.StorageBegin)
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	finish()
	if err != nil {
		return Receipt{}, dbError(err)
	}
	defer tx.Rollback()
	finish = perf.Start(ctx, perf.StorageRowLock)
	current, err := scanSnapshot(ctx, tx.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 FOR UPDATE", farmID, ownerID))
	finish()
	if errors.Is(err, ErrNotFound) {
		return Receipt{}, ErrForbidden
	}
	if err != nil {
		return Receipt{}, err
	}
	var prior Receipt
	var hash []byte
	finish = perf.Start(ctx, perf.StorageReceiptLookup)
	err = tx.QueryRowContext(ctx, "SELECT request_id,request_hash,base_revision,result_revision,response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", farmID, requestID).Scan(&prior.RequestID, &hash, &prior.BaseRevision, &prior.Revision, &prior.Response)
	finish()
	if err == nil {
		if len(hash) != len(requestHash) || subtle.ConstantTimeCompare(hash, requestHash[:]) != 1 || prior.BaseRevision != expectedRevision {
			return Receipt{}, ErrRequestConflict
		}
		if prior.BaseRevision < 0 || prior.BaseRevision == math.MaxInt64 || prior.Revision != prior.BaseRevision+1 || len(prior.Response) == 0 || len(prior.Response) > ResponseLimit {
			return Receipt{}, ErrUnavailable
		}
		// No writes needed for a replay; commit closes row lock cleanly.
		finish = perf.Start(ctx, perf.StorageCommit)
		err = tx.Commit()
		finish()
		if err != nil {
			return Receipt{}, dbError(err)
		}
		prior.Response = bytes.Clone(prior.Response)
		prior.Replayed = true
		return prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, dbError(err)
	}
	if current.Revision != expectedRevision {
		return Receipt{}, ErrStaleRevision
	}
	if current.Revision == math.MaxInt64 {
		return Receipt{}, ErrConflict
	}
	working := current
	finish = perf.Start(ctx, perf.StorageSnapshotCopy)
	working.Data = bytes.Clone(current.Data)
	finish()
	finish = perf.Start(ctx, perf.StorageMutate)
	next, response, err := mutate(working)
	finish()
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
	finish = perf.Start(ctx, perf.StorageSnapshotValidate)
	err = validateSnapshot(next)
	finish()
	if err != nil {
		return Receipt{}, err
	}
	finish = perf.Start(ctx, perf.StorageSnapshotCopy)
	data, reply := bytes.Clone(next.Data), bytes.Clone(response)
	finish()
	finish = perf.Start(ctx, perf.StorageSnapshotUpdate)
	result, err := tx.ExecContext(ctx, "UPDATE farms SET schema_version=$1,revision=$2,last_simulated_at=$3,snapshot=$4 WHERE farm_id=$5 AND owner_id=$6 AND revision=$7", next.SchemaVersion, next.Revision, next.LastSimulatedAt, data, farmID, ownerID, current.Revision)
	finish()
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
	finish = perf.Start(ctx, perf.StorageReceiptInsert)
	_, err = tx.ExecContext(ctx, "INSERT INTO farm_command_receipts(farm_id,request_id,request_hash,base_revision,result_revision,response) VALUES($1,$2,$3,$4,$5,$6)", farmID, requestID, requestHash[:], current.Revision, next.Revision, reply)
	finish()
	if err != nil {
		return Receipt{}, dbError(err)
	}
	finish = perf.Start(ctx, perf.StorageCommit)
	err = tx.Commit()
	finish()
	if err != nil {
		return Receipt{}, dbError(err)
	}
	return Receipt{RequestID: requestID, BaseRevision: current.Revision, Revision: next.Revision, Response: bytes.Clone(reply)}, nil
}
