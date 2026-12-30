package storage

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

const (
	maxUsernameBytes     = 64
	maxPasswordHashBytes = 4096
)

func validAccountText(v string, limit int) bool {
	return len(v) > 0 && len(v) <= limit && utf8.ValidString(v) &&
		strings.TrimSpace(v) != "" && !strings.ContainsRune(v, 0)
}

func validateAccount(a Account) error {
	if !validUUID(a.ID) || !validAccountText(a.Username, maxUsernameBytes) ||
		!validAccountText(a.UsernameNorm, maxUsernameBytes) ||
		!validAccountText(a.PasswordHash, maxPasswordHashBytes) || a.CreatedAt.IsZero() {
		return ErrInvalid
	}
	// Authentication owns password hashing/normalization. Storage accepts
	// only the opaque encoded hash supplied by that layer, never a plaintext
	// password parameter, and never includes the value in an error message.
	return nil
}

// CreateAccountAndFarm atomically publishes the account and its sole
// initial farm. Neither a conflicting account nor a failed farm insert can
// leave an orphan account or overwrite a previously registered farm.
func (p *Postgres) CreateAccountAndFarm(ctx context.Context, a Account, snap Snapshot) error {
	if p == nil || p.db == nil || ctx == nil {
		return ErrInvalid
	}
	if err := validateAccount(a); err != nil {
		return err
	}
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	if !strings.EqualFold(snap.OwnerID, a.ID) || snap.Revision != 0 {
		return ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return dbError(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `
INSERT INTO accounts (account_id, username, username_norm, password_hash, created_at)
VALUES ($1, $2, $3, $4, $5)`,
		a.ID, a.Username, a.UsernameNorm, a.PasswordHash, a.CreatedAt.UTC()); err != nil {
		return dbError(err)
	}
	if state, ok := tryDecodePlayableV12(snap.Data, snap.SchemaVersion, snap.LastSimulatedAt); ok && p.hasRelationalSchema(ctx, tx) {
		if err = writeFullRelationalFarmTx(ctx, tx, snap, state, false); err != nil {
			return err
		}
		return dbError(tx.Commit())
	}
	if _, err = tx.ExecContext(ctx, `
INSERT INTO farms (farm_id, owner_id, schema_version, revision, last_simulated_at, snapshot)
VALUES ($1, $2, $3, $4, $5, $6)`,
		snap.FarmID, snap.OwnerID, snap.SchemaVersion, snap.Revision, snap.LastSimulatedAt.UTC(), snap.Data); err != nil {
		return dbError(err)
	}
	return dbError(tx.Commit())
}

type accountRowScanner interface {
	Scan(...any) error
}

func scanAccount(row accountRowScanner) (Account, error) {
	var a Account
	if err := row.Scan(&a.ID, &a.Username, &a.UsernameNorm, &a.PasswordHash, &a.CreatedAt); err != nil {
		return Account{}, dbError(err)
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, nil
}

func (p *Postgres) AccountByUsername(ctx context.Context, norm string) (Account, error) {
	if p == nil || p.db == nil || ctx == nil || !validAccountText(norm, maxUsernameBytes) {
		return Account{}, ErrInvalid
	}
	return scanAccount(p.db.QueryRowContext(ctx, `
SELECT account_id::TEXT, username, username_norm, password_hash, created_at
FROM accounts WHERE username_norm = $1`, norm))
}

func (p *Postgres) AccountByID(ctx context.Context, id string) (Account, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(id) {
		return Account{}, ErrInvalid
	}
	return scanAccount(p.db.QueryRowContext(ctx, `
SELECT account_id::TEXT, username, username_norm, password_hash, created_at
FROM accounts WHERE account_id = $1`, id))
}
