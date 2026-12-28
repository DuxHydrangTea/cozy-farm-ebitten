//go:build s1s2_integration

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5/stdlib"
)

// xmin/ctid detect actual row replacement, including an UPDATE that writes
// identical payload bytes; the digest also detects content changes. This is
// a real PostgreSQL dirty-row witness, not just comparison of encoded chunks.
type spatialStamp struct{ Xmin, CTID, Digest string }
type spatialRows struct {
	chunks   map[chunkKey]spatialStamp
	entities map[int]spatialStamp
}

func spatialReadRows(t *testing.T, ctx context.Context, db *sql.DB, farm string) spatialRows {
	t.Helper()
	out := spatialRows{chunks: map[chunkKey]spatialStamp{}, entities: map[int]spatialStamp{}}
	rows, e := db.QueryContext(ctx, `SELECT chunk_y,chunk_x,xmin::text,ctid::text,encode(pg_catalog.sha256(data),'hex') FROM farm_chunks WHERE farm_id=$1 ORDER BY chunk_y,chunk_x`, farm)
	if e != nil {
		t.Fatal(e)
	}
	for rows.Next() {
		var k chunkKey
		var v spatialStamp
		if e = rows.Scan(&k.Y, &k.X, &v.Xmin, &v.CTID, &v.Digest); e != nil {
			rows.Close()
			t.Fatal(e)
		}
		out.chunks[k] = v
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		t.Fatal(e)
	}
	if e = rows.Close(); e != nil {
		t.Fatal(e)
	}
	rows, e = db.QueryContext(ctx, `SELECT entity_order,xmin::text,ctid::text,encode(pg_catalog.sha256(data),'hex') FROM farm_entities WHERE farm_id=$1 ORDER BY entity_order`, farm)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var k int
		var v spatialStamp
		if e = rows.Scan(&k, &v.Xmin, &v.CTID, &v.Digest); e != nil {
			t.Fatal(e)
		}
		out.entities[k] = v
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	return out
}

func spatialSameRows(t *testing.T, before, after spatialRows) {
	t.Helper()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("unexpected spatial row rewrite: chunks=%d->%d entities=%d->%d", len(before.chunks), len(after.chunks), len(before.entities), len(after.entities))
	}
}
func spatialSingleChunk(t *testing.T, before, after spatialRows, want chunkKey) {
	t.Helper()
	changed := map[chunkKey]bool{}
	for k, v := range before.chunks {
		if n, ok := after.chunks[k]; !ok || n != v {
			changed[k] = true
		}
	}
	for k, v := range after.chunks {
		if n, ok := before.chunks[k]; !ok || n != v {
			changed[k] = true
		}
	}
	if len(changed) != 1 || !changed[want] || !reflect.DeepEqual(before.entities, after.entities) {
		t.Fatalf("localized write touched wrong rows: got chunks=%v want=%+v entities unchanged=%v", changed, want, reflect.DeepEqual(before.entities, after.entities))
	}
}
func spatialDomain(s Snapshot) domain.Farm {
	return domain.Farm{Data: bytes.Clone(s.Data), SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt}
}
func spatialWithDomain(s Snapshot, f domain.Farm) Snapshot {
	s.Data = bytes.Clone(f.Data)
	s.SchemaVersion = f.SchemaVersion
	s.LastSimulatedAt = f.LastSimulatedAt
	return s
}

// Precompute an independent native-domain oracle, then execute the same
// command under the real owned DB lock. The canonical comparison includes
// all V12 fields, not just the target field or the resulting quantity.
func spatialCommand(t *testing.T, ctx context.Context, p *Postgres, current Snapshot, id string, cmd domain.Command) (Snapshot, Receipt) {
	t.Helper()
	f, result, e := domain.Execute(ctx, spatialDomain(current), current.LastSimulatedAt, cmd)
	if e != nil || result.Affected != 1 {
		t.Fatal("native oracle", id, result, e)
	}
	expected := spatialWithDomain(current, f)
	expected.Revision++
	payload, e := json.Marshal(result)
	if e != nil {
		t.Fatal(e)
	}
	got, e := p.Apply(ctx, current.OwnerID, current.FarmID, id, current.Revision, integrationHash(id), func(v Snapshot) (Snapshot, []byte, error) {
		next, res, e := domain.Execute(ctx, spatialDomain(v), v.LastSimulatedAt, cmd)
		if e != nil {
			return Snapshot{}, nil, e
		}
		reply, e := json.Marshal(res)
		return spatialWithDomain(v, next), reply, e
	})
	if e != nil || got.Replayed || got.BaseRevision != current.Revision || got.Revision != expected.Revision || !bytes.Equal(got.Response, payload) {
		t.Fatal("native command commit", id, got, e)
	}
	return projectionRequireCanonical(t, ctx, p, expected), got
}

