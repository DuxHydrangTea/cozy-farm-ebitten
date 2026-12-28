package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// These are client-side measurement records, never server runtime state.
type storageWriterKey struct{ farm, request string }
type storageWriterAttempt struct {
	key                                                                         storageWriterKey
	hasIntent                                                                   bool
	baseRevision                                                                int64
	admitted, armStart, armAck, releaseStart, releaseAck, receiptAt, verifiedAt time.Time
	receipt                                                                     []byte
}
type storageWriterRow struct {
	Farm     string `json:"farm"`
	Request  string `json:"request"`
	Base     int64  `json:"base"`
	Revision int64  `json:"revision"`
	Hex      string `json:"response_hex"`
}

func (r storageWriterRow) key() storageWriterKey { return storageWriterKey{r.Farm, r.Request} }

type storageWriterCutoff struct {
	stats       storageWriterStats
	allReceipts int64
	rows        map[storageWriterKey]storageWriterRow
	start, end  time.Time
}

// One read-only statement for receipt identity, size and WAL insert position.
// Receipt rows use this statement's MVCC snapshot; the cluster LSN cannot
// be made transactional. The local interval bounds the observation, not
// exact atomicity of background WAL with the receipt census.
const storageWriterCutoffSQL = `
WITH receipt_census AS MATERIALIZED (
 SELECT count(*) AS total,
 coalesce(json_agg(json_build_object('farm',farm_id::text,'request',request_id,
 'base',base_revision,'revision',result_revision,'response_hex',encode(response,'hex')))
 FILTER (WHERE request_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'), '[]'::json) AS gameplay
 FROM farm_command_receipts
), farm_census AS MATERIALIZED (
 SELECT count(*) AS total,count(*) FILTER (WHERE snapshot IS NULL) AS null_snapshots,coalesce(sum(octet_length(snapshot)),0) AS logical,
 coalesce(sum(pg_column_size(snapshot)),0) AS physical FROM farms
)
SELECT pg_current_wal_insert_lsn()::text, r.total, r.gameplay, f.total,
 f.null_snapshots, f.logical, f.physical, pg_total_relation_size('farms'),
 pg_total_relation_size('farm_command_receipts')
FROM receipt_census r CROSS JOIN farm_census f`

func readStorageWriterCutoff(ctx context.Context, db *sql.DB) (storageWriterCutoff, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	v := storageWriterCutoff{start: time.Now(), rows: map[storageWriterKey]storageWriterRow{}}
	var raw []byte
	var nullSnapshots int64
	err := db.QueryRowContext(ctx, storageWriterCutoffSQL).Scan(&v.stats.lsn, &v.allReceipts, &raw, &v.stats.rows, &nullSnapshots, &v.stats.logical, &v.stats.physical, &v.stats.farms, &v.stats.receipts)
	v.end = time.Now()
	v.stats.pool = db.Stats()
	if err != nil {
		return v, err
	}
	layout := os.Getenv("COZYFARM_S1_REAL_AB")
	if layout == "16" || layout == "32" {
		if nullSnapshots != v.stats.rows {
			return v, fmt.Errorf("mixed active layout: null=%d rows=%d", nullSnapshots, v.stats.rows)
		}
	} else if err = requireStorageWriterV1Snapshots(nullSnapshots); err != nil {
		return v, err
	}
	var rows []storageWriterRow
	if err = json.Unmarshal(raw, &rows); err != nil {
		return v, err
	}
	for _, row := range rows {
		k := row.key()
		if k.farm == "" || k.request == "" || row.Base < 0 || row.Revision <= row.Base {
			return v, fmt.Errorf("malformed receipt census")
		}
		if _, dup := v.rows[k]; dup {
			return v, fmt.Errorf("duplicate receipt census")
		}
		v.rows[k] = row
	}
	return v, nil
}

// V1 size queries cannot describe a V2 active store with archived/null
// snapshot columns. Refuse instead of emitting a misleading zero.
func requireStorageWriterV1Snapshots(nullSnapshots int64) error {
	if nullSnapshots != 0 {
		return fmt.Errorf("V1 comparative size census unavailable: %d NULL snapshots; use authoritative V2 adapter", nullSnapshots)
	}
	return nil
}

type storageWriterCensus struct {
	newRows                                                            int
	matched, verified, unverified, late, missing, unexpected, mismatch int
}

