package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"time"
)

const maxSeedImportIDBytes = 128
const maxSeedFarmNameBytes = 128
const seedImportSnapshotSchema = 12

// SeedImportReceipt is the immutable operator import identity and evidence.
// Replayed is an ephemeral return flag, never persisted. The digests cover
// the exact source bytes and the exact snapshot bytes originally committed.
type SeedImportReceipt struct {
	ImportID, UsernameNorm, FarmName, AccountID, FarmID string
	SourceVersion                                       int
	SourceSHA256, SnapshotSHA256                        [32]byte
	ImportedAt                                          time.Time
	Replayed                                            bool
}

const seedReceiptColumns = "import_id, username_norm, farm_name, account_id::TEXT, farm_id::TEXT, source_version, source_sha256, snapshot_sha256, imported_at"

func scanSeedImportReceipt(row accountRowScanner) (SeedImportReceipt, error) {
	var r SeedImportReceipt
	var source, snapshot []byte
	if err := row.Scan(&r.ImportID, &r.UsernameNorm, &r.FarmName, &r.AccountID, &r.FarmID,
		&r.SourceVersion, &source, &snapshot, &r.ImportedAt); err != nil {
		return SeedImportReceipt{}, dbError(err)
	}
	if len(source) != sha256.Size || len(snapshot) != sha256.Size {
		return SeedImportReceipt{}, ErrInvalid
	}
	copy(r.SourceSHA256[:], source)
	copy(r.SnapshotSHA256[:], snapshot)
	r.ImportedAt = r.ImportedAt.UTC()
	return r, nil
}

func validateSeedImport(importID, farmName string, sourceVersion int, sourceHash [32]byte, a Account, snap Snapshot) error {
	if !validAccountText(importID, maxSeedImportIDBytes) || !validAccountText(farmName, maxSeedFarmNameBytes) ||
		sourceVersion < 1 || sourceVersion > seedImportSnapshotSchema || sourceHash == [32]byte{} ||
		snap.SchemaVersion != seedImportSnapshotSchema || snap.Revision != 0 || snap.OwnerID != a.ID {
		return ErrInvalid
	}
	if err := validateAccount(a); err != nil {
		return err
	}
	return validateSnapshot(snap)
}

// ImportSeed is a development/operator-only repository operation. It creates
// a new account, its sole farm and the import receipt in one transaction;
// there is no update/overwrite path or public HTTP registration bypass.
//
// The request ID is locked before checking the receipt. PostgreSQL's
// two-int advisory lock namespace is distinct from the schema migration's
// one-bigint key space. Concurrent identical imports serialize; a hash-lock
// collision only adds serialization, never conflates different request IDs.
// Retry compares immutable source/identity fields, not a newly migrated
// snapshot's bytes or a newly generated password hash. Neither is replaced.
func (p *Postgres) ImportSeed(ctx context.Context, importID, farmName string, sourceVersion int, sourceHash [32]byte, a Account, snap Snapshot) (SeedImportReceipt, error) {
	if p == nil || p.db == nil || ctx == nil {
		return SeedImportReceipt{}, ErrInvalid
	}
	// Bind the hash to the exact immutable bytes sent to PostgreSQL.
	snap.Data = bytes.Clone(snap.Data)
	if err := validateSeedImport(importID, farmName, sourceVersion, sourceHash, a, snap); err != nil {
		return SeedImportReceipt{}, err
	}
	snapshotHash := sha256.Sum256(snap.Data)
	lockHash := sha256.Sum256([]byte(importID))
	key1 := int32(binary.BigEndian.Uint32(lockHash[:4]))
	key2 := int32(binary.BigEndian.Uint32(lockHash[4:8]))

	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return SeedImportReceipt{}, dbError(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1::integer, $2::integer)", key1, key2); err != nil {
		return SeedImportReceipt{}, dbError(err)
	}
	prior, err := scanSeedImportReceipt(tx.QueryRowContext(ctx,
		"SELECT "+seedReceiptColumns+" FROM seed_imports WHERE import_id = $1", importID))
	if err == nil {
		if prior.ImportID != importID || prior.UsernameNorm != a.UsernameNorm || prior.FarmName != farmName ||
			prior.SourceVersion != sourceVersion || prior.SourceSHA256 != sourceHash ||
			prior.AccountID != a.ID || prior.FarmID != snap.FarmID {
			return SeedImportReceipt{}, ErrRequestConflict
		}
		if err = tx.Commit(); err != nil {
			return SeedImportReceipt{}, dbError(err)
		}
		prior.Replayed = true
		return prior, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return SeedImportReceipt{}, err
	}

	if _, err = tx.ExecContext(ctx, `
INSERT INTO accounts (account_id, username, username_norm, password_hash, created_at)
VALUES ($1, $2, $3, $4, $5)`, a.ID, a.Username, a.UsernameNorm, a.PasswordHash, a.CreatedAt.UTC()); err != nil {
		return SeedImportReceipt{}, dbError(err)
	}
	if state, ok := tryDecodePlayableV12(snap.Data, snap.SchemaVersion, snap.LastSimulatedAt); ok && p.hasRelationalSchema(ctx, tx) {
		if err = writeFullRelationalFarmTx(ctx, tx, snap, state, false); err != nil {
			return SeedImportReceipt{}, err
		}
	} else {
		if _, err = tx.ExecContext(ctx, `
INSERT INTO farms (farm_id, owner_id, schema_version, revision, last_simulated_at, snapshot)
VALUES ($1, $2, $3, $4, $5, $6)`, snap.FarmID, snap.OwnerID, snap.SchemaVersion, snap.Revision,
			snap.LastSimulatedAt.UTC(), snap.Data); err != nil {
			return SeedImportReceipt{}, dbError(err)
		}
	}
	receipt, err := scanSeedImportReceipt(tx.QueryRowContext(ctx, `
INSERT INTO seed_imports (import_id, username_norm, farm_name, account_id, farm_id, source_version, source_sha256, snapshot_sha256)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING `+seedReceiptColumns, importID, a.UsernameNorm, farmName, a.ID, snap.FarmID,
		sourceVersion, sourceHash[:], snapshotHash[:]))
	if err != nil {
		return SeedImportReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return SeedImportReceipt{}, dbError(err)
	}
	return receipt, nil
}
