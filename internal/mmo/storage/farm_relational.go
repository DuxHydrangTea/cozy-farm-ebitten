package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

const (
	farmFormatLegacySnapshot = 0
	farmFormatRelational     = 1
)

// FarmStateRecord is an authoritative decoded farm read from relational tables
// (or a legacy raw snapshot when storage_format = 0 holds non-River test JSON).
type FarmStateRecord struct {
	FarmID, OwnerID string
	SchemaVersion   int
	Revision        int64
	LastSimulatedAt time.Time
	CoreDigest      [32]byte
	Relational      bool
	State           *r.State
	CachedJSON      []byte
	RawLegacy       []byte
}

// StateMutatorInput provides locked metadata and an on-demand relational loader
// to a domain state mutator. If the caller already holds a verified in-memory
// State at Meta.Revision, Meta.LastSimulatedAt and CoreDigest (with Relational
// true), it may clone that State directly without calling LoadState.
type StateMutatorInput struct {
	Meta       FarmCommandMetadata
	CoreDigest [32]byte
	Relational bool
	LoadState  func() (*r.State, error)
}

// StateMutationOutput carries the validated next State, its domain-recorded
// dirty tile/object set (no post-hoc snapshot diffing), and whether core JSON
// metadata outside scalars/tiles/objects needs updating.
type StateMutationOutput struct {
	NextState       *r.State
	Dirty           r.StateDirtySet
	HasDirty        bool
	WriteCore       bool
	CoreJSON        []byte
	LastSimulatedAt time.Time
	Response        []byte
}

// StateMutator executes deterministic gameplay under the farm row lock.
type StateMutator func(StateMutatorInput) (StateMutationOutput, error)

// StructuredFarmRepository persists farms across farms, farm_tiles and
// farm_objects using direct domain dirty tracking rather than monolithic
// full-snapshot JSON rewrites.
type StructuredFarmRepository interface {
	ReadFarmState(ctx context.Context, ownerID, farmID string) (FarmStateRecord, error)
	ApplyFarmState(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, mutate StateMutator) (Receipt, error)
	MigrateLegacyFarms(ctx context.Context) (int, error)
}

var _ StructuredFarmRepository = (*Postgres)(nil)

// PostgresInstance identifies the unwrapped concrete *Postgres repository so
// callers can avoid bypassing fault-injection test decorators that embed *Postgres.
func (p *Postgres) PostgresInstance() *Postgres { return p }

type objectMetaDTO struct {
	Herd        []r.Animal         `json:"herd,omitempty"`
	EmptyHerd   bool               `json:"emptyHerd,omitempty"`
	Hive        *r.HiveMeta        `json:"hive,omitempty"`
	PlantedTree *r.PlantedTreeMeta `json:"plantedTree,omitempty"`
	Pen         *r.PenMeta         `json:"pen,omitempty"`
	Processing  *r.ProcessingQueue `json:"processing,omitempty"`
}

func encodeObjectMeta(o r.Object) (string, error) {
	emptyNonNilHerd := o.Herd != nil && len(o.Herd) == 0
	if len(o.Herd) == 0 && !emptyNonNilHerd && o.Hive == nil && o.PlantedTree == nil && o.Pen == nil && o.Processing == nil {
		return "", nil
	}
	dto := objectMetaDTO{
		Herd:        o.Herd,
		EmptyHerd:   emptyNonNilHerd,
		Hive:        o.Hive,
		PlantedTree: o.PlantedTree,
		Pen:         o.Pen,
		Processing:  o.Processing,
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func applyObjectMeta(o *r.Object, raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	if !json.Valid(raw) {
		return ErrUnavailable
	}
	var dto objectMetaDTO
	if err := json.Unmarshal(raw, &dto); err != nil {
		return ErrUnavailable
	}
	switch {
	case len(dto.Herd) > 0:
		o.Herd = dto.Herd
	case dto.EmptyHerd:
		o.Herd = []r.Animal{}
	default:
		o.Herd = nil
	}
	o.Hive = dto.Hive
	o.PlantedTree = dto.PlantedTree
	o.Pen = dto.Pen
	o.Processing = dto.Processing
	return nil
}

// validRawTotalXP mirrors domain's canonical total_xp JSON key check so raw
// malformed XP payloads are never misclassified as playable V12 states.
func validRawTotalXP(raw []byte) bool {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return false
	}
	xpCount := 0
	for k, v := range top {
		if strings.EqualFold(k, "total_xp") {
			xpCount++
			if k != "total_xp" || xpCount > 1 || len(v) == 0 {
				return false
			}
			for _, c := range v {
				if c < '0' || c > '9' {
					return false
				}
			}
			if _, err := strconv.ParseInt(string(v), 10, 64); err != nil {
				return false
			}
		}
	}
	return true
}

func tryDecodePlayableV12(raw []byte, schemaVersion int, lastSim time.Time) (*r.State, bool) {
	if schemaVersion != r.UnitEconomySaveVersion || len(raw) == 0 || len(raw) > SnapshotLimit || lastSim.IsZero() || !json.Valid(raw) {
		return nil, false
	}
	var s r.State
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, false
	}
	if s.Version != r.UnitEconomySaveVersion || !s.UnitEconomyActive() || s.Realtime == nil ||
		!lastSim.UTC().Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		return nil, false
	}
	if !validRawTotalXP(raw) {
		return nil, false
	}
	if err := s.ValidateLoaded(); err != nil {
		return nil, false
	}
	return &s, true
}

