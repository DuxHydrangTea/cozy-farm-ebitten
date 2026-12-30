package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"math"
	"time"
)

// FarmFingerprint describes the exact currently persisted logical snapshot,
// without transmitting it. Digest is internal and must never be exposed to clients.
type FarmFingerprint struct {
	OwnerID, FarmID string
	SchemaVersion   int
	Revision        int64
	LastSimulatedAt time.Time
	Size            int
	Digest          [sha256.Size]byte
}

// Optional interface. Repositories without it retain full read semantics.
type FarmFingerprintRepository interface {
	GetOwnedFarmFingerprint(context.Context, string, string) (FarmFingerprint, error)
}

func (p *Postgres) GetOwnedFarmFingerprint(ctx context.Context, ownerID, farmID string) (FarmFingerprint, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return FarmFingerprint{}, ErrInvalid
	}
	if !p.hasRelationalSchema(ctx, p.db) {
		return p.legacyFarmFingerprint(ctx, ownerID, farmID)
	}
	var v FarmFingerprint
	var format int
	var rawSize int
	var snapDigest, coreSHA, cachedDigest []byte
	var cachedSize sql.NullInt64
	err := p.db.QueryRowContext(ctx, `
SELECT farm_id::text, owner_id::text, schema_version, revision, last_simulated_at,
       storage_format, octet_length(snapshot), pg_catalog.sha256(snapshot),
       core_sha256, cached_json_size, cached_json_digest
FROM farms WHERE farm_id = $1 AND owner_id = $2`, farmID, ownerID).Scan(
		&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt,
		&format, &rawSize, &snapDigest, &coreSHA, &cachedSize, &cachedDigest,
	)
	if err != nil {
		err = dbError(err)
		if errors.Is(err, ErrNotFound) {
			return FarmFingerprint{}, ErrForbidden
		}
		return FarmFingerprint{}, err
	}
	if v.OwnerID != ownerID || v.FarmID != farmID {
		return FarmFingerprint{}, ErrForbidden
	}
	v.LastSimulatedAt = v.LastSimulatedAt.UTC()
	if v.SchemaVersion <= 0 || int64(v.SchemaVersion) > math.MaxInt32 || v.Revision < 0 || v.LastSimulatedAt.IsZero() {
		return FarmFingerprint{}, ErrUnavailable
	}
	if format == farmFormatLegacySnapshot {
		if rawSize <= 0 || rawSize > SnapshotLimit || len(snapDigest) != sha256.Size {
			return FarmFingerprint{}, ErrUnavailable
		}
		v.Size = rawSize
		copy(v.Digest[:], snapDigest)
		return v, nil
	}
	if len(coreSHA) != sha256.Size || !bytes.Equal(coreSHA, snapDigest) {
		return FarmFingerprint{}, ErrUnavailable
	}
	if cachedSize.Valid && cachedSize.Int64 > 0 && cachedSize.Int64 <= SnapshotLimit && len(cachedDigest) == sha256.Size {
		v.Size = int(cachedSize.Int64)
		copy(v.Digest[:], cachedDigest)
		return v, nil
	}
	snap, err := p.getFarmRelationalAware(ctx, false, ownerID, farmID)
	if err != nil {
		return FarmFingerprint{}, err
	}
	v.Revision = snap.Revision
	v.SchemaVersion = snap.SchemaVersion
	v.LastSimulatedAt = snap.LastSimulatedAt
	v.Size = len(snap.Data)
	v.Digest = sha256.Sum256(snap.Data)
	return v, nil
}

func (p *Postgres) legacyFarmFingerprint(ctx context.Context, ownerID, farmID string) (FarmFingerprint, error) {
	var v FarmFingerprint
	var digest []byte
	err := p.db.QueryRowContext(ctx, "SELECT farm_id::text,owner_id::text,schema_version,revision,last_simulated_at,octet_length(snapshot),pg_catalog.sha256(snapshot) FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID).Scan(&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt, &v.Size, &digest)
	if err != nil {
		err = dbError(err)
		if errors.Is(err, ErrNotFound) {
			return FarmFingerprint{}, ErrForbidden
		}
		return FarmFingerprint{}, err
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
