package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"cozyfarm.local/golang/internal/mmo/persistv2"
)

const farmColumns = "farm_id::text, owner_id::text, schema_version, revision, last_simulated_at, snapshot, storage_schema_version, next_action_not_before"
const (
	layoutSnapshot = 1
	layoutEconomy  = 2
)

type scanner interface{ Scan(...any) error }
type farmHeader struct {
	Snapshot
	layout   int
	deadline sql.NullTime
}

func scanFarmHeader(row scanner) (farmHeader, error) {
	var h farmHeader
	if err := row.Scan(&h.FarmID, &h.OwnerID, &h.SchemaVersion, &h.Revision, &h.LastSimulatedAt, &h.Data, &h.layout, &h.deadline); err != nil {
		return farmHeader{}, dbError(err)
	}
	if !validUUID(h.FarmID) || !validUUID(h.OwnerID) || h.SchemaVersion <= 0 || int64(h.SchemaVersion) > math.MaxInt32 || h.Revision < 0 || h.LastSimulatedAt.IsZero() || (h.layout != layoutSnapshot && h.layout != layoutEconomy) {
		return farmHeader{}, ErrUnavailable
	}
	h.LastSimulatedAt = h.LastSimulatedAt.UTC()
	if h.layout == layoutSnapshot {
		if validateSnapshot(h.Snapshot) != nil {
			return farmHeader{}, ErrUnavailable
		}
	} else if h.Data != nil || h.SchemaVersion != 12 {
		return farmHeader{}, ErrUnavailable
	}
	return h, nil
}