func validScalarsForSQL(v r.StateScalars) bool {
	return !math.IsNaN(v.PlayerX) && !math.IsInf(v.PlayerX, 0) &&
		!math.IsNaN(v.PlayerY) && !math.IsInf(v.PlayerY, 0) &&
		v.TotalXP >= 0
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func upsertFarmTilesTx(ctx context.Context, tx sqlExecer, farmID string, tiles []r.DirtyTile) error {
	if len(tiles) == 0 {
		return nil
	}
	n := len(tiles)
	cellIDs := make([]int32, n)
	cropIDs := make([]int16, n)
	planted := make([]bool, n)
	bare := make([]bool, n)
	orchardPicked := make([]bool, n)
	firstMin := make([]int64, n)
	moist := make([]float64, n)
	growth := make([]float64, n)
	for i, t := range tiles {
		if t.CellID < 0 || t.CellID >= r.Size || math.IsNaN(t.Plot.Moist) || math.IsInf(t.Plot.Moist, 0) ||
			math.IsNaN(t.Plot.Growth) || math.IsInf(t.Plot.Growth, 0) {
			return ErrInvalid
		}
		cellIDs[i] = int32(t.CellID)
		cropIDs[i] = int16(t.Plot.Crop)
		planted[i] = t.Plot.Planted
		bare[i] = t.Plot.Bare
		orchardPicked[i] = t.Plot.OrchardPicked
		firstMin[i] = int64(t.Plot.FirstRealtimeGrowthMinute)
		moist[i] = t.Plot.Moist
		growth[i] = t.Plot.Growth
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO farm_tiles (
    farm_id, cell_id, crop_id, planted, bare, orchard_picked, first_realtime_growth_minute, moist, growth
)
SELECT
    $1::uuid, u.cell_id, u.crop_id, u.planted, u.bare, u.orchard_picked, u.first_min, u.moist, u.growth
FROM UNNEST(
    $2::int4[], $3::int2[], $4::bool[], $5::bool[], $6::bool[], $7::int8[], $8::float8[], $9::float8[]
) AS u(cell_id, crop_id, planted, bare, orchard_picked, first_min, moist, growth)
ON CONFLICT (farm_id, cell_id) DO UPDATE SET
    crop_id = EXCLUDED.crop_id,
    planted = EXCLUDED.planted,
    bare = EXCLUDED.bare,
    orchard_picked = EXCLUDED.orchard_picked,
    first_realtime_growth_minute = EXCLUDED.first_realtime_growth_minute,
    moist = EXCLUDED.moist,
    growth = EXCLUDED.growth`,
		farmID, cellIDs, cropIDs, planted, bare, orchardPicked, firstMin, moist, growth)
	return dbError(err)
}

func deleteFarmTilesTx(ctx context.Context, tx sqlExecer, farmID string, cellIDs []int) error {
	if len(cellIDs) == 0 {
		return nil
	}
	ids := make([]int32, len(cellIDs))
	for i, id := range cellIDs {
		ids[i] = int32(id)
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM farm_tiles WHERE farm_id = $1 AND cell_id = ANY($2::int4[])`, farmID, ids)
	return dbError(err)
}

func upsertFarmObjectsTx(ctx context.Context, tx sqlExecer, farmID string, objects []r.DirtyObject) error {
	if len(objects) == 0 {
		return nil
	}
	n := len(objects)
	slots := make([]int32, n)
	kinds := make([]int16, n)
	footRows := make([]int16, n)
	footCols := make([]int16, n)
	subRows := make([]int16, n)
	subCols := make([]int16, n)
	stored := make([]int64, n)
	work := make([]int64, n)
	levels := make([]int64, n)
	feeds := make([]int64, n)
	legacyGoods := make([]int64, n)
	chopDamage := make([]int64, n)
	workDue := make([]int64, n)
	warehouseIDs := make([]string, n)
	warehouseLevels := make([]int64, n)
	typeIDs := make([]string, n)
	metas := make([]string, n)

	for i, item := range objects {
		o := item.Object
		if item.SlotIndex < 0 || item.SlotIndex >= r.Size || !o.Foot.Valid() || o.Kind < 0 {
			return ErrInvalid
		}
		metaStr, err := encodeObjectMeta(o)
		if err != nil {
			return ErrInvalid
		}
		slots[i] = int32(item.SlotIndex)
		kinds[i] = int16(o.Kind)
		footRows[i] = int16(o.Foot.Row)
		footCols[i] = int16(o.Foot.Col)
		subRows[i] = int16(o.SubRow)
		subCols[i] = int16(o.SubCol)
		stored[i] = int64(o.Stored)
		work[i] = int64(o.Work)
		levels[i] = int64(o.Level)
		feeds[i] = int64(o.Feed)
		legacyGoods[i] = int64(o.LegacyGoods)
		chopDamage[i] = int64(o.ChopDamage)
		workDue[i] = int64(o.RealtimeWorkDueMinute)
		warehouseIDs[i] = strconv.FormatUint(o.WarehouseID, 10)
		warehouseLevels[i] = int64(o.WarehouseLevel)
		typeIDs[i] = o.TypeID
		metas[i] = metaStr
	}

	_, err := tx.ExecContext(ctx, `
INSERT INTO farm_objects (
    farm_id, slot_index, kind, foot_row, foot_col, sub_row, sub_col,
    stored, work, level, feed, legacy_goods, chop_damage, realtime_work_due_minute,
    warehouse_id, warehouse_level, type_id, meta
)
SELECT
    $1::uuid, u.slot_index, u.kind, u.foot_row, u.foot_col, u.sub_row, u.sub_col,
    u.stored, u.work, u.level, u.feed, u.legacy_goods, u.chop_damage, u.work_due,
    u.warehouse_id::numeric(20, 0), u.warehouse_level, u.type_id,
    CASE WHEN u.meta = '' THEN NULL ELSE convert_to(u.meta, 'UTF8') END
FROM UNNEST(
    $2::int4[], $3::int2[], $4::int2[], $5::int2[], $6::int2[], $7::int2[],
    $8::int8[], $9::int8[], $10::int8[], $11::int8[], $12::int8[], $13::int8[], $14::int8[],
    $15::text[], $16::int8[], $17::text[], $18::text[]
) AS u(
    slot_index, kind, foot_row, foot_col, sub_row, sub_col,
    stored, work, level, feed, legacy_goods, chop_damage, work_due,
    warehouse_id, warehouse_level, type_id, meta
)
ON CONFLICT (farm_id, slot_index) DO UPDATE SET
    kind = EXCLUDED.kind,
    foot_row = EXCLUDED.foot_row,
    foot_col = EXCLUDED.foot_col,
    sub_row = EXCLUDED.sub_row,
    sub_col = EXCLUDED.sub_col,
    stored = EXCLUDED.stored,
    work = EXCLUDED.work,
    level = EXCLUDED.level,
    feed = EXCLUDED.feed,
    legacy_goods = EXCLUDED.legacy_goods,
    chop_damage = EXCLUDED.chop_damage,
    realtime_work_due_minute = EXCLUDED.realtime_work_due_minute,
    warehouse_id = EXCLUDED.warehouse_id,
    warehouse_level = EXCLUDED.warehouse_level,
    type_id = EXCLUDED.type_id,
    meta = EXCLUDED.meta`,
		farmID, slots, kinds, footRows, footCols, subRows, subCols,
		stored, work, levels, feeds, legacyGoods, chopDamage, workDue,
		warehouseIDs, warehouseLevels, typeIDs, metas)
	return dbError(err)
}

func truncateFarmObjectsTx(ctx context.Context, tx sqlExecer, farmID string, fromSlot int) error {
	if fromSlot < 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM farm_objects WHERE farm_id = $1 AND slot_index >= $2`, farmID, fromSlot)
	return dbError(err)
}

func writeFullRelationalFarmTx(ctx context.Context, tx sqlExecer, snap Snapshot, s *r.State, replaceExisting bool) error {
	core, scalars, tiles, objects, err := s.SplitRelational()
	if err != nil || len(core) == 0 || len(core) > SnapshotLimit || !validScalarsForSQL(scalars) {
		return ErrInvalid
	}
	coreSum := sha256.Sum256(core)
	var cachedSize any
	var cachedDigest any
	if len(snap.Data) > 0 && len(snap.Data) <= SnapshotLimit {
		fullSum := sha256.Sum256(snap.Data)
		cachedSize = len(snap.Data)
		cachedDigest = fullSum[:]
	}
	if replaceExisting {
		if _, err = tx.ExecContext(ctx, `DELETE FROM farm_tiles WHERE farm_id = $1`, snap.FarmID); err != nil {
			return dbError(err)
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM farm_objects WHERE farm_id = $1`, snap.FarmID); err != nil {
			return dbError(err)
		}
		res, err := tx.ExecContext(ctx, `
UPDATE farms SET
    schema_version = $1,
    revision = $2,
    last_simulated_at = $3,
    snapshot = $4,
    storage_format = 1,
    player_x = $5,
    player_y = $6,
    coins = $7,
    wood = $8,
    harvest = $9,
    can_water = $10,
    can_level = $11,
    next_animal = $12,
    minutes = $13,
    phase = $14,
    remaining = $15,
    weather_seed = $16,
    total_xp = $17,
    core_sha256 = $18,
    cached_json_size = $19,
    cached_json_digest = $20
WHERE farm_id = $21 AND owner_id = $22`,
			snap.SchemaVersion, snap.Revision, snap.LastSimulatedAt.UTC(), core,
			scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
			scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes, scalars.Phase,
			scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
			coreSum[:], cachedSize, cachedDigest, snap.FarmID, snap.OwnerID)
		if err != nil {
			return dbError(err)
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return ErrStaleRevision
		}
	} else {
		if _, err = tx.ExecContext(ctx, `
INSERT INTO farms (
    farm_id, owner_id, schema_version, revision, last_simulated_at, snapshot,
    storage_format, player_x, player_y, coins, wood, harvest, can_water, can_level,
    next_animal, minutes, phase, remaining, weather_seed, total_xp,
    core_sha256, cached_json_size, cached_json_digest
) VALUES (
    $1, $2, $3, $4, $5, $6,
    1, $7, $8, $9, $10, $11, $12, $13,
    $14, $15, $16, $17, $18, $19,
    $20, $21, $22
)`,
			snap.FarmID, snap.OwnerID, snap.SchemaVersion, snap.Revision, snap.LastSimulatedAt.UTC(), core,
			scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
			scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes, scalars.Phase,
			scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
			coreSum[:], cachedSize, cachedDigest); err != nil {
			return dbError(err)
		}
	}
	if err = upsertFarmTilesTx(ctx, tx, snap.FarmID, tiles); err != nil {
		return err
	}
	return upsertFarmObjectsTx(ctx, tx, snap.FarmID, objects)
}

