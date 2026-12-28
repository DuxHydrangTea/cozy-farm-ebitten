package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	r "cozyfarm.local/golang/internal/world/river"
)

type pauliRealToken struct {
	token    string
	revision int64
	cursor   time.Time
}

func pauliRealGET(q *mixedRun, p *mixedPlayer, old string) (pauliRealToken, bool, int, time.Duration, error) {
	req, e := http.NewRequestWithContext(q.ctx, "GET", q.base+protocol.RouteFarm, nil)
	if e != nil {
		return pauliRealToken{}, false, 0, 0, e
	}
	req.Header.Set("Authorization", "Bearer "+p.auth.AccessToken)
	req.Header.Set(protocol.FarmViewHeader, old)
	started := time.Now()
	resp, e := q.client.Do(req)
	if e != nil {
		return pauliRealToken{}, false, 0, 0, fmt.Errorf("GET transport")
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
	resp.Body.Close()
	elapsed := time.Since(started)
	if e != nil || resp.StatusCode != 200 {
		return pauliRealToken{}, false, 0, elapsed, fmt.Errorf("GET status=%d", resp.StatusCode)
	}
	tok := resp.Header.Get(protocol.FarmViewHeader)
	if !protocol.ValidFarmViewToken(tok) {
		return pauliRealToken{}, false, 0, elapsed, fmt.Errorf("missing token")
	}
	var un protocol.FarmUnchangedResponse
	if json.Unmarshal(raw, &un) == nil && un.Unchanged {
		if un.FarmID != p.auth.FarmID || old != tok || bytes.Contains(raw, []byte(`"snapshot"`)) {
			return pauliRealToken{}, false, 0, elapsed, fmt.Errorf("bad unchanged")
		}
		return pauliRealToken{tok, un.Revision, un.LastSimulatedAt}, true, len(raw), elapsed, nil
	}
	var v protocol.FarmResponse
	if json.Unmarshal(raw, &v) != nil || v.FarmID != p.auth.FarmID || len(v.Snapshot) == 0 {
		return pauliRealToken{}, false, 0, elapsed, fmt.Errorf("bad full")
	}
	return pauliRealToken{tok, v.Revision, v.LastSimulatedAt}, false, len(raw), elapsed, nil
}
func pauliRealReadPhase(t *testing.T, q *mixedRun, db *sql.DB, ps []*mixedPlayer) []pauliRealToken {
	t.Helper()
	tokens := make([]pauliRealToken, len(ps))
	var gameBefore, totalBefore, gameAfter, totalAfter int64
	if e := db.QueryRowContext(q.ctx, storageWriterReceiptCounts).Scan(&gameBefore, &totalBefore); e != nil {
		t.Fatal(e)
	}
	for round := 0; round < 10; round++ {
		start := time.Now()
		var wg sync.WaitGroup
		for i, p := range ps {
			wg.Add(1)
			go func(i int, p *mixedPlayer) {
				defer wg.Done()
				tok, hit, n, d, e := pauliRealGET(q, p, protocol.FarmViewInit)
				if e != nil || hit {
					t.Errorf("full read: %v", e)
					return
				}
				q.m.duration("real.full_get_ms", d)
				q.m.sample("real.full_bytes", float64(n))
				next, hit, n, d, e := pauliRealGET(q, p, tok.token)
				if e != nil {
					t.Error(e)
					return
				}
				if hit {
					if next.revision != tok.revision || !next.cursor.Equal(tok.cursor) {
						t.Error("hit changed anchor")
						return
					}
					q.m.duration("real.valid_hit_ms", d)
					q.m.sample("real.hit_bytes", float64(n))
				} else {
					if next.revision == tok.revision && next.cursor.Equal(tok.cursor) {
						t.Error("same-anchor miss")
						return
					}
					q.m.duration("real.natural_clock_miss_ms", d)
					q.m.count("real.natural_clock_miss")
				}
				tokens[i] = next
			}(i, p)
		}
		wg.Wait()
		if d := 750*time.Millisecond - time.Since(start); d > 0 {
			time.Sleep(d)
		}
	}
	if e := db.QueryRowContext(q.ctx, storageWriterReceiptCounts).Scan(&gameAfter, &totalAfter); e != nil || gameBefore != gameAfter {
		t.Fatal("read phase created gameplay receipt")
	}
	t.Logf("REAL_READ_CATCHUP all_internal_receipt_delta=%d (read phase outside writer WAL)", totalAfter-totalBefore)
	return tokens
}
func pauliRealMissPhase(t *testing.T, q *mixedRun, ps []*mixedPlayer, tokens []pauliRealToken, attempts []storageWriterAttempt) {
	t.Helper()
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func(i int, p *mixedPlayer) {
			defer wg.Done()
			if attempts[i].verifiedAt.IsZero() || tokens[i].token == "" {
				t.Error("miss has no prior verified mutation/token")
				return
			}
			next, hit, n, d, e := pauliRealGET(q, p, tokens[i].token)
			if e != nil || hit || next.revision < attempts[i].baseRevision+1 || next.token == tokens[i].token {
				t.Errorf("mutation miss invalid: %v", e)
				return
			}
			q.m.duration("real.after_mutation_miss_ms", d)
			q.m.sample("real.miss_bytes", float64(n))
			if !next.cursor.Equal(tokens[i].cursor) {
				q.m.count("real.miss_cursor_changed")
			}
			q.m.sample("real.miss_revision_before_extra", float64(attempts[i].baseRevision-tokens[i].revision))
			q.m.sample("real.miss_revision_after_extra", float64(next.revision-attempts[i].baseRevision-1))
			if tokens[i].revision == attempts[i].baseRevision && next.revision == attempts[i].baseRevision+1 {
				q.m.duration("real.mutation_only_miss_ms", d)
			} else {
				q.m.duration("real.extra_revision_and_mutation_miss_ms", d)
			}
		}(i, p)
	}
	wg.Wait()
}
func pauliRealShip(q *mixedRun, p *mixedPlayer, a *storageWriterAttempt) error {
	if a == nil {
		return fmt.Errorf("ship needs measured attempt")
	}
	b, e := q.call("GET", protocol.RouteFarm, p.auth.AccessToken, "", nil, 200)
	if e != nil {
		return e
	}
	var v protocol.FarmResponse
	if json.Unmarshal(b, &v) != nil {
		return fmt.Errorf("view invalid")
	}
	if e = waitMixed(q.ctx, 3*time.Second, func() bool { _, pose, _, _ := p.sock.latest(); return pose.Revision == v.Revision && !pose.Moving }); e != nil {
		return e
	}
	before, st, e := q.snapshot(p)
	if e != nil || before.Revision != v.Revision {
		return fmt.Errorf("pre-action witness")
	}
	_, pose, _, _ := p.sock.latest()
	it := r.ProduceItem(r.CropWheat)
	req := protocol.CommandRequest{RequestID: a.key.request, ExpectedRevision: v.Revision, Type: protocol.CommandShip, Payload: json.RawMessage(fmt.Sprintf(`{"item_id":%d,"quantity":40}`, it))}
	a.hasIntent = true
	a.baseRevision = v.Revision
	raw, e := q.call("POST", protocol.RouteFarmCommands, p.auth.AccessToken, strconv.FormatUint(pose.Generation, 10), req, 200)
	if e != nil {
		return e
	}
	a.receiptAt = time.Now()
	a.receipt = bytes.Clone(raw)
	var receipt protocol.CommandResponse
	var result domain.Result
	if json.Unmarshal(raw, &receipt) != nil || receipt.Revision != before.Revision+1 || json.Unmarshal(receipt.Result, &result) != nil || result.Affected != 1 || result.Quantity != 40 {
		return fmt.Errorf("ship receipt invalid")
	}
	after, post, e := q.snapshot(p)
	if e != nil || after.Revision != receipt.Revision || post.Coins != st.Coins || post.BagQty(it) != st.BagQty(it)-40 || post.ShipQty(it) != st.ShipQty(it)+40 {
		return fmt.Errorf("shipping conservation")
	}
	a.verifiedAt = time.Now()
	q.m.count("bag.verified")
	return nil
}
func pauliRealSizes(t *testing.T, ctx context.Context, db *sql.DB, repo *storage.Postgres, players []*mixedPlayer, phase, layout string) {
	t.Helper()
	var canonical int64
	for _, p := range players {
		v, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
		if e != nil {
			t.Fatal(e)
		}
		canonical += int64(len(v.Data))
	}
	var n, legacy, archives, archiveBytes, aux, chunk, entity, items, containers, wallets int64
	e := db.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM farms WHERE storage_schema_version=2),
  (SELECT coalesce(sum(octet_length(snapshot)),0) FROM farms),
  (SELECT count(*) FROM farm_storage_migrations),
  (SELECT coalesce(sum(octet_length(source_snapshot)),0) FROM farm_storage_migrations),
  (SELECT coalesce(sum(octet_length(aux)),0) FROM farm_projections),
  (SELECT coalesce(sum(octet_length(data)),0) FROM farm_chunks),
  (SELECT coalesce(sum(octet_length(data)),0) FROM farm_entities),
  (SELECT count(*) FROM inventory_items),(SELECT count(*) FROM inventory_containers),(SELECT count(*) FROM player_wallets)`).Scan(&n, &legacy, &archives, &archiveBytes, &aux, &chunk, &entity, &items, &containers, &wallets)
	if e != nil {
		t.Fatal(e)
	}
	if layout == "1" && (n != 0 || legacy != canonical || archives != 0) {
		t.Fatal("V1 size witness")
	}
	if layout != "1" && (n != int64(len(players)) || legacy != 0 || archives != n || wallets != n || containers != 3*n) {
		t.Fatal("V2 size witness")
	}
	t.Logf("REAL_SIZE_OUTSIDE_CUTOFF phase=%s layout=%s reconstructed_canonical_bytes=%d active_v1=%d aux_payload_bytes=%d chunks_payload_bytes=%d entities_payload_bytes=%d item_rows=%d container_rows=%d wallet_rows=%d archived_source_bytes=%d", phase, layout, canonical, legacy, aux, chunk, entity, items, containers, wallets, archiveBytes)
	for _, table := range []string{"farms", "farm_projections", "farm_chunks", "farm_entities", "player_wallets", "inventory_items", "inventory_containers", "farm_storage_migrations", "economy_ledger", "farm_command_receipts"} {
		var data, indexes, total int64
		if e = db.QueryRowContext(ctx, `SELECT pg_table_size($1::regclass),pg_indexes_size($1::regclass),pg_total_relation_size($1::regclass)`, table).Scan(&data, &indexes, &total); e != nil {
			t.Fatal(e)
		}
		t.Logf("REAL_ALLOCATION phase=%s table=%s heap_toast_bytes=%d indexes=%d total=%d", phase, table, data, indexes, total)
	}
}
