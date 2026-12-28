package storage

import (
	"context"
	"database/sql"
	"errors"

	"cozyfarm.local/golang/internal/mmo/persistv2"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Postgres uses PostgreSQL's transaction and constraint semantics. No DSN,
// password hash, token, snapshot or command payload is included in errors.
type Postgres struct {
	db                *sql.DB
	codec             persistv2.Codec
	validateCanonical func(Snapshot) error
}

func New(db *sql.DB) *Postgres { return &Postgres{db: db} }

// NewWithProjection is an explicitly opt-in server/operator prototype. A
// regular New never migrates accounts or serves layout-2 canonical reads.
// Validator must run the existing domain validation with trusted metadata.
func NewWithProjection(db *sql.DB, codec persistv2.Codec, validator func(Snapshot) error) (*Postgres, error) {
	if db == nil || codec == nil || validator == nil {
		return nil, ErrInvalid
	}
	return &Postgres{db: db, codec: codec, validateCanonical: validator}, nil
}

// Open is useful for server bootstrap. The caller owns the returned DB and
// sets pool/timeouts according to deployment limits.
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	if dsn == "" {
		return nil, ErrInvalid
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, ErrUnavailable
	}
	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, dbError(err)
	}
	return db, nil
}

type sqlStateError interface{ SQLState() string }

func dbError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var state sqlStateError
	if errors.As(err, &state) {
		switch state.SQLState() {
		case "23505", "23503":
			return ErrConflict
		case "23502", "23514", "22P02", "22003", "22001":
			return ErrInvalid
		}
	}
	return ErrUnavailable
}