func (p *Postgres) hasRelationalSchema(ctx context.Context, q sqlExecer) bool {
	var exists bool
	if err := q.QueryRowContext(ctx, `SELECT to_regclass('farm_tiles') IS NOT NULL`).Scan(&exists); err != nil {
		return false
	}
	return exists
}

const relationalHeaderColumns = `
farm_id::text, owner_id::text, schema_version, revision, last_simulated_at,
storage_format, snapshot, player_x, player_y, coins, wood, harvest,
can_water, can_level, next_animal, minutes, phase, remaining, weather_seed, total_xp,
core_sha256, cached_json_size, cached_json_digest`

type relationalHeaderRow struct {
	farmID, ownerID  string
	schemaVersion    int
	revision         int64
	lastSimulatedAt  time.Time
	format           int
	snapshot         []byte
	scalars          r.StateScalars
	coreSHA          []byte
	cachedJSONSize   sql.NullInt64
	cachedJSONDigest []byte
}

func scanRelationalHeader(row scanner) (relationalHeaderRow, error) {
	var h relationalHeaderRow
	var seed64 int64
	err := row.Scan(
		&h.farmID, &h.ownerID, &h.schemaVersion, &h.revision, &h.lastSimulatedAt,
		&h.format, &h.snapshot, &h.scalars.PlayerX, &h.scalars.PlayerY,
		&h.scalars.Coins, &h.scalars.Wood, &h.scalars.Harvest,
		&h.scalars.Can, &h.scalars.Level, &h.scalars.NextAnimal,
		&h.scalars.Minutes, &h.scalars.Phase, &h.scalars.Remaining, &seed64, &h.scalars.TotalXP,
		&h.coreSHA, &h.cachedJSONSize, &h.cachedJSONDigest,
	)
	if err != nil {
		return relationalHeaderRow{}, dbError(err)
	}
	h.lastSimulatedAt = h.lastSimulatedAt.UTC()
	if !validUUID(h.farmID) || !validUUID(h.ownerID) || h.schemaVersion <= 0 ||
		int64(h.schemaVersion) > math.MaxInt32 || h.revision < 0 || h.lastSimulatedAt.IsZero() ||
		len(h.snapshot) == 0 || len(h.snapshot) > SnapshotLimit || !json.Valid(h.snapshot) ||
		seed64 < 0 || seed64 > math.MaxUint32 {
		return relationalHeaderRow{}, ErrUnavailable
	}
	h.scalars.Seed = uint32(seed64)
	if h.format == farmFormatRelational {
		sum := sha256.Sum256(h.snapshot)
		if len(h.coreSHA) != sha256.Size || !bytes.Equal(h.coreSHA, sum[:]) {
			return relationalHeaderRow{}, ErrUnavailable
		}
	}
	return h, nil
}

