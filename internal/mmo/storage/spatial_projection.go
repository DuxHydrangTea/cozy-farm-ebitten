package storage

import (
	"bytes"
	"context"
	"database/sql"
	"sort"

	"cozyfarm.local/golang/internal/mmo/persistv2"
)

// Keep spatial data access inside the same coherent snapshot/owned anchor
// transaction as wallet, inventory, aux, revision, cursor and receipt.
func readSpatial(ctx context.Context, tx *sql.Tx, h farmHeader, out *persistv2.Projection) error {
	if out.CodecVersion == persistv2.EconomyCodecVersion {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM farm_chunks WHERE farm_id=$1) OR EXISTS(SELECT 1 FROM farm_entities WHERE farm_id=$1)", h.FarmID).Scan(&exists); err != nil {
			return dbError(err)
		}
		if exists {
			return ErrUnavailable
		}
		return nil
	}
	if out.CodecVersion != persistv2.HybridCodecVersion {
		return ErrUnavailable
	}
	total := len(out.Aux)
	rows, err := tx.QueryContext(ctx, "SELECT chunk_x,chunk_y,data FROM farm_chunks WHERE farm_id=$1 ORDER BY chunk_y,chunk_x", h.FarmID)
	if err != nil {
		return dbError(err)
	}
	for rows.Next() {
		var c persistv2.Chunk
		if err = rows.Scan(&c.X, &c.Y, &c.Data); err != nil {
			rows.Close()
			return dbError(err)
		}
		total += len(c.Data)
		if total > 2*persistv2.MaxBytes {
			rows.Close()
			return ErrUnavailable
		}
		out.Chunks = append(out.Chunks, c)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return dbError(err)
	}
	if err = rows.Close(); err != nil {
		return dbError(err)
	}
	rows, err = tx.QueryContext(ctx, "SELECT kind,entity_id,entity_order,data FROM farm_entities WHERE farm_id=$1 ORDER BY entity_order", h.FarmID)
	if err != nil {
		return dbError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e persistv2.Entity
		if err = rows.Scan(&e.Kind, &e.ID, &e.Order, &e.Data); err != nil {
			return dbError(err)
		}
		total += len(e.Data)
		if total > 2*persistv2.MaxBytes {
			return ErrUnavailable
		}
		out.Entities = append(out.Entities, e)
	}
	if err = rows.Err(); err != nil {
		return dbError(err)
	}
	return dbError(rows.Close())
}

func insertSpatial(ctx context.Context, tx *sql.Tx, h farmHeader, p persistv2.Projection) error {
	for _, c := range p.Chunks {
		if e := checkOne(tx.ExecContext(ctx, "INSERT INTO farm_chunks(farm_id,chunk_y,chunk_x,data) VALUES($1,$2,$3,$4)", h.FarmID, c.Y, c.X, c.Data)); e != nil {
			return e
		}
	}
	for _, v := range p.Entities {
		if e := checkOne(tx.ExecContext(ctx, "INSERT INTO farm_entities(farm_id,entity_order,kind,entity_id,data) VALUES($1,$2,$3,$4,$5)", h.FarmID, v.Order, v.Kind, v.ID, v.Data)); e != nil {
			return e
		}
	}
	return nil
}

type chunkKey struct{ Y, X int }

func chunkMap(p persistv2.Projection) map[chunkKey][]byte {
	m := make(map[chunkKey][]byte, len(p.Chunks))
	for _, c := range p.Chunks {
		m[chunkKey{c.Y, c.X}] = c.Data
	}
	return m
}
func entityMap(p persistv2.Projection) map[int]persistv2.Entity {
	m := make(map[int]persistv2.Entity, len(p.Entities))
	for _, e := range p.Entities {
		m[e.Order] = e
	}
	return m
}

// Map identity and chosen codec/chunk size may not silently change during a
// gameplay command. ObjectCount can change atomically with sparse overrides.
// Deterministic row ordering and byte comparisons mean no UPDATE of unchanged
// chunks/entities, including neutral economic commands and timer no-ops.
func updateSpatial(ctx context.Context, tx *sql.Tx, h farmHeader, old, next persistv2.Projection) error {
	if old.CodecVersion != next.CodecVersion || old.MapID != next.MapID || old.MapDigest != next.MapDigest || old.ChunkSize != next.ChunkSize {
		return ErrInvalid
	}
	a, b := chunkMap(old), chunkMap(next)
	seen := make(map[chunkKey]bool, len(a)+len(b))
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	keys := make([]chunkKey, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Y != keys[j].Y {
			return keys[i].Y < keys[j].Y
		}
		return keys[i].X < keys[j].X
	})
	for _, k := range keys {
		av, okA := a[k]
		bv, okB := b[k]
		if okA && okB && bytes.Equal(av, bv) {
			continue
		}
		var err error
		switch {
		case !okA:
			err = checkOne(tx.ExecContext(ctx, "INSERT INTO farm_chunks(farm_id,chunk_y,chunk_x,data) VALUES($1,$2,$3,$4)", h.FarmID, k.Y, k.X, bv))
		case !okB:
			err = checkOne(tx.ExecContext(ctx, "DELETE FROM farm_chunks WHERE farm_id=$1 AND chunk_y=$2 AND chunk_x=$3", h.FarmID, k.Y, k.X))
		default:
			err = checkOne(tx.ExecContext(ctx, "UPDATE farm_chunks SET data=$1 WHERE farm_id=$2 AND chunk_y=$3 AND chunk_x=$4", bv, h.FarmID, k.Y, k.X))
		}
		if err != nil {
			return err
		}
	}
	ae, be := entityMap(old), entityMap(next)
	seenE := make(map[int]bool, len(ae)+len(be))
	for k := range ae {
		seenE[k] = true
	}
	for k := range be {
		seenE[k] = true
	}
	orders := make([]int, 0, len(seenE))
	for k := range seenE {
		orders = append(orders, k)
	}
	sort.Ints(orders)
	for _, k := range orders {
		av, okA := ae[k]
		bv, okB := be[k]
		if okA && okB && av.Kind == bv.Kind && av.ID == bv.ID && bytes.Equal(av.Data, bv.Data) {
			continue
		}
		var err error
		switch {
		case !okA:
			err = checkOne(tx.ExecContext(ctx, "INSERT INTO farm_entities(farm_id,entity_order,kind,entity_id,data) VALUES($1,$2,$3,$4,$5)", h.FarmID, k, bv.Kind, bv.ID, bv.Data))
		case !okB:
			err = checkOne(tx.ExecContext(ctx, "DELETE FROM farm_entities WHERE farm_id=$1 AND entity_order=$2", h.FarmID, k))
		default:
			err = checkOne(tx.ExecContext(ctx, "UPDATE farm_entities SET kind=$1,entity_id=$2,data=$3 WHERE farm_id=$4 AND entity_order=$5", bv.Kind, bv.ID, bv.Data, h.FarmID, k))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
