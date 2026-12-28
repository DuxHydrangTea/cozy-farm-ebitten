package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// Definite proof mismatch, distinct from an unavailable SQL/transport result.
// It intentionally maps to the established unavailable response, not stale
// revision/no-receipt/cancellation.
var ErrRepresentationDrift = fmt.Errorf("%w: pending representation drift", ErrUnavailable)

// PendingReceiptRepository is optional, server-internal and limited to an
// already fully validated representation bound to a live pending intent.
// The caller still verifies its exact session/lease/content. A replay or stale
// revision is resolved first, exactly like Apply. A nil error with absent=true
// proves no receipt at the same revision and the same current row frame.
type PendingReceiptRepository interface {
	ProbePendingReceipt(ctx context.Context, owner, farm, request string, revision int64, hash [32]byte, expected FarmFingerprint) (receipt Receipt, absent bool, err error)
}

func (p *Postgres) ProbePendingReceipt(ctx context.Context, owner, farm, request string, revision int64, hash [32]byte, expected FarmFingerprint) (Receipt, bool, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(owner) || !validUUID(farm) || !validRequest(request) || revision < 0 {
		return Receipt{}, false, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, false, dbError(err)
	}
	defer tx.Rollback()
	h, prior, err := lockReceiptGate(ctx, tx, owner, farm, request, revision, hash)
	if err != nil {
		return Receipt{}, false, err
	}
	if prior != nil {
		if err = tx.Commit(); err != nil {
			return Receipt{}, false, dbError(err)
		}
		return *prior, false, nil
	}
	// The internal expected proof must correspond exactly to this owned
	// intent. Never make a no-receipt assertion using a weak/foreign proof.
	if !expected.Representation.Valid() || expected.OwnerID != owner || expected.FarmID != farm || expected.Revision != revision || expected.LastSimulatedAt.IsZero() || expected.SchemaVersion != 12 {
		return Receipt{}, false, ErrInvalid
	}
	if p.codec == nil || p.validateCanonical == nil {
		return Receipt{}, false, ErrUnavailable
	}
	if h.layout != layoutEconomy || h.SchemaVersion != expected.SchemaVersion || !h.LastSimulatedAt.Equal(expected.LastSimulatedAt) {
		return Receipt{}, false, ErrRepresentationDrift
	}
	// In READ COMMITTED the row may have changed while waiting for its lock.
	// Query the existing CTE only AFTER the owner FOR UPDATE and receipt/CAS
	// gate, in the same transaction; never use p.db or a prelock digest.
	v, err := queryRepresentationFingerprint(ctx, tx, owner, farm)
	if err != nil {
		return Receipt{}, false, err
	}
	if v.OwnerID != h.OwnerID || v.FarmID != h.FarmID || v.SchemaVersion != h.SchemaVersion || v.Revision != h.Revision || !v.LastSimulatedAt.Equal(h.LastSimulatedAt) || v.Representation != expected.Representation {
		return Receipt{}, false, ErrRepresentationDrift
	}
	if err = ctx.Err(); err != nil {
		return Receipt{}, false, err
	}
	// Read is complete and the lock is released without any mutation.
	if err = tx.Commit(); err != nil {
		return Receipt{}, false, dbError(err)
	}
	return Receipt{}, true, nil
}
