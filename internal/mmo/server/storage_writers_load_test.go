package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const storageWriterCrops = 8500

// Internal catch-up and pose commits also write receipts. Only canonical
// client UUID rows can represent one of these gameplay attempts.
const storageWriterReceiptCounts = `SELECT count(*) FILTER (WHERE request_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'), count(*) FROM farm_command_receipts`

// Only the isolated fixture is synthesized. Preserve the actual unplanted
// starter target by never modifying existing plots or the gate neighborhood.
// Each added crop is legal terrain, clearance and resource occupancy.
func seedStorageWriterFarm(ctx context.Context, before storage.Snapshot, large bool, m *mixedMetrics, checkWheat bool) (storage.Snapshot, []byte, error) {
	f := domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}
	start := time.Now()
	s, err := domain.Decode(f)
	m.duration("setup.fixture_decode_validate_ms", time.Since(start))
	if err != nil {
		return storage.Snapshot{}, nil, err
	}
	if os.Getenv("COZYFARM_S1_REAL_AB") != "" && os.Getenv("COZYFARM_S1_REAL_ACTION") == "ship" {
		s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 100
	}
	if large {
		planted := 0
		gate := r.FarmTownGate()
		for row := 0; row < r.Rows && planted < storageWriterCrops; row++ {
			for col := 0; col < r.Cols && planted < storageWriterCrops; col++ {
				if ctx.Err() != nil {
					return storage.Snapshot{}, nil, ctx.Err()
				}
				p := r.At(row, col)
				if absStorageWriter(row-gate.Row) <= 6 && absStorageWriter(col-gate.Col) <= 6 {
					continue
				}
				if _, ok := s.Fields[p.ID()]; ok || !s.CanCultivate(p) {
					continue
				}
				s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Moist: 80, Growth: float64(planted%10) / 10}
				planted++
			}
		}
		if planted != storageWriterCrops {
			return storage.Snapshot{}, nil, fmt.Errorf("only %d legal crop cells", planted)
		}
	}
	start = time.Now()
	if err = s.Validate(); err != nil {
		return storage.Snapshot{}, nil, err
	}
	f.Data, err = json.Marshal(s)
	m.duration("setup.fixture_validate_encode_ms", time.Since(start))
	if err != nil {
		return storage.Snapshot{}, nil, err
	}
	// Native checkpoint itself validates the snapshot and actual gate.
	f, err = domain.CheckpointPose(ctx, f, r.FarmTownGate().Center())
	if err != nil {
		return storage.Snapshot{}, nil, err
	}
	start = time.Now()
	final, err := domain.Decode(f)
	if err != nil {
		return storage.Snapshot{}, nil, err
	}
	m.duration("setup.final_fixture_decode_validate_ms", time.Since(start))
	if checkWheat {
		if err = verifyStorageWriterWheatFixture(final, large); err != nil {
			return storage.Snapshot{}, nil, err
		}
	}
	before.Data, before.LastSimulatedAt = f.Data, f.LastSimulatedAt
	m.sample("setup.fixture_json_bytes", float64(len(f.Data)))
	return before, []byte(`{"qa_storage_writer":true}`), nil
}

func storageWriterWheat(p r.Plot) bool { return p.Planted && !p.Bare && p.Crop == r.CropWheat }

func verifyStorageWriterWheatFixture(s *r.State, large bool) error {
	count := 0
	for id, p := range s.Fields {
		if p.Planted {
			if !storageWriterWheat(p) || !s.CanCultivate(r.From(id)) {
				return fmt.Errorf("unexpected non-Wheat or illegal synthetic crop")
			}
			count++
		}
	}
	want := 0
	if large {
		want = storageWriterCrops
	}
	if count != want {
		return fmt.Errorf("synthetic Wheat count %d want %d", count, want)
	}
	return nil
}

func absStorageWriter(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

type storageWriterStats struct {
	lsn                                      string
	rows, logical, physical, farms, receipts int64
	pool                                     sql.DBStats
}

func readStorageWriterStats(ctx context.Context, db *sql.DB) (storageWriterStats, error) {
	var v storageWriterStats
	// LSN is cluster-wide, valid as a workload estimate only on otherwise
	// idle dedicated disposable PG. Includes background/maintenance writes.
	if err := db.QueryRowContext(ctx, "SELECT pg_current_wal_insert_lsn()::text").Scan(&v.lsn); err != nil {
		return v, err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(octet_length(snapshot)),0),coalesce(sum(pg_column_size(snapshot)),0) FROM farms").Scan(&v.rows, &v.logical, &v.physical); err != nil {
		return v, err
	}
	if err := db.QueryRowContext(ctx, "SELECT pg_total_relation_size('farms'),pg_total_relation_size('farm_command_receipts')").Scan(&v.farms, &v.receipts); err != nil {
		return v, err
	}
	v.pool = db.Stats()
	return v, nil
}