func TestPostgresIntegrationHybridSpatialDirtyRows(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, db, cfg := postgresIntegrationDB(t)
			plain := New(db)
			if e := plain.Migrate(ctx); e != nil {
				t.Fatal(e)
			}
			codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{})
			if e != nil {
				t.Fatal(e)
			}
			validator := func(s Snapshot) error { _, e := projectionDomainState(s); return e }
			p, e := NewWithProjection(db, codec, validator)
			if e != nil {
				t.Fatal(e)
			}
			now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
			f, e := domain.NewFarm(ctx, now)
			if e != nil {
				t.Fatal("new V12", e)
			}
			initial := Snapshot{FarmID: integrationFarm, OwnerID: integrationOwner, SchemaVersion: f.SchemaVersion, Revision: 0, LastSimulatedAt: f.LastSimulatedAt, Data: bytes.Clone(f.Data)}
			if e = plain.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "qa_hybrid_owner", now), initial); e != nil {
				t.Fatal(e)
			}
			foreign := initial
			foreign.OwnerID = integrationOtherOwner
			foreign.FarmID = integrationOtherFarm
			if e = plain.CreateAccountAndFarm(ctx, integrationAccount(foreign.OwnerID, "qa_hybrid_other", now), foreign); e != nil {
				t.Fatal(e)
			}
			digest := sha256.Sum256(initial.Data)
			receipt, e := p.MigrateFarmV2(ctx, initial.OwnerID, initial.FarmID, initial.Revision, digest)
			if e != nil || receipt.Replayed || receipt.CodecVersion != persistv2.HybridCodecVersion || receipt.ChunkSize != size || receipt.MapID != "river-v12" || receipt.MapDigest == "" || receipt.SourceSHA256 != digest {
				t.Fatal("hybrid cutover", receipt, e)
			}
			current := projectionRequireCanonical(t, ctx, p, initial)
			proj, e := codec.Split(initial.Data)
			if e != nil {
				t.Fatal(e)
			}
			before := spatialReadRows(t, ctx, db, initial.FarmID)
			if len(before.chunks) != len(proj.Chunks) || len(before.entities) != len(proj.Entities) {
				t.Fatal("actual sparse row count differs", len(before.chunks), len(proj.Chunks), len(before.entities), len(proj.Entities))
			}
			// Reboot connection pool + adapter; no projection cache/old snapshot can
			// satisfy this read or an exact migration replay.
			if e = db.Close(); e != nil {
				t.Fatal(e)
			}
			db = stdlib.OpenDB(*cfg)
			t.Cleanup(func() { _ = db.Close() })
			p, e = NewWithProjection(db, codec, validator)
			if e != nil {
				t.Fatal(e)
			}
			if e = p.Migrate(ctx); e != nil {
				t.Fatal(e)
			}
			current = projectionRequireCanonical(t, ctx, p, initial)
			if replay, e := p.MigrateFarmV2(ctx, initial.OwnerID, initial.FarmID, 0, digest); e != nil || !replay.Replayed || replay.ChunkSize != size || !replay.MigratedAt.Equal(receipt.MigratedAt) {
				t.Fatal("restart migration replay", replay, e)
			}
			spatialSameRows(t, before, spatialReadRows(t, ctx, db, initial.FarmID))
			if _, e = p.GetFarm(ctx, integrationOtherOwner, initial.FarmID); !errors.Is(e, ErrForbidden) {
				t.Fatal("foreign hybrid read", e)
			}
			// Wallet-only authoritative transaction. It is accepted by the actual
			// V12 economy API (synthetic accounting event), not a raw SQL edit.
			walletID := "qa_hybrid_wallet"
			oldState, e := projectionDomainState(current)
			if e != nil {
				t.Fatal(e)
			}
			walletBefore := oldState.Coins
			oldRevision := current.Revision
			wallet, e := p.Apply(ctx, current.OwnerID, current.FarmID, walletID, oldRevision, integrationHash(walletID), func(v Snapshot) (Snapshot, []byte, error) {
				st, e := projectionDomainState(v)
				if e != nil {
					return Snapshot{}, nil, e
				}
				tk, e := st.PreviewEconomyTransaction(r.EconomyTransaction{CoinDelta: 17, EventKind: r.EventTransaction, SourceID: "qa-hybrid-wallet"})
				if e != nil {
					return Snapshot{}, nil, e
				}
				if _, e = st.CommitEconomyTransaction(tk); e != nil {
					return Snapshot{}, nil, e
				}
				if e = st.Validate(); e != nil {
					return Snapshot{}, nil, e
				}
				v.Data, e = json.Marshal(st)
				return v, []byte(`{"wallet":17}`), e
			})
			if e != nil || wallet.Revision != oldRevision+1 || wallet.Replayed {
				t.Fatal("wallet", wallet, e)
			}
			current, e = p.GetFarm(ctx, current.OwnerID, current.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			got, e := projectionDomainState(current)
			if e != nil || got.Coins != walletBefore+17 {
				t.Fatal("wallet reconstruction", e)
			}
			spatialSameRows(t, before, spatialReadRows(t, ctx, db, initial.FarmID))
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1 AND request_id=$2", initial.FarmID, walletID); n != 1 {
				t.Fatal("wallet ledger", n)
			}
			// Exact receipt replay after newer revisions later must not touch chunks.
			never := func(Snapshot) (Snapshot, []byte, error) {
				t.Error("replay/denial invoked mutation")
				return Snapshot{}, nil, ErrInvalid
			}
			if _, e = p.Apply(ctx, integrationOtherOwner, initial.FarmID, walletID, oldRevision, integrationHash(walletID), never); !errors.Is(e, ErrForbidden) {
				t.Fatal("foreign replay", e)
			}
			if _, e = p.Apply(ctx, initial.OwnerID, initial.FarmID, walletID, oldRevision, integrationHash("wrong"), never); !errors.Is(e, ErrRequestConflict) {
				t.Fatal("different hash", e)
			}
			if _, e = p.Apply(ctx, initial.OwnerID, initial.FarmID, "qa_hybrid_stale", oldRevision, integrationHash("stale"), never); !errors.Is(e, ErrStaleRevision) {
				t.Fatal("stale request", e)
			}
			// Accepted no-op storage command can issue a receipt/revision without
			// writing any authoritative row contents or inventing economic deltas.
			noopID := "qa_hybrid_noop"
			rev := current.Revision
			noOp, e := p.Apply(ctx, current.OwnerID, current.FarmID, noopID, rev, integrationHash(noopID), func(v Snapshot) (Snapshot, []byte, error) { return v, []byte(`{"noop":true}`), nil })
			if e != nil || noOp.Revision != rev+1 {
				t.Fatal("noop", noOp, e)
			}
			current.Revision++
			current = projectionRequireCanonical(t, ctx, p, current)
			spatialSameRows(t, before, spatialReadRows(t, ctx, db, initial.FarmID))
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1 AND request_id=$2", initial.FarmID, noopID); n != 0 {
				t.Fatal("no-op ledger", n)
			}
			// Known starter tile and real server domain actions (same owned pose).
			target := r.At(59, 94)
			key := chunkKey{Y: target.Row / size, X: target.Col / size}
			cmd := func(kind string) domain.Command {
				payload := fmt.Sprintf(`{"row":%d,"col":%d}`, target.Row, target.Col)
				if kind == "sow" {
					payload = fmt.Sprintf(`{"row":%d,"col":%d,"crop_id":0}`, target.Row, target.Col)
				}
				return domain.Command{Type: kind, Payload: json.RawMessage(payload)}
			}
			for _, action := range []string{"sow", "water"} {
				rows := spatialReadRows(t, ctx, db, initial.FarmID)
				current, _ = spatialCommand(t, ctx, p, current, "qa_hybrid_"+action, cmd(action))
				spatialSingleChunk(t, rows, spatialReadRows(t, ctx, db, initial.FarmID), key)
			}
			// Grow through genuine bounded domain catch-up. No fabricated ripe plot
			// and no fake timestamp edits. A catch-up may touch several chunks; the
			// following harvest is tested independently after all time is settled.
			ripe := false
			for step := 0; step < 6; step++ {
				st, e := projectionDomainState(current)
				if e != nil {
					t.Fatal(e)
				}
				if st.Fields[target.ID()].Growth >= 1 {
					ripe = true
					break
				}
				observed := current.LastSimulatedAt.Add(360 * time.Minute)
				synced, e := domain.Sync(ctx, spatialDomain(current), observed)
				if e != nil || !synced.Changed || synced.RemainingMinutes != 0 {
					t.Fatal("native growth", synced.RemainingMinutes, e)
				}
				expected := spatialWithDomain(current, synced.Farm)
				expected.Revision++
				id := fmt.Sprintf("qa_hybrid_grow_%d", step)
				_, e = p.Apply(ctx, current.OwnerID, current.FarmID, id, current.Revision, integrationHash(id), func(v Snapshot) (Snapshot, []byte, error) {
					next, e := domain.Sync(ctx, spatialDomain(v), observed)
					if e != nil {
						return Snapshot{}, nil, e
					}
					return spatialWithDomain(v, next.Farm), []byte(`{"sync":true}`), nil
				})
				if e != nil {
					t.Fatal("growth persistence", e)
				}
				current = projectionRequireCanonical(t, ctx, p, expected)
			}
			if !ripe {
				st, e := projectionDomainState(current)
				if e != nil || st.Fields[target.ID()].Growth < 1 {
					t.Fatal("actual wheat failed to ripen", e)
				}
			}
			// Fail at receipt insert after localized chunk + inventory + ledger +
			// anchor mutation. The exact same request then commits once.
			harvestID := "qa_hybrid_harvest"
			rows := spatialReadRows(t, ctx, db, initial.FarmID)
			ledgerBefore := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1", initial.FarmID)
			projectionExec(t, ctx, db, `CREATE FUNCTION qa_hybrid_reject_harvest() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.request_id='qa_hybrid_harvest' THEN RAISE EXCEPTION 'synthetic hybrid receipt failure' USING ERRCODE='23514'; END IF; RETURN NEW; END; $$;
   CREATE TRIGGER qa_hybrid_receipt_failure BEFORE INSERT ON farm_command_receipts FOR EACH ROW EXECUTE FUNCTION qa_hybrid_reject_harvest();`)
			failedCalls := 0
			_, e = p.Apply(ctx, current.OwnerID, current.FarmID, harvestID, current.Revision, integrationHash(harvestID), func(v Snapshot) (Snapshot, []byte, error) {
				failedCalls++
				next, result, e := domain.Execute(ctx, spatialDomain(v), v.LastSimulatedAt, cmd("harvest"))
				if e != nil {
					return Snapshot{}, nil, e
				}
				reply, e := json.Marshal(result)
				return spatialWithDomain(v, next), reply, e
			})
			if e == nil || failedCalls != 1 {
				t.Fatal("receipt failure did not roll back", e, failedCalls)
			}
			projectionRequireCanonical(t, ctx, p, current)
			spatialSameRows(t, rows, spatialReadRows(t, ctx, db, initial.FarmID))
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1", initial.FarmID); n != ledgerBefore {
				t.Fatal("rollback left ledger", n, ledgerBefore)
			}
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", initial.FarmID, harvestID); n != 0 {
				t.Fatal("rollback left receipt")
			}
			projectionExec(t, ctx, db, "DROP TRIGGER qa_hybrid_receipt_failure ON farm_command_receipts")
			current, harvest := spatialCommand(t, ctx, p, current, harvestID, cmd("harvest"))
			spatialSingleChunk(t, rows, spatialReadRows(t, ctx, db, initial.FarmID), key)
			var harvested domain.Result
			if e = json.Unmarshal(harvest.Response, &harvested); e != nil || harvested.Quantity <= 0 || harvested.ItemID == nil || *harvested.ItemID != int(r.ProduceItem(r.CropWheat)) {
				t.Fatal("harvest receipt", harvested, e)
			}
			endRows := spatialReadRows(t, ctx, db, initial.FarmID)
			if replay, e := p.Apply(ctx, current.OwnerID, current.FarmID, walletID, oldRevision, integrationHash(walletID), never); e != nil || !replay.Replayed || !bytes.Equal(replay.Response, wallet.Response) || replay.Revision != wallet.Revision {
				t.Fatal("historical wallet replay", replay, e)
			}
			if replay, e := p.Apply(ctx, current.OwnerID, current.FarmID, harvestID, harvest.BaseRevision, integrationHash(harvestID), never); e != nil || !replay.Replayed || !bytes.Equal(replay.Response, harvest.Response) {
				t.Fatal("harvest replay", replay, e)
			}
			spatialSameRows(t, endRows, spatialReadRows(t, ctx, db, initial.FarmID))
			projectionRequireCanonical(t, ctx, p, current)
			var backup []byte
			if e = db.QueryRowContext(ctx, "SELECT source_snapshot FROM farm_storage_migrations WHERE farm_id=$1", initial.FarmID).Scan(&backup); e != nil || !bytes.Equal(backup, initial.Data) {
				t.Fatal("hybrid backup changed", e)
			}
			if _, e = New(db).GetFarm(ctx, current.OwnerID, current.FarmID); !errors.Is(e, ErrUnavailable) {
				t.Fatal("plain repo fallback", e)
			}
			t.Logf("chunk=%d: initial sparse chunks/entities=%d/%d, wallet/no-op=0 rows, sow/water/harvest each one target chunk, exact rollback/restart/replay", size, len(before.chunks), len(before.entities))
		})
	}
}