// A verified row matches the actual attempt's farm, UUID, base/result
// revision and byte-exact successful HTTP body. A late row is first seen
// in the post-drain census, not proof of its exact commit instant.
func classifyStorageWriterCutoff(attempts []storageWriterAttempt, initial, ended, final storageWriterCutoff) storageWriterCensus {
	var c storageWriterCensus
	seen := make(map[storageWriterKey]bool, len(attempts))
	for _, a := range attempts {
		if seen[a.key] {
			c.mismatch++
			continue
		}
		seen[a.key] = true
		row, ok := final.rows[a.key]
		if !ok {
			c.missing++
			if !a.verifiedAt.IsZero() {
				c.mismatch++
			}
			continue
		}
		if _, existed := initial.rows[a.key]; existed {
			c.mismatch++
			continue
		}
		c.matched++
		if _, ok = ended.rows[a.key]; !ok {
			c.late++
		}
		b, err := hex.DecodeString(row.Hex)
		if !a.hasIntent || row.Base != a.baseRevision || row.Revision != a.baseRevision+1 || err != nil || len(b) == 0 || (len(a.receipt) > 0 && !bytes.Equal(b, a.receipt)) || (!a.verifiedAt.IsZero() && len(a.receipt) == 0) {
			c.mismatch++
			c.unverified++
			continue
		}
		if a.verifiedAt.IsZero() {
			c.unverified++
			continue
		}
		c.verified++
	}
	for k := range final.rows {
		if _, old := initial.rows[k]; !old {
			c.newRows++
			if !seen[k] {
				c.unexpected++
			}
		}
	}
	for k, row := range initial.rows {
		if next, ok := final.rows[k]; !ok || row != next {
			c.mismatch++
		}
	}
	for k, row := range ended.rows {
		if next, ok := final.rows[k]; !ok || row != next {
			c.mismatch++
		}
	}
	return c
}

func cleanStorageWriterWAL(c storageWriterCensus, n, fresh, errors int, stable bool) bool {
	return n > 0 && fresh == n && errors == 0 && stable &&
		c.newRows == n && c.matched == n && c.verified == n &&
		c.unverified == 0 && c.late == 0 && c.missing == 0 && c.unexpected == 0 && c.mismatch == 0
}

func cutoffStable(a, b storageWriterCutoff) bool {
	if a.allReceipts != b.allReceipts || len(a.rows) != len(b.rows) {
		return false
	}
	for k, r := range a.rows {
		if b.rows[k] != r {
			return false
		}
	}
	return true
}

type storageWriterPGStats struct {
	walOK, checkpointOK                  bool
	records, fpi, walBytes               int64
	checkpointTimed, checkpointRequested int64
	walReset, checkpointReset            string
}

func readStorageWriterPGStats(ctx context.Context, db *sql.DB) storageWriterPGStats {
	var s storageWriterPGStats
	s.walOK = db.QueryRowContext(ctx, `SELECT wal_records,wal_fpi,wal_bytes::bigint,coalesce(stats_reset::text,'') FROM pg_stat_wal`).Scan(&s.records, &s.fpi, &s.walBytes, &s.walReset) == nil
	s.checkpointOK = db.QueryRowContext(ctx, `SELECT num_timed,num_requested,coalesce(stats_reset::text,'') FROM pg_stat_checkpointer`).Scan(&s.checkpointTimed, &s.checkpointRequested, &s.checkpointReset) == nil
	return s
}
func reportStorageWriterPGStats(t *testing.T, a, b storageWriterPGStats) {
	if a.walOK && b.walOK && a.walReset == b.walReset && b.records >= a.records && b.fpi >= a.fpi && b.walBytes >= a.walBytes {
		t.Logf("PG_STAT_WAL records_delta=%d fpi_delta=%d wal_bytes_delta=%d (cluster cumulative stats, possible flush lag)", b.records-a.records, b.fpi-a.fpi, b.walBytes-a.walBytes)
	} else {
		t.Log("PG_STAT_WAL unavailable/reset/invalid; use direct LSN measure")
	}
	if a.checkpointOK && b.checkpointOK && a.checkpointReset == b.checkpointReset && b.checkpointTimed >= a.checkpointTimed && b.checkpointRequested >= a.checkpointRequested {
		t.Logf("PG_STAT_CHECKPOINTER timed_delta=%d requested_delta=%d (cluster cumulative stats, possible flush lag)", b.checkpointTimed-a.checkpointTimed, b.checkpointRequested-a.checkpointRequested)
	} else {
		t.Log("PG_STAT_CHECKPOINTER unavailable/reset/invalid")
	}
}
func recordStorageWriterAttempt(m *mixedMetrics, a storageWriterAttempt, finished time.Time) {
	if !a.armAck.IsZero() {
		m.duration("comparative.arm_request_to_ack_ms", a.armAck.Sub(a.armStart))
		m.duration("comparative.admission_to_arm_ack_ms", a.armAck.Sub(a.admitted))
	}
	if !a.releaseAck.IsZero() {
		m.duration("comparative.release_request_to_ack_ms", a.releaseAck.Sub(a.releaseStart))
		m.duration("comparative.admission_to_release_ack_ms", a.releaseAck.Sub(a.admitted))
	}
	if !a.receiptAt.IsZero() {
		m.duration("comparative.admission_to_receipt_observed_ms", a.receiptAt.Sub(a.admitted))
	}
	if !a.verifiedAt.IsZero() {
		m.duration("comparative.admission_to_verified_ms", a.verifiedAt.Sub(a.admitted))
		m.duration("comparative.receipt_observed_to_verified_ms", a.verifiedAt.Sub(a.receiptAt))
	}
	m.duration("comparative.admission_to_attempt_finished_ms", finished.Sub(a.admitted))
}

