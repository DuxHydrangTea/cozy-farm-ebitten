package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"cozyfarm.local/golang/internal/mmo/persistv2"
)

// Framing v1: each SQL row has fixed-width (rank, primary key1, key2,
// metadata byte length), UTF-8 JSONB metadata, signed int64 payload length
// (-1 absent), and SHA256 of the exact present BYTEA. The final digest is
// SHA256(domain tag || the ordered fixed 32-byte row digests). JSONB is only
// typed storage metadata, never canonical V12/world payload. Both loader and
// fingerprint-only query reuse the same CTE, and the loader computes the
// digest over exactly the row hashes returned with its data in ONE statement.
// No archive snapshot/hash, raw client input or persisted digest is used.
const representationTag = "cozyfarm-storage-v2-framing-1\n"
const representationRowsCTE = `WITH owned AS MATERIALIZED (
 SELECT farm_id,owner_id,schema_version,revision,last_simulated_at,next_action_not_before,storage_schema_version FROM farms WHERE farm_id=$1 AND owner_id=$2 AND storage_schema_version=2 AND snapshot IS NULL
), records AS (
 SELECT 0 AS rk,0 AS k1,0 AS k2,
   pg_catalog.jsonb_build_object('farm_id',a.farm_id::text,'owner_id',a.owner_id::text,'schema',a.schema_version,'revision',a.revision,'cursor_us',(extract(epoch FROM a.last_simulated_at)*1000000)::bigint,'deadline_us',CASE WHEN a.next_action_not_before IS NULL THEN NULL ELSE (extract(epoch FROM a.next_action_not_before)*1000000)::bigint END,'layout',a.storage_schema_version) AS meta,NULL::bytea AS payload FROM owned a
 UNION ALL
 SELECT 1,0,0,pg_catalog.jsonb_build_object('codec',p.codec_version,'map_id',p.map_id,'map_digest',p.map_digest,'chunk_size',p.chunk_size,'object_count',p.object_count),p.aux FROM owned a JOIN farm_projections p ON p.farm_id=a.farm_id
 UNION ALL
 SELECT 2,0,0,pg_catalog.jsonb_build_object('layout',m.target_storage_schema_version,'codec',m.codec_version,'map_id',m.target_map_id,'map_digest',m.target_map_digest,'chunk_size',m.target_chunk_size),NULL::bytea FROM owned a JOIN farm_storage_migrations m ON m.farm_id=a.farm_id AND m.owner_id=a.owner_id
 UNION ALL
 SELECT 3,w.currency_id::integer,0,pg_catalog.jsonb_build_object('currency_id',w.currency_id,'balance',w.balance),NULL::bytea FROM owned a JOIN player_wallets w ON w.account_id=a.owner_id
 UNION ALL
 SELECT 4,CASE c.kind WHEN 'bag' THEN 1 WHEN 'shipping' THEN 2 WHEN 'warehouse' THEN 3 ELSE 99 END,0,CASE WHEN pg_catalog.jsonb_array_length(c.zero_ids)<=75 AND pg_catalog.pg_column_size(c.zero_ids)<=4096 THEN CASE WHEN pg_catalog.octet_length(c.zero_ids::text)<=4096 THEN pg_catalog.jsonb_build_object('container_id',c.container_id::text,'kind',c.kind,'presence',c.presence,'zero_ids',c.zero_ids) END END,NULL::bytea FROM owned a JOIN inventory_containers c ON c.account_id=a.owner_id
 UNION ALL
 SELECT 5,CASE c.kind WHEN 'bag' THEN 1 WHEN 'shipping' THEN 2 WHEN 'warehouse' THEN 3 ELSE 99 END,i.item_id,pg_catalog.jsonb_build_object('container_id',i.container_id::text,'kind',c.kind,'item_id',i.item_id,'quantity',i.quantity),NULL::bytea FROM owned a JOIN inventory_containers c ON c.account_id=a.owner_id JOIN inventory_items i ON i.container_id=c.container_id
 UNION ALL
 SELECT 6,c.chunk_y,c.chunk_x,pg_catalog.jsonb_build_object('x',c.chunk_x,'y',c.chunk_y),c.data FROM owned a JOIN farm_chunks c ON c.farm_id=a.farm_id
 UNION ALL
 SELECT 7,e.entity_order,0,pg_catalog.jsonb_build_object('kind',e.kind,'id',e.entity_id,'order',e.entity_order),e.data FROM owned a JOIN farm_entities e ON e.farm_id=a.farm_id
), frames AS MATERIALIZED (
 SELECT rk,k1,k2,pg_catalog.convert_to(meta::text,'UTF8') AS metadata,payload,
  (24+pg_catalog.octet_length(pg_catalog.convert_to(meta::text,'UTF8'))::bigint+coalesce(pg_catalog.octet_length(payload)::bigint,0)+CASE WHEN payload IS NULL THEN 0 ELSE 32 END) AS frame_size FROM records
), amounts AS MATERIALIZED (
 SELECT count(*) AS n,count(DISTINCT(rk,k1,k2)) AS unique_n,coalesce(sum(frame_size),0) AS total,
   bool_and(metadata IS NOT NULL AND k1>=0 AND k2>=0 AND ((rk IN (1,6,7))=(payload IS NOT NULL))) AS complete FROM frames
), bounded AS MATERIALIZED (
 SELECT f.* FROM frames f CROSS JOIN amounts a WHERE a.n BETWEEN 7 AND 65536 AND a.n=a.unique_n AND a.total BETWEEN 1 AND 67108864 AND a.complete
), hashed AS (
 SELECT rk,k1,k2,metadata,payload,frame_size,
   pg_catalog.sha256(pg_catalog.int4send(rk)||pg_catalog.int4send(k1)||pg_catalog.int4send(k2)||pg_catalog.int4send(pg_catalog.octet_length(metadata))||metadata||pg_catalog.int8send(coalesce(pg_catalog.octet_length(payload)::bigint,-1))||coalesce(pg_catalog.sha256(payload),''::bytea)) AS digest FROM bounded
)
`

