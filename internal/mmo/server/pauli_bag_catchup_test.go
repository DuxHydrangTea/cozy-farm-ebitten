//go:build s1s2_integration

package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

type pauliDirtyRow struct{ digest, xid string }
type pauliDirtyPair struct{ y, x int }
type pauliDirtyRows map[pauliDirtyPair]pauliDirtyRow

func pauliReadDirty(t *testing.T, ctx context.Context, db *sql.DB, who protocol.AuthResponse, table string) pauliDirtyRows {
	t.Helper()
	// Table and columns fixed by this test, not user input.
	var query string
	switch table {
	case "farm_chunks":
		query = "SELECT chunk_y,chunk_x,encode(pg_catalog.sha256(data),'hex'),xmin::text FROM farm_chunks WHERE farm_id=$1"
	case "farm_entities":
		query = "SELECT entity_order,0,encode(pg_catalog.sha256(data),'hex'),xmin::text FROM farm_entities WHERE farm_id=$1"
	default:
		t.Fatal("unsupported dirty-row query")
	}
	rows, e := db.QueryContext(ctx, query, who.FarmID)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	out := pauliDirtyRows{}
	for rows.Next() {
		var k pauliDirtyPair
		var v pauliDirtyRow
		if e = rows.Scan(&k.y, &k.x, &v.digest, &v.xid); e != nil {
			t.Fatal(e)
		}
		if _, dup := out[k]; dup {
			t.Fatal("duplicate dirty row")
		}
		out[k] = v
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	return out
}
func pauliDirtyDelta(before, after pauliDirtyRows) (map[pauliDirtyPair]bool, int, int) {
	changed := map[pauliDirtyPair]bool{}
	writes, redundant := 0, 0
	for k, v := range before {
		next, ok := after[k]
		if !ok || next.digest != v.digest {
			changed[k] = true
		}
		if !ok || next.xid != v.xid {
			writes++
			if ok && next.digest == v.digest {
				redundant++
			}
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			changed[k] = true
			writes++
		}
	}
	return changed, writes, redundant
}
func pauliDirtyDecode(t *testing.T, v storage.Snapshot) *r.State {
	t.Helper()
	s, e := domain.Decode(domain.Farm{SchemaVersion: v.SchemaVersion, LastSimulatedAt: v.LastSimulatedAt, Data: v.Data})
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func pauliBagLSN(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	var s string
	if e := db.QueryRowContext(ctx, "SELECT pg_current_wal_insert_lsn()::text").Scan(&s); e != nil {
		t.Fatal(e)
	}
	return s
}

// Controlled cost witness, not a real-time throughput benchmark. Four
// authenticated real HTTP/TCP requests on actual isolated PostgreSQL, with
// the server clock either exactly at the committed anchor or advanced one
// real-game minute. No GET between clock advance and mutation, no raw saves
// or credential output. A real minute vs a current cursor differs only in
// the normal domain advance done in the same bag command transaction.
func TestPauliBagOnlyControlledCatchup(t *testing.T) {
	if os.Getenv("COZYFARM_S1_BAG_CATCHUP") != "1" {
		t.Skip("explicit disposable cost witness")
	}
	for _, size := range []int{1, 16, 32} {
		for _, minutes := range []int{0, 1} {
			t.Run(fmt.Sprintf("layout-%d/minutes-%d", size, minutes), func(t *testing.T) {
				ctx, db := representationHTTPDB(t)
				db.SetMaxOpenConns(12)
				db.SetMaxIdleConns(8)
				// Optional WAL inspection in the owned disposable schema only. No
				// roles/durability settings changed if the extension is unavailable.
				_, extErr := db.ExecContext(ctx, "CREATE EXTENSION pg_walinspect")
				walInspect := extErr == nil
				if !walInspect {
					t.Log("WAL record composition unavailable (extension not permitted/installed)")
				}
				repo := storage.New(db)
				if size != 1 {
					codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
					if e != nil {
						t.Fatal(e)
					}
					repo, e = storage.NewWithProjection(db, codec, func(s storage.Snapshot) error {
						_, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
						return e
					})
					if e != nil {
						t.Fatal(e)
					}
				}
				if e := repo.Migrate(ctx); e != nil {
					t.Fatal(e)
				}
				at := time.Date(2026, 12, 28, 3, 7, 0, 0, time.UTC)
				clock := realtime.NewFakeClock(at)
				h, e := NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
				if e != nil {
					t.Fatal(e)
				}
				srv := httptest.NewServer(h)
				defer srv.Close()
				tr := &http.Transport{MaxIdleConnsPerHost: 12}
				defer tr.CloseIdleConnections()
				client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
				type person struct {
					auth             protocol.AuthResponse
					before           storage.Snapshot
					state            *r.State
					chunks, entities pauliDirtyRows
					request          protocol.CommandRequest
					receipt          []byte
					ms               float64
					err              error
					archive          string
				}
				people := make([]person, 4)
				item := r.ProduceItem(r.CropWheat)
				for i := range people {
					p := &people[i]
					reg := representationHTTPCall(t, ctx, client, srv.URL, "POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: fmt.Sprintf("qa_catchup_%d", i), Password: "qa-controlled-catchup-only"}, 201)
					if json.Unmarshal(reg.body, &p.auth) != nil || p.auth.FarmID == "" {
						t.Fatal("register")
					}
					hash := sha256.Sum256([]byte("qa-controlled-catchup"))
					m := &mixedMetrics{durations: map[string][]float64{}, counts: map[string]int{}}
					_, e = repo.Apply(ctx, p.auth.Account.ID, p.auth.FarmID, "qa-catchup-fixture", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
						after, receipt, e := seedStorageWriterFarm(ctx, before, true, m, true)
						if e != nil {
							return after, nil, e
						}
						s, e := domain.Decode(domain.Farm{SchemaVersion: after.SchemaVersion, LastSimulatedAt: after.LastSimulatedAt, Data: after.Data})
						if e != nil {
							return after, nil, e
						}
						s.Economy.Bag[item] = 100
						if e = s.Validate(); e != nil {
							return after, nil, e
						}
						after.Data, e = json.Marshal(s)
						return after, receipt, e
					})
					if e != nil {
						t.Fatal(e)
					}
					p.before, e = repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
					if e != nil {
						t.Fatal(e)
					}
					if size != 1 {
						if _, e = repo.MigrateFarmV2(ctx, p.auth.Account.ID, p.auth.FarmID, p.before.Revision, sha256.Sum256(p.before.Data)); e != nil {
							t.Fatal(e)
						}
					}
					// Settle before the measured window. This proves an initialized token and
					// an exact current cursor, rather than measuring startup/migration.
					init := representationHTTPCall(t, ctx, client, srv.URL, "GET", protocol.RouteFarm, p.auth.AccessToken, protocol.FarmViewInit, nil, 200)
					p.before, e = repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
					if e != nil {
						t.Fatal(e)
					}
					init.full(t, p.auth, p.before.Revision)
					if !p.before.LastSimulatedAt.Equal(at) {
						t.Fatal("fixture cursor not current")
					}
					p.state = pauliDirtyDecode(t, p.before)
					if p.state.BagQty(item) != 100 {
						t.Fatal("fixture ship quantity")
					}
					p.chunks = pauliReadDirty(t, ctx, db, p.auth, "farm_chunks")
					p.entities = pauliReadDirty(t, ctx, db, p.auth, "farm_entities")
					if size != 1 {
						if e = db.QueryRowContext(ctx, "SELECT encode(source_sha256,'hex') FROM farm_storage_migrations WHERE farm_id=$1", p.auth.FarmID).Scan(&p.archive); e != nil {
							t.Fatal(e)
						}
						if len(p.chunks) == 0 {
							t.Fatal("missing dense fixture chunks")
						}
					} else if len(p.chunks) != 0 || len(p.entities) != 0 {
						t.Fatal("unexpected V1 projection")
					}
					id, e := auth.GenerateUUID()
					if e != nil {
						t.Fatal(e)
					}
					p.request = protocol.CommandRequest{RequestID: id, ExpectedRevision: p.before.Revision, Type: protocol.CommandShip, Payload: json.RawMessage(fmt.Sprintf(`{"item_id":%d,"quantity":40}`, item))}
				}
				var rowsBefore, rowsAfter, ledgerBefore, ledgerAfter int
				e = db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM farm_command_receipts),(SELECT count(*) FROM economy_ledger)").Scan(&rowsBefore, &ledgerBefore)
				if e != nil {
					t.Fatal(e)
				}
				pgBefore := readStorageWriterPGStats(ctx, db)
				lsn := pauliBagLSN(t, ctx, db)
				if minutes == 1 {
					clock.Advance(time.Minute)
				}
				var wg sync.WaitGroup
				for i := range people {
					p := &people[i]
					wg.Add(1)
					go func() {
						defer wg.Done()
						raw, err := json.Marshal(p.request)
						if err != nil {
							p.err = err
							return
						}
						req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+protocol.RouteFarmCommands, bytes.NewReader(raw))
						if err != nil {
							p.err = err
							return
						}
						req.Header.Set("Authorization", "Bearer "+p.auth.AccessToken)
						req.Header.Set("Content-Type", "application/json")
						start := time.Now()
						resp, err := client.Do(req)
						if err != nil {
							p.err = err
							return
						}
						defer resp.Body.Close()
						p.receipt, err = io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
						p.ms = float64(time.Since(start)) / float64(time.Millisecond)
						if err != nil || resp.StatusCode != 200 {
							p.err = fmt.Errorf("ship HTTP status=%d", resp.StatusCode)
						}
					}()
				}
				wg.Wait()
				end := pauliBagLSN(t, ctx, db)
				pgAfter := readStorageWriterPGStats(ctx, db)
				var wal int64
				if e = db.QueryRowContext(ctx, "SELECT pg_wal_lsn_diff($1::pg_lsn,$2::pg_lsn)::bigint", end, lsn).Scan(&wal); e != nil || wal < 0 {
					t.Fatal("WAL delta")
				}
				if e = db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM farm_command_receipts),(SELECT count(*) FROM economy_ledger)").Scan(&rowsAfter, &ledgerAfter); e != nil {
					t.Fatal(e)
				}
				var plotDirty, moistDirty, growthDirty, chunkDirty, chunkWrites, redundantChunk, entityDirty, entityWrites, redundantEntity int
				var samples []float64
				for i := range people {
					p := &people[i]
					if p.err != nil {
						t.Fatal(p.err)
					}
					var receipt protocol.CommandResponse
					var result domain.Result
					if json.Unmarshal(p.receipt, &receipt) != nil || receipt.Revision != p.before.Revision+1 || json.Unmarshal(receipt.Result, &result) != nil || result.Quantity != 40 || result.Affected != 1 {
						t.Fatal("ship receipt witness")
					}
					var stored []byte
					var base, rev int64
					if e = db.QueryRowContext(ctx, "SELECT base_revision,result_revision,response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", p.auth.FarmID, p.request.RequestID).Scan(&base, &rev, &stored); e != nil || base != p.before.Revision || rev != receipt.Revision || !bytes.Equal(stored, p.receipt) {
						t.Fatal("exact receipt database witness")
					}
					after, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
					if e != nil {
						t.Fatal(e)
					}
					post := pauliDirtyDecode(t, after)
					if after.Revision != receipt.Revision || !after.LastSimulatedAt.Equal(at.Add(time.Duration(minutes)*time.Minute)) || post.Coins != p.state.Coins || post.BagQty(item) != 60 || post.ShipQty(item) != p.state.ShipQty(item)+40 {
						t.Fatal("durable shipping/cursor witness")
					}
					expected, e := domain.Sync(ctx, domain.Farm{SchemaVersion: p.before.SchemaVersion, LastSimulatedAt: p.before.LastSimulatedAt, Data: p.before.Data}, clock.Now())
					if e != nil || expected.RemainingMinutes != 0 {
						t.Fatal("oracle sync")
					}
					oracle, e := domain.Decode(expected.Farm)
					if e != nil {
						t.Fatal(e)
					}
					if len(oracle.Fields) != len(post.Fields) || len(p.state.Fields) != len(post.Fields) {
						t.Fatal("plot cardinality")
					}
					changedPlots := map[pauliDirtyPair]bool{}
					for id, old := range p.state.Fields {
						next, ok := post.Fields[id]
						if !ok || oracle.Fields[id] != next {
							t.Fatal("plot catchup oracle mismatch")
						}
						if old != next {
							plotDirty++
							if old.Moist != next.Moist {
								moistDirty++
							}
							if old.Growth != next.Growth {
								growthDirty++
							}
							if size != 1 {
								c := r.From(id)
								changedPlots[pauliDirtyPair{c.Row / size, c.Col / size}] = true
							}
						}
					}
					chunks := pauliReadDirty(t, ctx, db, p.auth, "farm_chunks")
					entities := pauliReadDirty(t, ctx, db, p.auth, "farm_entities")
					dc, wc, rc := pauliDirtyDelta(p.chunks, chunks)
					de, we, re := pauliDirtyDelta(p.entities, entities)
					chunkDirty += len(dc)
					chunkWrites += wc
					redundantChunk += rc
					entityDirty += len(de)
					entityWrites += we
					redundantEntity += re
					if size != 1 {
						for k := range changedPlots {
							if !dc[k] {
								t.Fatal("changed plot not represented by dirty chunk")
							}
						}
						var archive string
						if e = db.QueryRowContext(ctx, "SELECT encode(source_sha256,'hex') FROM farm_storage_migrations WHERE farm_id=$1", p.auth.FarmID).Scan(&archive); e != nil || archive != p.archive {
							t.Fatal("archive drift")
						}
					}
					samples = append(samples, p.ms)
				}
				wantLedger := 0
				if size != 1 {
					wantLedger = 8
				}
				if rowsAfter-rowsBefore != 4 || ledgerAfter-ledgerBefore != wantLedger || redundantChunk != 0 || redundantEntity != 0 {
					t.Fatal("audit or redundant writes")
				}
				if minutes == 0 && (plotDirty != 0 || chunkDirty != 0 || entityDirty != 0) {
					t.Fatal("current bag-only touched spatial content")
				}
				if minutes == 1 && (plotDirty == 0 || moistDirty == 0 || size != 1 && chunkDirty == 0) {
					t.Fatal("one-minute witness didn't advance farmland")
				}
				sort.Float64s(samples)
				t.Logf("BAG_CATCHUP layout=%d minutes=%d verified=4 receipts=%d ledger=%d plot_dirty=%d moist_dirty=%d growth_dirty=%d chunk_dirty=%d chunk_xmin_changes=%d chunk_redundant=%d entity_dirty=%d entity_xmin_changes=%d entity_redundant=%d WAL_B=%d WAL_B_per_receipt=%.2f HTTP_p95_ms=%.2f", size, minutes, rowsAfter-rowsBefore, ledgerAfter-ledgerBefore, plotDirty, moistDirty, growthDirty, chunkDirty, chunkWrites, redundantChunk, entityDirty, entityWrites, redundantEntity, wal, float64(wal)/4, samples[3])
				if walInspect {
					var n, fpi, nonFPI, total int64
					e := db.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(fpi_length),0),coalesce(sum(record_length-fpi_length),0),coalesce(sum(record_length),0) FROM pg_get_wal_records_info($1::pg_lsn,$2::pg_lsn)`, lsn, end).Scan(&n, &fpi, &nonFPI, &total)
					if e != nil {
						t.Log("WAL record composition unavailable for bracket")
					} else {
						if fpi+nonFPI != total || total > wal {
							t.Fatal("WAL record accounting inconsistent")
						}
						t.Logf("BAG_WAL_RECORDS layout=%d minutes=%d count=%d fpi_bytes=%d non_fpi_bytes=%d record_bytes=%d lsn_bytes=%d alignment_header_bytes=%d", size, minutes, n, fpi, nonFPI, total, wal, wal-total)
					}
				}
				reportStorageWriterPGStats(t, pgBefore, pgAfter)
			})
		}
	}
}