func reportStorageWriterMetrics(t *testing.T, m *mixedMetrics) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.counts))
	for k := range m.counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		t.Logf("COUNT %s=%d", k, m.counts[k])
	}
	keys = keys[:0]
	for k := range m.durations {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := m.durations[k]
		if len(v) == 0 {
			continue
		}
		slices.Sort(v)
		p := func(q float64) float64 { return v[int(math.Ceil(q*float64(len(v))))-1] }
		t.Logf("SAMPLE %s n=%d min=%.2f p50=%.2f p95=%.2f p99=%.2f max=%.2f", k, len(v), v[0], p(.50), p(.95), p(.99), v[len(v)-1])
	}
}

// Opt-in storage baseline: actual authenticated private-farm TCP + WS +
// real cadence on every account. Never changes runtime limits, clocks,
// SQL schema or worker count. One sow per farmer (not a sustained rate).
func TestPostgresStorageWriters(t *testing.T) {
	testPostgresStorageWriters(t, false)
}

func TestPostgresStorageWritersComparative(t *testing.T) {
	if os.Getenv("COZYFARM_MMO_STORAGE_COMPARATIVE") != "1" {
		t.Skip("set explicit comparative benchmark flag")
	}
	testPostgresStorageWriters(t, true)
}

func testPostgresStorageWriters(t *testing.T, comparative bool) {
	nstr := os.Getenv("COZYFARM_MMO_STORAGE_WRITERS")
	if nstr == "" {
		t.Skip("set COZYFARM_MMO_STORAGE_WRITERS=4 or 100 on disposable loopback PostgreSQL")
	}
	n, err := strconv.Atoi(nstr)
	if err != nil || (n != 4 && n != 100) {
		t.Fatal("writers must be 4 or 100")
	}
	registered, fixtures, connected := 0, 0, 0
	setupReady := false
	if comparative {
		defer func() {
			t.Logf("SETUP_CENSUS requested=%d confirmed_registrations=%d fixture_ready=%d connected_initial_snapshot=%d ready=%t", n, registered, fixtures, connected, setupReady)
		}()
	}
	profile := os.Getenv("COZYFARM_MMO_STORAGE_PROFILE")
	if profile != "starter" && profile != "large" {
		t.Fatal("explicit starter or large profile required")
	}
	mode := os.Getenv("COZYFARM_MMO_STORAGE_RATE")
	rate := 0
	if mode != "burst" {
		rate, err = strconv.Atoi(mode)
		if err != nil || (rate != 10 && rate != 20 && rate != 50) {
			t.Fatal("explicit burst, 10, 20 or 50 admission rate required")
		}
	}
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Fatal("explicit disposable DSN required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	loop := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if err != nil || !loop(cfg.Host) || !strings.HasSuffix(cfg.Database, "_test") {
		t.Fatal("refusing non-loopback/non-test database")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !loop(fb.Host) {
			t.Fatal("refusing remote fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal("nonce")
	}
	schema := "cozyfarm_storage_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create owned schema")
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("cleanup owned schema failed")
		} else {
			t.Log("owned schema cleaned")
		}
	}()
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(15 * time.Minute)
	var active string
	if db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active) != nil || active != schema {
		t.Fatal("schema mismatch")
	}
	repo := storage.New(db)
	layout := os.Getenv("COZYFARM_S1_REAL_AB")
	var trace *pauliRealJoinTrace
	if layout != "" {
		if n != 4 || !comparative || (layout != "1" && layout != "16" && layout != "32") || (os.Getenv("COZYFARM_S1_REAL_ACTION") != "sow" && os.Getenv("COZYFARM_S1_REAL_ACTION") != "ship") {
			t.Fatal("explicit four-writer comparative layout")
		}
		if layout != "1" {
			size, _ := strconv.Atoi(layout)
			codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
			if e != nil {
				t.Fatal(e)
			}
			var actual persistv2.Codec = codec
			if os.Getenv("COZYFARM_S1_JOIN_TRACE") == "1" {
				trace = &pauliRealJoinTrace{inner: codec, counts: map[string]int{}}
				actual = trace
				defer trace.report(t)
			}
			repo, e = storage.NewWithProjection(db, actual, func(s storage.Snapshot) error {
				_, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal("migration")
	}
	h, err := NewCadenceTownHTTP(ctx, repo, realtime.SystemClock{}, auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if err != nil {
		t.Fatal("configure exact runtime")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		h.Close()
		t.Fatal("loopback listen")
	}
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); h.Close(); <-done }()
	m := &mixedMetrics{durations: map[string][]float64{}, counts: map[string]int{}}
	defer reportStorageWriterMetrics(t, m)
	transport := &http.Transport{MaxIdleConns: 100, MaxIdleConnsPerHost: 100}
	defer transport.CloseIdleConnections()
	q := &mixedRun{ctx: ctx, base: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String(), client: &http.Client{Transport: transport, Timeout: 8 * time.Second}, repo: repo, m: m, allowed: map[string]string{}}
	players := make([]*mixedPlayer, 0, n)
	defer func() {
		for _, p := range players {
			if p.sock != nil {
				p.sock.close()
			}
		}
	}()
	setup := time.Now()
	for i := range n {
		if i > 0 && n == 100 {
			time.Sleep(2300 * time.Millisecond)
		}
		body, e := q.call("POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: fmt.Sprintf("qa_storage_%03d", i), Password: "qa-storage-only-passphrase"}, 201)
		if e != nil {
			t.Fatalf("register %d/%d: %v", i, n, e)
		}
		p := &mixedPlayer{}
		if json.Unmarshal(body, &p.auth) != nil || p.auth.FarmID == "" {
			t.Fatal("bad synthetic account")
		}
		registered++
		hash := sha256.Sum256([]byte("qa-storage-fixture-" + profile))
		_, e = repo.Apply(ctx, p.auth.Account.ID, p.auth.FarmID, "qa-storage-fixture", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			return seedStorageWriterFarm(ctx, before, profile == "large", m, comparative)
		})
		if e != nil {
			t.Fatalf("fixture %d: %v", i, e)
		}
		if layout != "1" && layout != "" {
			v, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = repo.MigrateFarmV2(ctx, p.auth.Account.ID, p.auth.FarmID, v.Revision, sha256.Sum256(v.Data)); e != nil {
				t.Fatal(e)
			}
		}
		fixtures++
		players = append(players, p)
		if (i+1)%25 == 0 {
			t.Logf("registered %d/%d", i+1, n)
		}
	}
	for i, p := range players {
		p.sock, err = q.connect(p, "")
		if err != nil {
			t.Fatalf("farm connect %d: %v", i, err)
		}
		connected++
		// Actual setup connection pacing, not measured workload.
		if n == 100 {
			time.Sleep(110 * time.Millisecond)
		}
	}
	if err = waitMixed(ctx, 5*time.Second, func() bool {
		for _, p := range players {
			_, pose, _, at := p.sock.latest()
			if pose.Generation == 0 || pose.Moving || time.Since(at) > time.Second {
				return false
			}
		}
		return true
	}); err != nil {
		t.Fatal("all farm sockets not fresh")
	}
	setupReady = true
	var tokens []pauliRealToken
	if layout != "" {
		if trace != nil {
			tokens = pauliTraceReadPhase(t, q, db, players, trace)
		} else {
			tokens = pauliRealReadPhase(t, q, db, players)
		}
		pauliRealSizes(t, ctx, db, repo, players, "before", layout)
	}
	t.Logf("setup profile=%s clients=%d duration=%s", profile, n, time.Since(setup))
	// Exclude synthetic setup from both WAL and pool counters.
	var receiptBefore, receiptAfter, totalBefore, totalAfter int64
	var baseline, attemptsEnded, cutoff storageWriterCutoff
	var statsBefore, statsAfter storageWriterPGStats
	var attempts []storageWriterAttempt
	var before, after storageWriterStats
	if comparative {
		attempts = make([]storageWriterAttempt, len(players))
		for i, p := range players {
			id, e := auth.GenerateUUID()
			if e != nil {
				t.Fatal("attempt UUID")
			}
			attempts[i].key = storageWriterKey{p.auth.FarmID, id}
		}
		var fsync, syncCommit, fpw, compression, checkpointTimeout, maxWAL string
		if db.QueryRowContext(ctx, `SELECT current_setting('fsync'),current_setting('synchronous_commit'),current_setting('full_page_writes'),current_setting('wal_compression'), current_setting('checkpoint_timeout'),current_setting('max_wal_size')`).Scan(&fsync, &syncCommit, &fpw, &compression, &checkpointTimeout, &maxWAL) == nil {
			t.Logf("PG_SETTINGS fsync=%s synchronous_commit=%s full_page_writes=%s wal_compression=%s checkpoint_timeout=%s max_wal_size=%s", fsync, syncCommit, fpw, compression, checkpointTimeout, maxWAL)
		} else {
			t.Log("PG_SETTINGS unavailable")
		}
		statsBefore = readStorageWriterPGStats(ctx, db)
		baseline, err = readStorageWriterCutoff(ctx, db)
		if err != nil {
			t.Fatalf("comparative baseline census refused: %v", err)
		}
		before = baseline.stats
		receiptBefore, totalBefore = int64(len(baseline.rows)), baseline.allReceipts
		if receiptBefore != 0 {
			t.Fatal("unexpected gameplay UUID receipt before workload")
		}
	} else {
		if db.QueryRowContext(ctx, storageWriterReceiptCounts).Scan(&receiptBefore, &totalBefore) != nil {
			t.Fatal("receipt count before")
		}
		before, err = readStorageWriterStats(ctx, db)
	}
	if err != nil || before.rows != int64(n) {
		t.Fatal("before stats")
	}
	q.phase.Store(1)
	var wg sync.WaitGroup
	epoch := time.Now().Add(100 * time.Millisecond)
	var admittedFirst, admittedLast time.Time
	for i, p := range players {
		scheduled := epoch
		if rate > 0 {
			scheduled = epoch.Add(time.Duration(i) * time.Second / time.Duration(rate))
		}
		if d := time.Until(scheduled); d > 0 {
			time.Sleep(d)
		}
		admitted := time.Now()
		if rate > 0 && !admittedLast.IsZero() {
			if d := time.Second/time.Duration(rate) - admitted.Sub(admittedLast); d > 0 {
				time.Sleep(d)
				admitted = time.Now()
			}
		}
		if admittedFirst.IsZero() {
			admittedFirst = admitted
		}
		admittedLast = admitted
		m.duration("writer.schedule_to_admission_ms", admitted.Sub(scheduled))
		var attempt *storageWriterAttempt
		if comparative {
			attempt = &attempts[i]
			attempt.admitted = admitted
		}
		wg.Add(1)
		go func(p *mixedPlayer, scheduled, admitted time.Time, attempt *storageWriterAttempt) {
			defer wg.Done()
			m.duration("writer.admission_to_start_ms", time.Since(admitted))
			var e error
			if layout != "" && os.Getenv("COZYFARM_S1_REAL_ACTION") == "ship" {
				e = pauliRealShip(q, p, attempt)
			} else {
				e = q.actionObserved(p, protocol.CommandSow, r.At(59, 96), scheduled, attempt)
			}
			if e != nil {
				m.count("writer.failed")
				t.Errorf("writer: %v", e)
			}
			// Record completion independently of pending status/verification.
			m.duration("writer.admission_to_complete_ms", time.Since(admitted))
			m.count("writer.completed")
			if attempt != nil {
				recordStorageWriterAttempt(m, *attempt, time.Now())
			}
		}(p, scheduled, admitted, attempt)
	}
	wg.Wait()
	finished := time.Now()
	var fresh int
	var exact storageWriterCensus
	stableCutoff := false
	if comparative {
		// Client timeouts remain failures. Allow bounded worker drain with no
		// extra network commands, while the actual sockets stay connected.
		attemptsEnded, err = readStorageWriterCutoff(ctx, db)
		if err != nil {
			t.Fatalf("first exact census refused: %v", err)
		}
		timer := time.NewTimer(3 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			t.Fatal("drain context canceled")
		case <-timer.C:
		}
		cutoff, err = readStorageWriterCutoff(ctx, db)
		if err != nil {
			t.Fatalf("final exact census refused: %v", err)
		}
		for _, p := range players {
			_, _, _, at := p.sock.latest()
			if time.Since(at) < time.Second {
				fresh++
			}
		}
		socketsAt := time.Now()
		q.phase.Store(0)
		after = cutoff.stats
		receiptAfter, totalAfter = int64(len(cutoff.rows)), cutoff.allReceipts
		exact = classifyStorageWriterCutoff(attempts, baseline, attemptsEnded, cutoff)
		statsAfter = readStorageWriterPGStats(ctx, db)
		// Observe a second census as a guard against post-cutoff receipt races;
		// don't move the denominator or WAL cutoff to hide late mutations.
		check, e := readStorageWriterCutoff(ctx, db)
		if e != nil {
			t.Fatalf("post-cutoff receipt probe refused: %v", e)
		}
		stableCutoff = cutoffStable(cutoff, check)
		if !stableCutoff {
			t.Errorf("receipt census changed after cutoff; WAL attribution ambiguous (UUID delta=%d, all rows delta=%d)", len(check.rows)-len(cutoff.rows), check.allReceipts-cutoff.allReceipts)
		}
		t.Logf("CUTOFF query_start_utc=%s query_end_utc=%s sockets_sample_utc=%s bracket_ms=%.3f drain_ms=%.2f", cutoff.start.UTC().Format(time.RFC3339Nano), cutoff.end.UTC().Format(time.RFC3339Nano), socketsAt.UTC().Format(time.RFC3339Nano), float64(socketsAt.Sub(cutoff.start))/float64(time.Millisecond), float64(cutoff.start.Sub(finished))/float64(time.Millisecond))
		t.Logf("EXACT offered=%d admitted=%d new_uuid_rows=%d matched=%d verified=%d committed_unverified=%d late_first_seen_after_attempts=%d missing=%d unexpected=%d mismatch=%d all_receipt_delta=%d", n, n, exact.newRows, exact.matched, exact.verified, exact.unverified, exact.late, exact.missing, exact.unexpected, exact.mismatch, totalAfter-totalBefore)
		reportStorageWriterPGStats(t, statsBefore, statsAfter)
	} else {
		q.phase.Store(0)
		after, err = readStorageWriterStats(ctx, db)
		if db.QueryRowContext(ctx, storageWriterReceiptCounts).Scan(&receiptAfter, &totalAfter) != nil {
			t.Fatal("receipt count after")
		}
	}
	if err != nil || after.rows != int64(n) {
		t.Fatal("after stats")
	}
	var wal int64
	if db.QueryRowContext(ctx, "SELECT pg_wal_lsn_diff($1::pg_lsn,$2::pg_lsn)::bigint", after.lsn, before.lsn).Scan(&wal) != nil || wal < 0 {
		t.Fatal("WAL difference")
	}
	m.mu.Lock()
	verified := m.counts["cadence.verified"] + m.counts["bag.verified"]
	errors := 0
	for k, v := range m.counts {
		if strings.HasPrefix(k, "invariant.") || k == "ws.unexpected_close" || k == "ws.write_error" {
			errors += v
		}
	}
	m.mu.Unlock()
	committed := receiptAfter - receiptBefore
	if comparative {
		committed = int64(exact.newRows)
		if fresh != n {
			t.Errorf("final fresh socket witness incomplete: %d/%d", fresh, n)
		}
		if verified != exact.verified || exact.unexpected > 0 || exact.mismatch > 0 || exact.unverified > 0 || exact.late > 0 || exact.missing > 0 {
			t.Error("exact receipt verification incomplete")
		}
		verified = exact.verified
	}
	t.Logf("WRITERS profile=%s mode=%s clients=%d admitted=%d verified=%d gameplay_receipt_rows_delta=%d all_receipt_rows_delta=%d window_sec=%.3f completion_per_sec=%.2f", profile, mode, n, n, verified, committed, totalAfter-totalBefore, finished.Sub(admittedFirst).Seconds(), float64(verified)/finished.Sub(admittedFirst).Seconds())
	if rate == 0 {
		t.Logf("ADMISSION burst span_ms=%.3f (not wire arrival)", float64(admittedLast.Sub(admittedFirst))/float64(time.Millisecond))
	} else if admittedLast.After(admittedFirst) {
		t.Logf("ADMISSION span_sec=%.3f observed_rate=%.2f (not wire arrival)", admittedLast.Sub(admittedFirst).Seconds(), float64(n-1)/admittedLast.Sub(admittedFirst).Seconds())
	}
	if !comparative {
		for _, p := range players {
			_, _, _, at := p.sock.latest()
			if time.Since(at) < time.Second {
				fresh++
			}
		}
	}
	t.Logf("SOCKETS fresh_at_end=%d/%d (snapshot within 1s; coalescing may delay frames)", fresh, n)
	if layout == "" || layout == "1" {
		t.Logf("STORAGE logical_snapshot_bytes_before=%d after=%d pg_column_size_sum_before=%d after=%d farms_total_relation_bytes_before=%d after=%d receipts_total_relation_bytes_before=%d after=%d", before.logical, after.logical, before.physical, after.physical, before.farms, after.farms, before.receipts, after.receipts)
	}
	t.Logf("POOL wait_count=%d wait_ms=%.2f max_open=%d", after.pool.WaitCount-before.pool.WaitCount, float64(after.pool.WaitDuration-before.pool.WaitDuration)/float64(time.Millisecond), after.pool.MaxOpenConnections)
	t.Logf("WAL cluster_insert_bytes=%d (includes catchup and background writes)", wal)
	if comparative {
		if cleanStorageWriterWAL(exact, n, fresh, errors, stableCutoff) && !t.Failed() {
			t.Logf("WAL_cluster_bytes_per_verified_gameplay_receipt_row=%.2f", float64(wal)/float64(exact.verified))
		} else {
			t.Log("WAL ratio suppressed: incomplete, unstable, or unverified comparative witness")
		}
	} else if committed > 0 {
		t.Logf("WAL_cluster_bytes_per_gameplay_receipt_row=%.2f", float64(wal)/float64(committed))
	}
	if layout != "" {
		pauliRealSizes(t, ctx, db, repo, players, "after", layout)
		trace.setPhase("after-mutation")
		pauliRealMissPhase(t, q, players, tokens, attempts)
		trace.setPhase("other")
	}
	if verified != n || committed != int64(n) || errors != 0 {
		t.Errorf("incomplete writer witness: verified=%d/%d receipt_delta=%d invariants/socket errors=%d", verified, n, committed, errors)
	}
}

// Run ordinary unit tests without PostgreSQL, validating both fixture profiles
// and the actual cadence target. No fabricated clock advance or fake receipts.
func TestStorageWriterFixture(t *testing.T) {
	ctx := context.Background()
	f, err := domain.NewFarm(ctx, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	for _, large := range []bool{false, true} {
		m := &mixedMetrics{durations: map[string][]float64{}, counts: map[string]int{}}
		v, _, err := seedStorageWriterFarm(ctx, storage.Snapshot{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}, large, m, true)
		if err != nil {
			t.Fatal(err)
		}
		s, err := domain.Decode(domain.Farm{SchemaVersion: v.SchemaVersion, LastSimulatedAt: v.LastSimulatedAt, Data: v.Data})
		if err != nil {
			t.Fatal(err)
		}
		planted := 0
		for id, p := range s.Fields {
			if p.Planted {
				planted++
				if !storageWriterWheat(p) || !s.CanCultivate(r.From(id)) {
					t.Fatal("illegal synthetic crop")
				}
			}
		}
		want := 0
		if large {
			want = storageWriterCrops
		}
		if planted != want {
			t.Fatalf("planted %d want %d", planted, want)
		}
		i, err := domain.PrepareToolIntent(protocol.ToolActionRequest{RequestID: "11111111-1111-4111-8111-111111111111", ExpectedRevision: 1, Type: protocol.CommandSow, Payload: json.RawMessage(`{"row":59,"col":96,"crop_id":0}`)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = domain.LockTool(s, r.FarmTownGate().Center(), i); err != nil {
			t.Fatalf("actual target rejected: %v", err)
		}
	}
}

func TestStorageWriterWheatExact(t *testing.T) {
	if !storageWriterWheat(r.Plot{Planted: true, Crop: r.CropWheat}) ||
		storageWriterWheat(r.Plot{Planted: true, Crop: r.CropTomato}) ||
		storageWriterWheat(r.Plot{Crop: r.CropWheat}) ||
		storageWriterWheat(r.Plot{Planted: true, Bare: true, Crop: r.CropWheat}) {
		t.Fatal("exact Wheat guard")
	}
}