func loadRelationalChildrenTx(ctx context.Context, q sqlExecer, farmID string) ([]r.DirtyTile, []r.DirtyObject, error) {
	tileRows, err := q.QueryContext(ctx, `
SELECT cell_id, crop_id, planted, bare, orchard_picked, first_realtime_growth_minute, moist, growth
FROM farm_tiles WHERE farm_id = $1`, farmID)
	if err != nil {
		return nil, nil, dbError(err)
	}
	var tiles []r.DirtyTile
	for tileRows.Next() {
		var cellID int
		var cropID int16
		var firstMin int64
		var plot r.Plot
		if err = tileRows.Scan(&cellID, &cropID, &plot.Planted, &plot.Bare, &plot.OrchardPicked, &firstMin, &plot.Moist, &plot.Growth); err != nil {
			tileRows.Close()
			return nil, nil, dbError(err)
		}
		if cropID < 0 || cropID > math.MaxUint8 {
			tileRows.Close()
			return nil, nil, ErrUnavailable
		}
		plot.Crop = r.Crop(cropID)
		plot.FirstRealtimeGrowthMinute = int(firstMin)
		tiles = append(tiles, r.DirtyTile{CellID: cellID, Plot: plot})
	}
	if err = tileRows.Err(); err != nil {
		tileRows.Close()
		return nil, nil, dbError(err)
	}
	tileRows.Close()

	objRows, err := q.QueryContext(ctx, `
SELECT slot_index, kind, foot_row, foot_col, sub_row, sub_col,
       stored, work, level, feed, legacy_goods, chop_damage, realtime_work_due_minute,
       warehouse_id::text, warehouse_level, type_id, meta
FROM farm_objects WHERE farm_id = $1 ORDER BY slot_index ASC`, farmID)
	if err != nil {
		return nil, nil, dbError(err)
	}
	var objects []r.DirtyObject
	for objRows.Next() {
		var slot int
		var kind, fRow, fCol, sRow, sCol int16
		var stored, work, level, feed, legacyGoods, chopDamage, workDue, whLevel int64
		var whIDStr, typeID string
		var metaRaw []byte
		if err = objRows.Scan(
			&slot, &kind, &fRow, &fCol, &sRow, &sCol,
			&stored, &work, &level, &feed, &legacyGoods, &chopDamage, &workDue,
			&whIDStr, &whLevel, &typeID, &metaRaw,
		); err != nil {
			objRows.Close()
			return nil, nil, dbError(err)
		}
		whID, parseErr := strconv.ParseUint(whIDStr, 10, 64)
		if parseErr != nil || kind < 0 {
			objRows.Close()
			return nil, nil, ErrUnavailable
		}
		obj := r.Object{
			Kind:                  r.Kind(kind),
			Foot:                  r.At(int(fRow), int(fCol)),
			SubRow:                int(sRow),
			SubCol:                int(sCol),
			Stored:                int(stored),
			Work:                  int(work),
			Level:                 int(level),
			Feed:                  int(feed),
			LegacyGoods:           int(legacyGoods),
			ChopDamage:            int(chopDamage),
			RealtimeWorkDueMinute: int(workDue),
			WarehouseID:           whID,
			WarehouseLevel:        int(whLevel),
			TypeID:                typeID,
		}
		if err = applyObjectMeta(&obj, metaRaw); err != nil {
			objRows.Close()
			return nil, nil, err
		}
		objects = append(objects, r.DirtyObject{SlotIndex: slot, Object: obj})
	}
	if err = objRows.Err(); err != nil {
		objRows.Close()
		return nil, nil, dbError(err)
	}
	objRows.Close()
	return tiles, objects, nil
}