func TestStorageWriterCutoffIdentityAndLate(t *testing.T) {
	k := storageWriterKey{"farm1", "uuid1"}
	k2 := storageWriterKey{"farm2", "uuid2"}
	wrongFarm := storageWriterKey{"farm3", "uuid1"}
	verified := storageWriterAttempt{key: k, hasIntent: true, baseRevision: 7, receipt: []byte("receipt1"), verifiedAt: time.Now()}
	late := storageWriterAttempt{key: k2, hasIntent: true, baseRevision: 8}
	r1 := storageWriterRow{Farm: k.farm, Request: k.request, Base: 7, Revision: 8, Hex: hex.EncodeToString(verified.receipt)}
	r2 := storageWriterRow{Farm: k2.farm, Request: k2.request, Base: 8, Revision: 9, Hex: "00"}
	other := storageWriterRow{Farm: wrongFarm.farm, Request: wrongFarm.request, Base: 7, Revision: 8, Hex: r1.Hex}
	initial := storageWriterCutoff{rows: map[storageWriterKey]storageWriterRow{}}
	ended := storageWriterCutoff{rows: map[storageWriterKey]storageWriterRow{k: r1}}
	final := storageWriterCutoff{rows: map[storageWriterKey]storageWriterRow{k: r1, k2: r2, wrongFarm: other}}
	got := classifyStorageWriterCutoff([]storageWriterAttempt{verified, late}, initial, ended, final)
	if got != (storageWriterCensus{newRows: 3, matched: 2, verified: 1, unverified: 1, late: 1, unexpected: 1}) {
		t.Fatalf("unexpected census: %+v", got)
	}
	if cutoffStable(ended, final) {
		t.Fatal("late writes hidden")
	}
	final.rows[k] = storageWriterRow{Farm: k.farm, Request: k.request, Base: 7, Revision: 8, Hex: "00"}
	got = classifyStorageWriterCutoff([]storageWriterAttempt{verified, late}, initial, ended, final)
	if got.verified != 0 || got.unverified != 2 || got.mismatch == 0 {
		t.Fatalf("changed receipt accepted: %+v", got)
	}
	delete(final.rows, k)
	got = classifyStorageWriterCutoff([]storageWriterAttempt{verified, late}, initial, ended, final)
	if got.missing != 1 || got.mismatch == 0 {
		t.Fatalf("missing verified accepted: %+v", got)
	}
}

func TestStorageWriterCleanWALAndNullSizeGuard(t *testing.T) {
	if requireStorageWriterV1Snapshots(0) != nil || requireStorageWriterV1Snapshots(1) == nil {
		t.Fatal("V1 null-snapshot guard")
	}
	pass := storageWriterCensus{newRows: 4, matched: 4, verified: 4}
	if !cleanStorageWriterWAL(pass, 4, 4, 0, true) {
		t.Fatal("clean run denied")
	}
	for _, bad := range []storageWriterCensus{
		{newRows: 5, matched: 4, verified: 4, unexpected: 1},
		{newRows: 4, matched: 4, verified: 3, unverified: 1},
		{newRows: 4, matched: 4, verified: 4, late: 1},
		{newRows: 4, matched: 4, verified: 4, mismatch: 1},
		{newRows: 3, matched: 3, verified: 3, missing: 1},
	} {
		if cleanStorageWriterWAL(bad, 4, 4, 0, true) {
			t.Fatal("dirty run permitted")
		}
	}
	if cleanStorageWriterWAL(pass, 4, 3, 0, true) || cleanStorageWriterWAL(pass, 4, 4, 1, true) || cleanStorageWriterWAL(pass, 4, 4, 0, false) {
		t.Fatal("stale sockets, errors, or unstable cutoff permitted")
	}
}