const readRepresentationRowsSQL = representationRowsCTE + `SELECT rk,k1,k2,metadata,payload,frame_size,digest FROM hashed ORDER BY rk,k1,k2`
const fingerprintRepresentationSQL = representationRowsCTE + `, aggregate AS (
 SELECT count(*)::bigint AS rows,coalesce(sum(frame_size),0)::bigint AS size, (count(*) FILTER (WHERE rk=0)=1 AND count(*) FILTER (WHERE rk=1)=1 AND count(*) FILTER (WHERE rk=2)=1 AND count(*) FILTER (WHERE rk=3)=1 AND count(*) FILTER (WHERE rk=4)=3) AS complete, count(*) FILTER (WHERE rk IN (6,7)) AS spatial_rows,
 pg_catalog.sha256(pg_catalog.convert_to($3,'UTF8')||coalesce(pg_catalog.string_agg(digest,''::bytea ORDER BY rk,k1,k2),''::bytea)) AS digest FROM hashed
)
SELECT a.farm_id::text,a.owner_id::text,a.schema_version,a.revision,a.last_simulated_at,coalesce(p.codec_version,0),g.rows,g.size,g.digest,coalesce(g.complete AND m.target_storage_schema_version=2 AND m.codec_version=p.codec_version AND m.target_map_id=p.map_id AND m.target_map_digest=p.map_digest AND m.target_chunk_size=p.chunk_size AND (p.codec_version<>1 OR g.spatial_rows=0),false) FROM owned a CROSS JOIN aggregate g LEFT JOIN farm_projections p ON p.farm_id=a.farm_id LEFT JOIN farm_storage_migrations m ON m.farm_id=a.farm_id AND m.owner_id=a.owner_id`

type representationKey struct{ rank, k1, k2 int }

func (k representationKey) less(q representationKey) bool {
	return k.rank < q.rank || k.rank == q.rank && (k.k1 < q.k1 || k.k1 == q.k1 && k.k2 < q.k2)
}
func containerRank(kind string) int {
	switch kind {
	case persistv2.Bag:
		return 1
	case persistv2.Shipping:
		return 2
	case persistv2.Warehouse:
		return 3
	}
	return 99
}

type anchorFrame struct {
	FarmID     string `json:"farm_id"`
	OwnerID    string `json:"owner_id"`
	Schema     int    `json:"schema"`
	Revision   int64  `json:"revision"`
	CursorUS   int64  `json:"cursor_us"`
	DeadlineUS *int64 `json:"deadline_us"`
	Layout     int    `json:"layout"`
}

func (a anchorFrame) matches(h farmHeader) bool {
	return a.FarmID == h.FarmID && a.OwnerID == h.OwnerID && a.Schema == h.SchemaVersion && a.Revision == h.Revision && a.CursorUS == h.LastSimulatedAt.UnixMicro() && a.Layout == h.layout && (!h.deadline.Valid && a.DeadlineUS == nil || h.deadline.Valid && a.DeadlineUS != nil && *a.DeadlineUS == h.deadline.Time.UnixMicro())
}

