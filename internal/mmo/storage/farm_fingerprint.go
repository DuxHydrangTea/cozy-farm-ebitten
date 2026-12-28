package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"math"
	"time"
)

// FarmFingerprint describes the exact currently persisted raw BYTEA, without
// transmitting it. Digest is internal and must never be exposed to clients.
type FarmFingerprint struct {
	OwnerID, FarmID string
	SchemaVersion   int
	Revision        int64
	LastSimulatedAt time.Time
	Size            int
	Digest          [sha256.Size]byte
	Representation  RepresentationFingerprint `json:"-"`
}

// Optional interface. Repositories without it retain full read semantics.
type FarmFingerprintRepository interface {
	GetOwnedFarmFingerprint(context.Context, string, string) (FarmFingerprint, error)
}

// PostgreSQL built-in sha256(bytea) hashes the actual bytes in this same
// owner-filtered statement, including out-of-band same-revision changes.
// No persisted digest column, extension, or schema migration.
func (p *Postgres) GetOwnedFarmFingerprint(ctx context.Context, ownerID, farmID string) (FarmFingerprint, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return FarmFingerprint{}, ErrInvalid
	}
	var v FarmFingerprint
	var digest []byte
	var layout int
	err := p.db.QueryRowContext(ctx, "SELECT farm_id::text,owner_id::text,schema_version,revision,last_simulated_at,COALESCE(octet_length(snapshot),0),CASE WHEN storage_schema_version=1 THEN pg_catalog.sha256(snapshot) END,storage_schema_version FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID).Scan(&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt, &v.Size, &digest, &layout)
	if err != nil {
		err = dbError(err)
		if errors.Is(err, ErrNotFound) {
			return FarmFingerprint{}, ErrForbidden
		}
		return FarmFingerprint{}, err
	}
	// A projected representation hashes current owned authoritative rows in
	// one statement; never use the V1 archive. Return its own metadata, since
	// another valid action can commit between the two read-only statements.
	if layout == layoutEconomy {
		if p.codec == nil || v.Size != 0 || len(digest) != 0 {
			return FarmFingerprint{}, ErrUnavailable
		}
		return p.getRepresentationFingerprint(ctx, ownerID, farmID)
	}
	if layout != layoutSnapshot {
		return FarmFingerprint{}, ErrUnavailable
	}
	if v.OwnerID != ownerID || v.FarmID != farmID {
		return FarmFingerprint{}, ErrForbidden
	}
	if v.SchemaVersion <= 0 || int64(v.SchemaVersion) > math.MaxInt32 || v.Revision < 0 || v.LastSimulatedAt.IsZero() || v.Size <= 0 || v.Size > SnapshotLimit || len(digest) != sha256.Size {
		return FarmFingerprint{}, ErrUnavailable
	}
	v.LastSimulatedAt = v.LastSimulatedAt.UTC()
	copy(v.Digest[:], digest)
	return v, nil
}
