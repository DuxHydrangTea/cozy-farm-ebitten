package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed migrations/001_initial.sql
var initialMigration string

//go:embed migrations/002_seed_imports.sql
var seedImportsMigration string

//go:embed migrations/003_farm_action_cooldown.sql
var actionCooldownMigration string

//go:embed migrations/004_relational_economy.sql
var relationalEconomyMigration string

//go:embed migrations/005_spatial_projection.sql
var spatialProjectionMigration string

// Migration metadata, lock and initial DDL are in one transaction. The
// advisory key spells COZYFARM and is stable across cooperating instances.
const schemaMigrationLock int64 = 0x434f5a594641524d

type schemaMigration struct {
	version int
	sql     string
}

var schemaMigrations = []schemaMigration{
	{version: 1, sql: initialMigration},
	{version: 2, sql: seedImportsMigration},
	{version: 3, sql: actionCooldownMigration},
	{version: 4, sql: relationalEconomyMigration},
	{version: 5, sql: spatialProjectionMigration},
}

// Migrate applies only known forward migrations. A changed checksum,
// missing intermediate version, or DB schema newer than this binary fails
// closed; it never rewrites historical version records or drops tables.
func (p *Postgres) Migrate(ctx context.Context) error {
	if p == nil || p.db == nil || ctx == nil {
		return ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return dbError(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", schemaMigrationLock); err != nil {
		return dbError(err)
	}
	if _, err = tx.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY CHECK (version > 0),
    checksum BYTEA NOT NULL CHECK (octet_length(checksum) = 32),
    applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
)`); err != nil {
		return dbError(err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT version, checksum FROM schema_migrations ORDER BY version")
	if err != nil {
		return dbError(err)
	}
	applied := 0
	for rows.Next() {
		var version int
		var digest []byte
		if err = rows.Scan(&version, &digest); err != nil {
			rows.Close()
			return dbError(err)
		}
		if applied >= len(schemaMigrations) || version != schemaMigrations[applied].version {
			rows.Close()
			return fmt.Errorf("%w: unsupported or non-contiguous storage schema", ErrConflict)
		}
		want := sha256.Sum256([]byte(schemaMigrations[applied].sql))
		if !bytes.Equal(digest, want[:]) {
			rows.Close()
			return fmt.Errorf("%w: storage migration checksum mismatch", ErrConflict)
		}
		applied++
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return dbError(err)
	}
	if err = rows.Close(); err != nil {
		return dbError(err)
	}
	for _, m := range schemaMigrations[applied:] {
		digest := sha256.Sum256([]byte(m.sql))
		// No bind parameters on the immutable embedded SQL: pgx database/sql
		// executes the migration's statements together in the transaction.
		if _, err = tx.ExecContext(ctx, m.sql); err != nil {
			return dbError(err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)", m.version, digest[:]); err != nil {
			return dbError(err)
		}
	}
	return dbError(tx.Commit())
}