type projectionFrame struct {
	Codec       int    `json:"codec"`
	MapID       string `json:"map_id"`
	MapDigest   string `json:"map_digest"`
	ChunkSize   int    `json:"chunk_size"`
	ObjectCount int    `json:"object_count"`
	Layout      int    `json:"layout"`
}
type walletFrame struct {
	CurrencyID int   `json:"currency_id"`
	Balance    int64 `json:"balance"`
}
type containerFrame struct {
	ID       string             `json:"container_id"`
	Kind     string             `json:"kind"`
	Presence persistv2.Presence `json:"presence"`
	ZeroIDs  []int              `json:"zero_ids"`
}
type itemFrame struct {
	ID       string `json:"container_id"`
	Kind     string `json:"kind"`
	ItemID   int    `json:"item_id"`
	Quantity int64  `json:"quantity"`
}
type chunkFrame struct {
	X int `json:"x"`
	Y int `json:"y"`
}
type entityFrame struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Order int    `json:"order"`
}

// readFramedProjection loads all active rows once from one statement in the
// owned transaction. Full reads are RR, mutation is RC with the existing
// owned anchor FOR UPDATE; no later hash query can observe a different set.
func readFramedProjection(ctx context.Context, tx *sql.Tx, h farmHeader) (persistv2.Projection, RepresentationFingerprint, error) {
	var out persistv2.Projection
	var rep RepresentationFingerprint
	fail := func() (persistv2.Projection, RepresentationFingerprint, error) {
		return persistv2.Projection{}, RepresentationFingerprint{}, ErrUnavailable
	}
	if h.layout != layoutEconomy {
		return fail()
	}
	rows, err := tx.QueryContext(ctx, readRepresentationRowsSQL, h.FarmID, h.OwnerID)
	if err != nil {
		return out, rep, dbError(err)
	}
	defer rows.Close()
	hasAnchor, hasProjection, hasMigration, hasWallet := false, false, false, false
	byKind := map[string]*persistv2.Container{}
	var migration projectionFrame
	previous := representationKey{-1, -1, -1}
	hash := sha256.New()
	_, _ = hash.Write([]byte(representationTag))
	rep.Layout = 2
	rep.Framing = 1
	for rows.Next() {
		var k representationKey
		var meta, payload, digest []byte
		var sz int64
		if err = rows.Scan(&k.rank, &k.k1, &k.k2, &meta, &payload, &sz, &digest); err != nil {
			return out, rep, dbError(err)
		}
		wantSize := int64(24 + len(meta) + len(payload))
		if payload != nil {
			wantSize += 32
		}
		if !previous.less(k) || len(digest) != 32 || len(meta) == 0 || sz != wantSize || sz <= 0 || rep.Rows >= MaxRepresentationRows || rep.Size > MaxRepresentationBytes-sz {
			return fail()
		}
		previous = k
		rep.Rows++
		rep.Size += sz
		_, _ = hash.Write(digest)
		switch k.rank {
		case 0:
			var a anchorFrame
			if hasAnchor || k.k1 != 0 || k.k2 != 0 || payload != nil || json.Unmarshal(meta, &a) != nil || !a.matches(h) {
				return fail()
			}
			hasAnchor = true
		case 1:
			var p projectionFrame
			if hasProjection || k.k1 != 0 || k.k2 != 0 || len(payload) == 0 || json.Unmarshal(meta, &p) != nil {
				return fail()
			}
			hasProjection = true
			out.CodecVersion = p.Codec
			out.MapID = p.MapID
			out.MapDigest = p.MapDigest
			out.ChunkSize = p.ChunkSize
			out.ObjectCount = p.ObjectCount
			out.Aux = payload
		case 2:
			if hasMigration || k.k1 != 0 || k.k2 != 0 || payload != nil || json.Unmarshal(meta, &migration) != nil || migration.Layout != layoutEconomy {
				return fail()
			}
			hasMigration = true
		case 3:
			var w walletFrame
			if hasWallet || k.k1 != 1 || k.k2 != 0 || payload != nil || json.Unmarshal(meta, &w) != nil || w.CurrencyID != 1 {
				return fail()
			}
			hasWallet = true
			out.Wallet = w.Balance
		case 4:
			var c containerFrame
			if payload != nil || json.Unmarshal(meta, &c) != nil || c.ID != containerID(h.FarmID, c.Kind) || containerRank(c.Kind) != k.k1 || k.k1 < 1 || k.k1 > 3 || k.k2 != 0 || byKind[c.Kind] != nil {
				return fail()
			}
			if len(c.ZeroIDs) == 0 {
				c.ZeroIDs = nil
			}
			byKind[c.Kind] = &persistv2.Container{Kind: c.Kind, Presence: c.Presence, ZeroIDs: c.ZeroIDs}
		case 5:
			var i itemFrame
			if payload != nil || json.Unmarshal(meta, &i) != nil || i.ID != containerID(h.FarmID, i.Kind) || containerRank(i.Kind) != k.k1 || i.ItemID != k.k2 || byKind[i.Kind] == nil {
				return fail()
			}
			c := byKind[i.Kind]
			c.Items = append(c.Items, persistv2.Item{ID: i.ItemID, Quantity: i.Quantity})
		case 6:
			var c chunkFrame
			if len(payload) == 0 || json.Unmarshal(meta, &c) != nil || c.X != k.k2 || c.Y != k.k1 {
				return fail()
			}
			out.Chunks = append(out.Chunks, persistv2.Chunk{X: c.X, Y: c.Y, Data: payload})
		case 7:
			var e entityFrame
			if len(payload) == 0 || json.Unmarshal(meta, &e) != nil || e.Order != k.k1 || k.k2 != 0 {
				return fail()
			}
			out.Entities = append(out.Entities, persistv2.Entity{Kind: e.Kind, ID: e.ID, Order: e.Order, Data: payload})
		default:
			return fail()
		}
	}
	if err = rows.Err(); err != nil {
		return out, rep, dbError(err)
	}
	if err = rows.Close(); err != nil {
		return out, rep, dbError(err)
	}
	if !hasAnchor || !hasProjection || !hasMigration || !hasWallet || len(byKind) != 3 || migration.Codec != out.CodecVersion || migration.MapID != out.MapID || migration.MapDigest != out.MapDigest || migration.ChunkSize != out.ChunkSize {
		return fail()
	}
	for _, k := range []string{persistv2.Bag, persistv2.Shipping, persistv2.Warehouse} {
		if byKind[k] == nil {
			return fail()
		}
		out.Containers = append(out.Containers, *byKind[k])
	}
	if persistv2.ValidateProjection(out) != nil {
		return fail()
	}
	if out.CodecVersion != persistv2.EconomyCodecVersion && out.CodecVersion != persistv2.HybridCodecVersion {
		return fail()
	}
	rep.Codec = uint16(out.CodecVersion)
	copy(rep.Digest[:], hash.Sum(nil))
	if !rep.Valid() {
		return fail()
	}
	return out, rep, nil
}