// The exact stage-one projection is read entirely within the caller's owned
// anchor lock or read-only REPEATABLE READ transaction. No backup fallback.
func (p *Postgres) readProjection(ctx context.Context, tx *sql.Tx, h farmHeader) (persistv2.Projection, error) {
	var out persistv2.Projection
	if p.codec == nil || p.validateCanonical == nil {
		return out, ErrUnavailable
	}
	if err := tx.QueryRowContext(ctx, "SELECT codec_version,map_id,map_digest,chunk_size,object_count,aux FROM farm_projections WHERE farm_id=$1", h.FarmID).Scan(&out.CodecVersion, &out.MapID, &out.MapDigest, &out.ChunkSize, &out.ObjectCount, &out.Aux); err != nil {
		return out, ErrUnavailable
	}
	if err := tx.QueryRowContext(ctx, "SELECT balance FROM player_wallets WHERE account_id=$1 AND currency_id=1", h.OwnerID).Scan(&out.Wallet); err != nil {
		return out, ErrUnavailable
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.container_id::text,c.kind,c.presence,c.zero_ids,i.item_id,i.quantity FROM inventory_containers c LEFT JOIN inventory_items i ON c.container_id=i.container_id WHERE c.account_id=$1 ORDER BY c.kind,i.item_id`, h.OwnerID)
	if err != nil {
		return out, dbError(err)
	}
	defer rows.Close()
	byKind := map[string]*persistv2.Container{}
	for rows.Next() {
		var id, kind string
		var pres int
		var zeros []byte
		var item, qty sql.NullInt64
		if err = rows.Scan(&id, &kind, &pres, &zeros, &item, &qty); err != nil {
			return out, dbError(err)
		}
		if id != containerID(h.FarmID, kind) {
			return out, ErrUnavailable
		}
		c := byKind[kind]
		if c == nil {
			if pres < 0 || pres > int(persistv2.Object) {
				return out, ErrUnavailable
			}
			c = &persistv2.Container{Kind: kind, Presence: persistv2.Presence(pres)}
			if json.Unmarshal(zeros, &c.ZeroIDs) != nil {
				return out, ErrUnavailable
			}
			if len(c.ZeroIDs) == 0 {
				c.ZeroIDs = nil
			}
			byKind[kind] = c
		}
		if item.Valid != qty.Valid {
			return out, ErrUnavailable
		}
		if item.Valid {
			if item.Int64 < 0 || item.Int64 > math.MaxInt32 {
				return out, ErrUnavailable
			}
			c.Items = append(c.Items, persistv2.Item{ID: int(item.Int64), Quantity: qty.Int64})
		}
	}
	if err = rows.Err(); err != nil {
		return out, dbError(err)
	}
	if err = rows.Close(); err != nil {
		return out, dbError(err)
	}
	if len(byKind) != 3 {
		return out, ErrUnavailable
	}
	for _, k := range []string{persistv2.Bag, persistv2.Shipping, persistv2.Warehouse} {
		c := byKind[k]
		if c == nil {
			return out, ErrUnavailable
		}
		out.Containers = append(out.Containers, *c)
	}
	if err := readSpatial(ctx, tx, h, &out); err != nil {
		return out, err
	}
	if persistv2.ValidateProjection(out) != nil {
		return out, ErrUnavailable
	}
	return out, nil
}

func (p *Postgres) joinProjection(h farmHeader, q persistv2.Projection) (Snapshot, error) {
	if p.codec == nil || p.validateCanonical == nil {
		return Snapshot{}, ErrUnavailable
	}
	data, err := p.codec.Join(q)
	if err != nil {
		return Snapshot{}, ErrUnavailable
	}
	v := h.Snapshot
	v.Data = bytes.Clone(data)
	if validateSnapshot(v) != nil || p.validateCanonical(v) != nil {
		return Snapshot{}, ErrUnavailable
	}
	return v, nil
}
func (p *Postgres) loadCanonical(ctx context.Context, tx *sql.Tx, h farmHeader) (Snapshot, persistv2.Projection, error) {
	if h.layout == layoutSnapshot {
		v := h.Snapshot
		v.Data = bytes.Clone(v.Data)
		return v, persistv2.Projection{}, nil
	}
	// A layout-2 farm can only be created by migration, not registration.
	// Its immutable target format must also match the active projection. No
	// read or gameplay commit may silently switch map/codec/size.
	var codec, size int
	var mapID, mapDigest string
	if err := tx.QueryRowContext(ctx, "SELECT codec_version,target_chunk_size,target_map_id,target_map_digest FROM farm_storage_migrations WHERE farm_id=$1 AND owner_id=$2", h.FarmID, h.OwnerID).Scan(&codec, &size, &mapID, &mapDigest); err != nil {
		return Snapshot{}, persistv2.Projection{}, ErrUnavailable
	}
	q, err := p.readProjection(ctx, tx, h)
	if err != nil {
		return Snapshot{}, q, err
	}
	if q.CodecVersion != codec || q.ChunkSize != size || q.MapID != mapID || q.MapDigest != mapDigest {
		return Snapshot{}, q, ErrUnavailable
	}
	v, err := p.joinProjection(h, q)
	return v, q, err
}

// Rehydrate from one MVCC snapshot including marker and revision, even if
// another writer commits between individual reads. RR is read-only; writer
// commands retain the existing READ COMMITTED owned FOR UPDATE lock.
func (p *Postgres) readCanonical(ctx context.Context, where string, args ...any) (Snapshot, error) {
	// No opt-in layout-2 codec: layout 1 is already coherent in one SQL row.
	// Keep the existing one-statement fast path on the default repository.
	if p.codec == nil {
		h, err := scanFarmHeader(p.db.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE "+where, args...))
		if err != nil {
			return Snapshot{}, err
		}
		if h.layout != layoutSnapshot {
			return Snapshot{}, ErrUnavailable
		}
		v := h.Snapshot
		v.Data = bytes.Clone(v.Data)
		return v, nil
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Snapshot{}, dbError(err)
	}
	defer tx.Rollback()
	h, err := scanFarmHeader(tx.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE "+where, args...))
	if err != nil {
		return Snapshot{}, err
	}
	v, _, err := p.loadCanonical(ctx, tx, h)
	if err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(); err != nil {
		return Snapshot{}, dbError(err)
	}
	return v, nil
}

func containerID(farm, kind string) string {
	b := sha256.Sum256([]byte("cozyfarm-storage-container-v1\x00" + farm + "\x00" + kind))
	b[6] = (b[6] & 0x0f) | 0x80
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:16])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
func zeroJSON(ids []int) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}
func checkOne(r sql.Result, err error) error {
	if err != nil {
		return dbError(err)
	}
	n, e := r.RowsAffected()
	if e != nil || n != 1 {
		return ErrUnavailable
	}
	return nil
}

func (p *Postgres) splitCanonical(v Snapshot) (persistv2.Projection, error) {
	if p.codec == nil || p.validateCanonical == nil || v.SchemaVersion != 12 || validateSnapshot(v) != nil || p.validateCanonical(v) != nil {
		return persistv2.Projection{}, ErrInvalid
	}
	q, err := p.codec.Split(bytes.Clone(v.Data))
	if err != nil || persistv2.ValidateProjection(q) != nil {
		return persistv2.Projection{}, ErrInvalid
	}
	rebuilt, err := p.codec.Join(q)
	if err != nil || !persistv2.EqualJSON(v.Data, rebuilt) {
		return persistv2.Projection{}, ErrInvalid
	}
	check := v
	check.Data = rebuilt
	if validateSnapshot(check) != nil || p.validateCanonical(check) != nil {
		return persistv2.Projection{}, ErrInvalid
	}
	return q, nil
}
func insertProjection(ctx context.Context, tx *sql.Tx, h farmHeader, q persistv2.Projection) error {
	if err := checkOne(tx.ExecContext(ctx, "INSERT INTO farm_projections(farm_id,codec_version,map_id,map_digest,chunk_size,object_count,aux) VALUES($1,$2,$3,$4,$5,$6,$7)", h.FarmID, q.CodecVersion, q.MapID, q.MapDigest, q.ChunkSize, q.ObjectCount, q.Aux)); err != nil {
		return err
	}
	if err := checkOne(tx.ExecContext(ctx, "INSERT INTO player_wallets(account_id,currency_id,balance) VALUES($1,1,$2)", h.OwnerID, q.Wallet)); err != nil {
		return err
	}
	for _, c := range q.Containers {
		id := containerID(h.FarmID, c.Kind)
		if err := checkOne(tx.ExecContext(ctx, "INSERT INTO inventory_containers(container_id,account_id,kind,presence,zero_ids) VALUES($1,$2,$3,$4,$5::jsonb)", id, h.OwnerID, c.Kind, int(c.Presence), zeroJSON(c.ZeroIDs))); err != nil {
			return err
		}
		for _, it := range c.Items {
			if err := checkOne(tx.ExecContext(ctx, "INSERT INTO inventory_items(container_id,item_id,quantity) VALUES($1,$2,$3)", id, it.ID, it.Quantity)); err != nil {
				return err
			}
		}
	}
	return insertSpatial(ctx, tx, h, q)
}

// Application ledger records net changes of authoritative rows, not claimed
// quantities or rewards. `domain` is the accounting boundary, and the changed
// typed store is the other endpoint. Future trade-specific gross ledger/order
// receipts require an explicit business-event contract, not guessed causality.
func ledgerDelta(ctx context.Context, tx *sql.Tx, h farmHeader, request string, line int, container, item any, currency any, store string, before, after int64) error {
	delta := after - before
	if delta == 0 {
		return nil
	}
	source, sink := "domain", store
	if delta < 0 {
		source, sink = store, "domain"
	}
	return checkOne(tx.ExecContext(ctx, `INSERT INTO economy_ledger(farm_id,account_id,request_id,line_no,delta,resulting_quantity,currency_id,container_id,item_id,source_key,sink_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, h.FarmID, h.OwnerID, request, line, delta, after, currency, container, item, source, sink))
}
func itemMap(c persistv2.Container) map[int]int64 {
	out := make(map[int]int64, len(c.Items))
	for _, v := range c.Items {
		out[v.ID] = v.Quantity
	}
	return out
}
func updateProjection(ctx context.Context, tx *sql.Tx, h farmHeader, request string, old, next persistv2.Projection) error {
	if persistv2.ValidateProjection(old) != nil || persistv2.ValidateProjection(next) != nil || old.CodecVersion != next.CodecVersion {
		return ErrInvalid
	}
	line := 0
	if old.Wallet != next.Wallet {
		if err := checkOne(tx.ExecContext(ctx, "UPDATE player_wallets SET balance=$1 WHERE account_id=$2 AND currency_id=1 AND balance=$3", next.Wallet, h.OwnerID, old.Wallet)); err != nil {
			return err
		}
		if err := ledgerDelta(ctx, tx, h, request, line, nil, nil, 1, "wallet:coin", old.Wallet, next.Wallet); err != nil {
			return err
		}
		line++
	}
	for i, before := range old.Containers {
		after := next.Containers[i]
		id := containerID(h.FarmID, before.Kind)
		if before.Presence != after.Presence || zeroJSON(before.ZeroIDs) != zeroJSON(after.ZeroIDs) {
			if err := checkOne(tx.ExecContext(ctx, "UPDATE inventory_containers SET presence=$1,zero_ids=$2::jsonb WHERE container_id=$3 AND account_id=$4", int(after.Presence), zeroJSON(after.ZeroIDs), id, h.OwnerID)); err != nil {
				return err
			}
		}
		a, b := itemMap(before), itemMap(after)
		keys := make(map[int]bool, len(a)+len(b))
		for k := range a {
			keys[k] = true
		}
		for k := range b {
			keys[k] = true
		}
		ids := make([]int, 0, len(keys))
		for k := range keys {
			ids = append(ids, k)
		}
		sort.Ints(ids)
		for _, k := range ids {
			prev, n := a[k], b[k]
			if prev == n {
				continue
			}
			var err error
			switch {
			case prev == 0:
				err = checkOne(tx.ExecContext(ctx, "INSERT INTO inventory_items(container_id,item_id,quantity) VALUES($1,$2,$3)", id, k, n))
			case n == 0:
				err = checkOne(tx.ExecContext(ctx, "DELETE FROM inventory_items WHERE container_id=$1 AND item_id=$2 AND quantity=$3", id, k, prev))
			default:
				err = checkOne(tx.ExecContext(ctx, "UPDATE inventory_items SET quantity=$1 WHERE container_id=$2 AND item_id=$3 AND quantity=$4", n, id, k, prev))
			}
			if err != nil {
				return err
			}
			if err = ledgerDelta(ctx, tx, h, request, line, id, k, nil, fmt.Sprintf("%s:%d", before.Kind, k), prev, n); err != nil {
				return err
			}
			line++
		}
	}
	if err := updateSpatial(ctx, tx, h, old, next); err != nil {
		return err
	}
	if !bytes.Equal(old.Aux, next.Aux) || old.ObjectCount != next.ObjectCount {
		if err := checkOne(tx.ExecContext(ctx, "UPDATE farm_projections SET aux=$1,object_count=$2 WHERE farm_id=$3 AND codec_version=$4", next.Aux, next.ObjectCount, h.FarmID, old.CodecVersion)); err != nil {
			return err
		}
	}
	return nil
}