func assembleValidatedRelationalState(h relationalHeaderRow, tiles []r.DirtyTile, objects []r.DirtyObject) (*r.State, error) {
	if h.schemaVersion != r.UnitEconomySaveVersion || !validRawTotalXP(h.snapshot) {
		return nil, ErrUnavailable
	}
	s, err := r.AssembleRelational(h.snapshot, h.scalars, tiles, objects)
	if err != nil {
		return nil, ErrUnavailable
	}
	if s.Version != h.schemaVersion || !s.UnitEconomyActive() || s.Realtime == nil ||
		!h.lastSimulatedAt.Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		return nil, ErrUnavailable
	}
	if err = s.ValidateLoaded(); err != nil {
		return nil, ErrUnavailable
	}
	return s, nil
}

// ReadFarmState loads the authoritative farm from the 3 relational tables
// under a consistent REPEATABLE READ snapshot (or decodes a legacy format-0 row).
func (p *Postgres) ReadFarmState(ctx context.Context, ownerID, farmID string) (FarmStateRecord, error) {
	if p == nil || p.db == nil || ctx == nil || !validUUID(ownerID) || !validUUID(farmID) {
		return FarmStateRecord{}, ErrInvalid
	}
	if !p.hasRelationalSchema(ctx, p.db) {
		snap, err := p.getLegacySnapshot(ctx, ownerID, farmID)
		if err != nil {
			return FarmStateRecord{}, err
		}
		if s, ok := tryDecodePlayableV12(snap.Data, snap.SchemaVersion, snap.LastSimulatedAt); ok {
			return FarmStateRecord{FarmID: snap.FarmID, OwnerID: snap.OwnerID, SchemaVersion: snap.SchemaVersion, Revision: snap.Revision, LastSimulatedAt: snap.LastSimulatedAt, State: s, CachedJSON: snap.Data}, nil
		}
		return FarmStateRecord{FarmID: snap.FarmID, OwnerID: snap.OwnerID, SchemaVersion: snap.SchemaVersion, Revision: snap.Revision, LastSimulatedAt: snap.LastSimulatedAt, RawLegacy: snap.Data}, nil
	}

	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return FarmStateRecord{}, dbError(err)
	}
	defer tx.Rollback()

	h, err := scanRelationalHeader(tx.QueryRowContext(ctx, "SELECT "+relationalHeaderColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID))
	if errors.Is(err, ErrNotFound) {
		return FarmStateRecord{}, ErrForbidden
	}
	if err != nil {
		return FarmStateRecord{}, err
	}

	if h.format == farmFormatLegacySnapshot {
		_ = tx.Commit()
		raw := bytes.Clone(h.snapshot)
		if s, ok := tryDecodePlayableV12(raw, h.schemaVersion, h.lastSimulatedAt); ok {
			return FarmStateRecord{FarmID: h.farmID, OwnerID: h.ownerID, SchemaVersion: h.schemaVersion, Revision: h.revision, LastSimulatedAt: h.lastSimulatedAt, State: s, CachedJSON: raw}, nil
		}
		return FarmStateRecord{FarmID: h.farmID, OwnerID: h.ownerID, SchemaVersion: h.schemaVersion, Revision: h.revision, LastSimulatedAt: h.lastSimulatedAt, RawLegacy: raw}, nil
	}

	tiles, objects, err := loadRelationalChildrenTx(ctx, tx, h.farmID)
	if err != nil {
		return FarmStateRecord{}, err
	}
	if err = tx.Commit(); err != nil {
		return FarmStateRecord{}, dbError(err)
	}
	s, err := assembleValidatedRelationalState(h, tiles, objects)
	if err != nil {
		return FarmStateRecord{}, err
	}
	var coreDigest [32]byte
	copy(coreDigest[:], h.coreSHA)
	return FarmStateRecord{
		FarmID:          h.farmID,
		OwnerID:         h.ownerID,
		SchemaVersion:   h.schemaVersion,
		Revision:        h.revision,
		LastSimulatedAt: h.lastSimulatedAt,
		CoreDigest:      coreDigest,
		Relational:      true,
		State:           s,
	}, nil
}