// The freshness query reads the same ordered row digests but sends only one
// aggregate proof. Incomplete/corrupt rows will not match the previously
// validated proof. The owner predicate is part of the same statement.
func (p *Postgres) getRepresentationFingerprint(ctx context.Context, owner, farm string) (FarmFingerprint, error) {
	v, err := queryRepresentationFingerprint(ctx, p.db, owner, farm)
	if errors.Is(err, ErrRepresentationDrift) {
		// Legacy full-read fallback retains its usual unavailable result.
		return FarmFingerprint{}, ErrUnavailable
	}
	return v, err
}

type representationQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Unlike the public fingerprint helper, this accepts the already-owned
// transaction. Only a successful query with absent/invalid authoritative rows
// is definite drift; database/transport failures remain unresolved.
func queryRepresentationFingerprint(ctx context.Context, q representationQueryer, owner, farm string) (FarmFingerprint, error) {
	var v FarmFingerprint
	var codec int
	var complete bool
	var n, size int64
	var digest []byte
	err := q.QueryRowContext(ctx, fingerprintRepresentationSQL, farm, owner, representationTag).Scan(&v.FarmID, &v.OwnerID, &v.SchemaVersion, &v.Revision, &v.LastSimulatedAt, &codec, &n, &size, &digest, &complete)
	if err != nil {
		e := dbError(err)
		if errors.Is(e, ErrNotFound) {
			return FarmFingerprint{}, ErrRepresentationDrift
		}
		return FarmFingerprint{}, e
	}
	if v.FarmID != farm || v.OwnerID != owner {
		return FarmFingerprint{}, ErrForbidden
	}
	if !complete || v.SchemaVersion != 12 || v.Revision < 0 || v.LastSimulatedAt.IsZero() || n <= 0 || n > MaxRepresentationRows || size <= 0 || size > MaxRepresentationBytes || len(digest) != sha256.Size || (codec != persistv2.EconomyCodecVersion && codec != persistv2.HybridCodecVersion) {
		return FarmFingerprint{}, ErrRepresentationDrift
	}
	v.LastSimulatedAt = v.LastSimulatedAt.UTC()
	v.Representation = RepresentationFingerprint{Layout: 2, Codec: uint16(codec), Framing: 1, Rows: uint32(n), Size: size}
	copy(v.Representation.Digest[:], digest)
	if !v.Representation.Valid() {
		return FarmFingerprint{}, ErrRepresentationDrift
	}
	return v, nil
}