// LayoutReceipt identifies a committed cutover, not a gameplay command.
// Source digest refers to the exact archived bytes; no snapshot content leaks.
type LayoutReceipt struct {
	FarmID                  string
	SourceRevision          int64
	SourceSHA256            [32]byte
	CodecVersion, ChunkSize int
	MapID, MapDigest        string
	MigratedAt              time.Time
	Replayed                bool
}

// MigrateFarmV2 is operator-only; no HTTP route or automatic activation.
// The caller must stop old writers and use a disposable approved target. It
// preserves revision, time, cooldown and historical command/seed receipts.
func (p *Postgres) MigrateFarmV2(ctx context.Context, owner, farm string, expectedRevision int64, expectedDigest [32]byte) (LayoutReceipt, error) {
	if p == nil || p.db == nil || p.codec == nil || p.validateCanonical == nil || ctx == nil || !validUUID(owner) || !validUUID(farm) || expectedRevision < 0 || expectedDigest == ([32]byte{}) {
		return LayoutReceipt{}, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return LayoutReceipt{}, dbError(err)
	}
	defer tx.Rollback()
	h, err := scanFarmHeader(tx.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 FOR UPDATE", farm, owner))
	if errors.Is(err, ErrNotFound) {
		return LayoutReceipt{}, ErrForbidden
	}
	if err != nil {
		return LayoutReceipt{}, err
	}
	var r LayoutReceipt
	var digest []byte
	err = tx.QueryRowContext(ctx, "SELECT farm_id::text,source_revision,source_sha256,codec_version,target_chunk_size,target_map_id,target_map_digest,migrated_at FROM farm_storage_migrations WHERE farm_id=$1 AND owner_id=$2", farm, owner).Scan(&r.FarmID, &r.SourceRevision, &digest, &r.CodecVersion, &r.ChunkSize, &r.MapID, &r.MapDigest, &r.MigratedAt)
	if err == nil {
		if h.layout != layoutEconomy || len(digest) != 32 {
			return LayoutReceipt{}, ErrUnavailable
		}
		copy(r.SourceSHA256[:], digest)
		if r.SourceRevision != expectedRevision || r.SourceSHA256 != expectedDigest {
			return LayoutReceipt{}, ErrConflict
		}
		if err = tx.Commit(); err != nil {
			return LayoutReceipt{}, dbError(err)
		}
		r.MigratedAt = r.MigratedAt.UTC()
		r.Replayed = true
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LayoutReceipt{}, dbError(err)
	}
	if h.layout != layoutSnapshot {
		return LayoutReceipt{}, ErrUnavailable
	}
	if h.Revision != expectedRevision {
		return LayoutReceipt{}, ErrStaleRevision
	}
	if sha256.Sum256(h.Data) != expectedDigest {
		return LayoutReceipt{}, ErrConflict
	}
	q, err := p.splitCanonical(h.Snapshot)
	if err != nil {
		return LayoutReceipt{}, err
	}
	if err = insertProjection(ctx, tx, h, q); err != nil {
		return LayoutReceipt{}, err
	}
	// Re-read actual inserted rows, reconstruct and verify durable state before
	// the marker flip, rather than just comparing the in-memory projection.
	actual, err := p.readProjection(ctx, tx, h)
	if err != nil {
		return LayoutReceipt{}, err
	}
	joined, err := p.joinProjection(h, actual)
	if err != nil || !persistv2.EqualJSON(h.Data, joined.Data) {
		return LayoutReceipt{}, ErrUnavailable
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO farm_storage_migrations(farm_id,owner_id,source_schema_version,source_revision,source_last_simulated_at,source_next_action_not_before,source_snapshot,source_sha256,target_storage_schema_version,codec_version,target_chunk_size,target_map_id,target_map_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,2,$9,$10,$11,$12) RETURNING migrated_at`, farm, owner, h.SchemaVersion, h.Revision, h.LastSimulatedAt, h.deadline, h.Data, expectedDigest[:], q.CodecVersion, q.ChunkSize, q.MapID, q.MapDigest).Scan(&r.MigratedAt); err != nil {
		return LayoutReceipt{}, dbError(err)
	}
	if err = checkOne(tx.ExecContext(ctx, "UPDATE farms SET storage_schema_version=2,snapshot=NULL WHERE farm_id=$1 AND owner_id=$2 AND revision=$3 AND storage_schema_version=1", farm, owner, expectedRevision)); err != nil {
		return LayoutReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return LayoutReceipt{}, dbError(err)
	}
	r.FarmID = farm
	r.SourceRevision = expectedRevision
	r.SourceSHA256 = expectedDigest
	r.CodecVersion = q.CodecVersion
	r.ChunkSize = q.ChunkSize
	r.MapID = q.MapID
	r.MapDigest = q.MapDigest
	r.MigratedAt = r.MigratedAt.UTC()
	return r, nil
}