// ApplyFarmState executes a gameplay state mutation and flushes only the
// recorded dirty farm_tiles / farm_objects rows plus farms scalars/core.
func (p *Postgres) ApplyFarmState(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, requestHash [32]byte, cooldown *CooldownPolicy, mutate StateMutator) (Receipt, error) {
	if !p.validCommand(ctx, ownerID, farmID, requestID, expectedRevision, cooldown) || mutate == nil {
		return Receipt{}, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, dbError(err)
	}
	defer tx.Rollback()

	m, prior, gate, err := lockFarmCommand(ctx, tx, ownerID, farmID, requestID, expectedRevision, requestHash, cooldown)
	if err != nil {
		return Receipt{}, err
	}
	if prior != nil {
		if err = tx.Commit(); err != nil {
			return Receipt{}, dbError(err)
		}
		return *prior, nil
	}

	var format int
	var storedCoreSHA, actualSnapSHA []byte
	err = tx.QueryRowContext(ctx, `
SELECT storage_format, core_sha256, pg_catalog.sha256(snapshot)
FROM farms WHERE farm_id = $1 AND owner_id = $2 AND revision = $3`,
		farmID, ownerID, m.Revision).Scan(&format, &storedCoreSHA, &actualSnapSHA)
	if errors.Is(err, sql.ErrNoRows) || len(actualSnapSHA) != sha256.Size {
		return Receipt{}, ErrUnavailable
	}
	if err != nil {
		return Receipt{}, dbError(err)
	}
	var coreDigest [32]byte
	if format == farmFormatRelational {
		if len(storedCoreSHA) != sha256.Size || !bytes.Equal(storedCoreSHA, actualSnapSHA) {
			return Receipt{}, ErrUnavailable
		}
		copy(coreDigest[:], storedCoreSHA)
	}

	loadLocked := func() (*r.State, error) {
		h, loadErr := scanRelationalHeader(tx.QueryRowContext(ctx, "SELECT "+relationalHeaderColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2 AND revision=$3", farmID, ownerID, m.Revision))
		if loadErr != nil {
			return nil, loadErr
		}
		if h.format == farmFormatLegacySnapshot {
			s, ok := tryDecodePlayableV12(h.snapshot, h.schemaVersion, h.lastSimulatedAt)
			if !ok {
				return nil, ErrUnavailable
			}
			return s, nil
		}
		tiles, objects, loadErr := loadRelationalChildrenTx(ctx, tx, farmID)
		if loadErr != nil {
			return nil, loadErr
		}
		return assembleValidatedRelationalState(h, tiles, objects)
	}

	out, err := mutate(StateMutatorInput{
		Meta:       m,
		CoreDigest: coreDigest,
		Relational: format == farmFormatRelational,
		LoadState:  loadLocked,
	})
	if err != nil {
		return Receipt{}, err
	}
	if err = ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if out.NextState == nil || out.LastSimulatedAt.Before(m.LastSimulatedAt) ||
		len(out.Response) == 0 || len(out.Response) > ResponseLimit {
		return Receipt{}, ErrInvalid
	}

	nextRev := m.Revision + 1
	nextSim := out.LastSimulatedAt.UTC()
	var nextCooldown any
	if cooldown != nil {
		after := cooldown.Now().UTC()
		if after.IsZero() || after.Before(gate) || after.Before(nextSim) {
			return Receipt{}, ErrClockBackwards
		}
		nextCooldown = ceilPostgresMicros(after.Add(cooldown.Recovery))
	}

	if format == farmFormatLegacySnapshot || !out.HasDirty {
		snap := Snapshot{
			FarmID:          m.FarmID,
			OwnerID:         m.OwnerID,
			SchemaVersion:   out.NextState.Version,
			Revision:        nextRev,
			LastSimulatedAt: nextSim,
		}
		if err = writeFullRelationalFarmTx(ctx, tx, snap, out.NextState, true); err != nil {
			return Receipt{}, err
		}
		if cooldown != nil {
			if _, err = tx.ExecContext(ctx, `UPDATE farms SET next_action_not_before = $1 WHERE farm_id = $2`, nextCooldown, farmID); err != nil {
				return Receipt{}, dbError(err)
			}
		}
	} else {
		if err = deleteFarmTilesTx(ctx, tx, farmID, out.Dirty.DeleteTiles); err != nil {
			return Receipt{}, err
		}
		if err = upsertFarmTilesTx(ctx, tx, farmID, out.Dirty.UpsertTiles); err != nil {
			return Receipt{}, err
		}
		if err = truncateFarmObjectsTx(ctx, tx, farmID, out.Dirty.TruncateObjectsFrom); err != nil {
			return Receipt{}, err
		}
		if err = upsertFarmObjectsTx(ctx, tx, farmID, out.Dirty.UpsertObjects); err != nil {
			return Receipt{}, err
		}
		scalars := out.NextState.Scalars()
		if !validScalarsForSQL(scalars) {
			return Receipt{}, ErrInvalid
		}
		var res sql.Result
		if out.WriteCore {
			core := out.CoreJSON
			if len(core) == 0 {
				var coreErr error
				core, _, coreErr = out.NextState.MarshalCoreJSON()
				if coreErr != nil {
					return Receipt{}, ErrInvalid
				}
			}
			if len(core) == 0 || len(core) > SnapshotLimit || !json.Valid(core) {
				return Receipt{}, ErrInvalid
			}
			sum := sha256.Sum256(core)
			if cooldown == nil {
				res, err = tx.ExecContext(ctx, `
UPDATE farms SET
    schema_version = $1, revision = $2, last_simulated_at = $3, snapshot = $4,
    player_x = $5, player_y = $6, coins = $7, wood = $8, harvest = $9,
    can_water = $10, can_level = $11, next_animal = $12, minutes = $13,
    phase = $14, remaining = $15, weather_seed = $16, total_xp = $17,
    core_sha256 = $18, cached_json_size = NULL, cached_json_digest = NULL
WHERE farm_id = $19 AND owner_id = $20 AND revision = $21`,
					out.NextState.Version, nextRev, nextSim, core,
					scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
					scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes,
					scalars.Phase, scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
					sum[:], farmID, ownerID, m.Revision)
			} else {
				res, err = tx.ExecContext(ctx, `
UPDATE farms SET
    schema_version = $1, revision = $2, last_simulated_at = $3, snapshot = $4,
    player_x = $5, player_y = $6, coins = $7, wood = $8, harvest = $9,
    can_water = $10, can_level = $11, next_animal = $12, minutes = $13,
    phase = $14, remaining = $15, weather_seed = $16, total_xp = $17,
    core_sha256 = $18, cached_json_size = NULL, cached_json_digest = NULL,
    next_action_not_before = $19
WHERE farm_id = $20 AND owner_id = $21 AND revision = $22`,
					out.NextState.Version, nextRev, nextSim, core,
					scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
					scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes,
					scalars.Phase, scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
					sum[:], nextCooldown, farmID, ownerID, m.Revision)
			}
		} else {
			if cooldown == nil {
				res, err = tx.ExecContext(ctx, `
UPDATE farms SET
    schema_version = $1, revision = $2, last_simulated_at = $3,
    player_x = $4, player_y = $5, coins = $6, wood = $7, harvest = $8,
    can_water = $9, can_level = $10, next_animal = $11, minutes = $12,
    phase = $13, remaining = $14, weather_seed = $15, total_xp = $16,
    cached_json_size = NULL, cached_json_digest = NULL
WHERE farm_id = $17 AND owner_id = $18 AND revision = $19`,
					out.NextState.Version, nextRev, nextSim,
					scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
					scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes,
					scalars.Phase, scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
					farmID, ownerID, m.Revision)
			} else {
				res, err = tx.ExecContext(ctx, `
UPDATE farms SET
    schema_version = $1, revision = $2, last_simulated_at = $3,
    player_x = $4, player_y = $5, coins = $6, wood = $7, harvest = $8,
    can_water = $9, can_level = $10, next_animal = $11, minutes = $12,
    phase = $13, remaining = $14, weather_seed = $15, total_xp = $16,
    cached_json_size = NULL, cached_json_digest = NULL,
    next_action_not_before = $17
WHERE farm_id = $18 AND owner_id = $19 AND revision = $20`,
					out.NextState.Version, nextRev, nextSim,
					scalars.PlayerX, scalars.PlayerY, scalars.Coins, scalars.Wood, scalars.Harvest,
					scalars.Can, scalars.Level, scalars.NextAnimal, scalars.Minutes,
					scalars.Phase, scalars.Remaining, int64(scalars.Seed), scalars.TotalXP,
					nextCooldown, farmID, ownerID, m.Revision)
			}
		}
		if err != nil {
			return Receipt{}, dbError(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return Receipt{}, ErrUnavailable
		}
		if n != 1 {
			return Receipt{}, ErrStaleRevision
		}
	}

	reply := bytes.Clone(out.Response)
	if _, err = tx.ExecContext(ctx, "INSERT INTO farm_command_receipts(farm_id,request_id,request_hash,base_revision,result_revision,response) VALUES($1,$2,$3,$4,$5,$6)",
		farmID, requestID, requestHash[:], m.Revision, nextRev, reply); err != nil {
		return Receipt{}, dbError(err)
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, dbError(err)
	}
	return Receipt{RequestID: requestID, BaseRevision: m.Revision, Revision: nextRev, Response: bytes.Clone(reply)}, nil
}

// MigrateLegacyFarms atomically converts any existing storage_format = 0
// playable V12 farm rows into storage_format = 1 (farms + farm_tiles +
// farm_objects) while preserving exact revision, timestamps and receipts.
func (p *Postgres) MigrateLegacyFarms(ctx context.Context) (int, error) {
	if p == nil || p.db == nil || ctx == nil {
		return 0, ErrInvalid
	}
	if !p.hasRelationalSchema(ctx, p.db) {
		return 0, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT farm_id::text, owner_id::text FROM farms WHERE storage_format = 0`)
	if err != nil {
		return 0, dbError(err)
	}
	type pair struct{ farmID, ownerID string }
	var targets []pair
	for rows.Next() {
		var item pair
		if err = rows.Scan(&item.farmID, &item.ownerID); err != nil {
			rows.Close()
			return 0, dbError(err)
		}
		targets = append(targets, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, dbError(err)
	}
	rows.Close()

	slices.SortFunc(targets, func(a, b pair) int { return strings.Compare(a.farmID, b.farmID) })
	migrated := 0
	for _, item := range targets {
		if err = ctx.Err(); err != nil {
			return migrated, err
		}
		ok, migErr := p.migrateOneLegacyFarm(ctx, item.ownerID, item.farmID)
		if migErr != nil {
			return migrated, migErr
		}
		if ok {
			migrated++
		}
	}
	return migrated, nil
}

func (p *Postgres) migrateOneLegacyFarm(ctx context.Context, ownerID, farmID string) (bool, error) {
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, dbError(err)
	}
	defer tx.Rollback()

	var format int
	var snap Snapshot
	err = tx.QueryRowContext(ctx, `
SELECT farm_id::text, owner_id::text, schema_version, revision, last_simulated_at, storage_format, snapshot
FROM farms WHERE farm_id = $1 AND owner_id = $2 FOR UPDATE`,
		farmID, ownerID).Scan(&snap.FarmID, &snap.OwnerID, &snap.SchemaVersion, &snap.Revision, &snap.LastSimulatedAt, &format, &snap.Data)
	if errors.Is(err, sql.ErrNoRows) || format != farmFormatLegacySnapshot {
		return false, nil
	}
	if err != nil {
		return false, dbError(err)
	}
	snap.LastSimulatedAt = snap.LastSimulatedAt.UTC()
	s, ok := tryDecodePlayableV12(snap.Data, snap.SchemaVersion, snap.LastSimulatedAt)
	if !ok {
		return false, nil
	}
	if err = writeFullRelationalFarmTx(ctx, tx, snap, s, true); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, dbError(err)
	}
	return true, nil
}

func (p *Postgres) getFarmRelationalAware(ctx context.Context, byOwnerOnly bool, ownerID, farmID string) (Snapshot, error) {
	if !p.hasRelationalSchema(ctx, p.db) {
		if byOwnerOnly {
			return scanSnapshot(p.db.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE owner_id=$1", ownerID))
		}
		return p.getLegacySnapshot(ctx, ownerID, farmID)
	}

	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Snapshot{}, dbError(err)
	}
	defer tx.Rollback()

	var h relationalHeaderRow
	if byOwnerOnly {
		h, err = scanRelationalHeader(tx.QueryRowContext(ctx, "SELECT "+relationalHeaderColumns+" FROM farms WHERE owner_id=$1", ownerID))
	} else {
		h, err = scanRelationalHeader(tx.QueryRowContext(ctx, "SELECT "+relationalHeaderColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID))
		if errors.Is(err, ErrNotFound) {
			return Snapshot{}, ErrForbidden
		}
	}
	if err != nil {
		return Snapshot{}, err
	}
	if h.format == farmFormatLegacySnapshot {
		_ = tx.Commit()
		return Snapshot{
			FarmID:          h.farmID,
			OwnerID:         h.ownerID,
			SchemaVersion:   h.schemaVersion,
			Revision:        h.revision,
			LastSimulatedAt: h.lastSimulatedAt,
			Data:            bytes.Clone(h.snapshot),
		}, nil
	}
	tiles, objects, err := loadRelationalChildrenTx(ctx, tx, h.farmID)
	if err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(); err != nil {
		return Snapshot{}, dbError(err)
	}
	s, err := assembleValidatedRelationalState(h, tiles, objects)
	if err != nil {
		return Snapshot{}, err
	}
	raw, err := json.Marshal(s)
	if err != nil || len(raw) == 0 || len(raw) > SnapshotLimit {
		return Snapshot{}, ErrUnavailable
	}
	if !h.cachedJSONSize.Valid || len(h.cachedJSONDigest) != sha256.Size {
		sum := sha256.Sum256(raw)
		_, _ = p.db.ExecContext(ctx, `
UPDATE farms SET cached_json_size = $1, cached_json_digest = $2
WHERE farm_id = $3 AND revision = $4 AND storage_format = 1 AND core_sha256 = $5 AND cached_json_digest IS NULL`,
			len(raw), sum[:], h.farmID, h.revision, h.coreSHA)
	}
	return Snapshot{
		FarmID:          h.farmID,
		OwnerID:         h.ownerID,
		SchemaVersion:   h.schemaVersion,
		Revision:        h.revision,
		LastSimulatedAt: h.lastSimulatedAt,
		Data:            raw,
	}, nil
}

func (p *Postgres) getLegacySnapshot(ctx context.Context, ownerID, farmID string) (Snapshot, error) {
	v, err := scanSnapshot(p.db.QueryRowContext(ctx, "SELECT "+farmColumns+" FROM farms WHERE farm_id=$1 AND owner_id=$2", farmID, ownerID))
	if errors.Is(err, ErrNotFound) {
		return Snapshot{}, ErrForbidden
	}
	return v, err
}
