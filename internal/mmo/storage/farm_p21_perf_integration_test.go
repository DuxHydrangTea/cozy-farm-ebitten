package storage

// Reproducible storage-only A/B on a synthetic large JSON payload. This is
// not a domain-valid playable farm or a native FPS test. The pgx dial wrapper
// measures actual PostgreSQL socket bytes (including rows and protocol
// overhead), not estimates from raw JSON length. Optional opt-in to avoid
// running the timed benchmark on shared CI.
import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type p21WireCounters struct {
	in, out, queries, selectRows, snapshotSelects atomic.Int64
}

type p21WireConn struct {
	net.Conn
	c *p21WireCounters
}

func (c p21WireConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.c.in.Add(int64(n))
	return n, err
}
func (c p21WireConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.c.out.Add(int64(n))
	return n, err
}
func (c *p21WireCounters) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	c.queries.Add(1)
	q := strings.ToLower(d.SQL)
	if strings.HasPrefix(q, "select ") && strings.Contains(q, " from farms ") && strings.Contains(q, "snapshot") {
		c.snapshotSelects.Add(1)
	}
	return ctx
}
func (c *p21WireCounters) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.CommandTag.Select() {
		c.selectRows.Add(d.CommandTag.RowsAffected())
	}
}
func (c *p21WireCounters) reset() {
	c.in.Store(0)
	c.out.Store(0)
	c.queries.Store(0)
	c.selectRows.Store(0)
	c.snapshotSelects.Store(0)
}

func p21SyntheticLargeJSON() []byte {
	var b bytes.Buffer
	rng := rand.New(rand.NewPCG(5624, 1185))
	b.WriteString(`{"version":12,"fields":[`)
	for i := 0; i < 5624; i++ {
		if i != 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"x":%d,"y":%d,"crop":%d,"stage":%d,"moisture":%d,"planted_min":%d,"growth_us":%d}`, i%128, i/128, rng.IntN(28), rng.IntN(4), rng.IntN(101), rng.Int64N(100000), rng.Int64N(1000000000))
	}
	b.WriteString(`],"objects":[`)
	for i := 0; i < 1185; i++ {
		if i != 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":%d,"kind":%d,"x":%d,"y":%d,"w":%d,"h":%d,"variant":%d,"orientation":%d,"stamp":%d,"tag":"qa-synthetic-%04d"}`, i+1, rng.IntN(70), i%128, 60+i/128, 1+rng.IntN(3), 1+rng.IntN(3), rng.IntN(30), rng.IntN(4), rng.Uint64(), i)
	}
	b.WriteString(`]}`)
	return b.Bytes()
}

type p21PerfFixture struct {
	observer   *sql.DB
	ctx        context.Context
	p          *Postgres
	c          *p21WireCounters
	raw        []byte
	at         time.Time
	policy     CooldownPolicy
	replayHash [32]byte
	reply      []byte
}

func p21PerfSetup(t *testing.T) p21PerfFixture {
	t.Helper()
	if os.Getenv("COZYFARM_MMO_STORAGE_P21_BENCH") != "1" {
		t.Skip("opt in P2.1 timed PG A/B")
	}
	ctx, db, cfg := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	raw := p21SyntheticLargeJSON()
	at := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "qa_p21_perf", at), integrationSnapshot(integrationOwner, integrationFarm, at, raw)); err != nil {
		t.Fatal(err)
	}
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOtherOwner, "qa_p21_perf_other", at), integrationSnapshot(integrationOtherOwner, integrationOtherFarm, at, raw)); err != nil {
		t.Fatal(err)
	}
	var encoded, stored, toast int64
	if err := db.QueryRowContext(ctx, "SELECT octet_length(snapshot),pg_column_size(snapshot) FROM farms WHERE farm_id=$1", integrationFarm).Scan(&encoded, &stored); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT pg_relation_size(reltoastrelid) FROM pg_class WHERE oid='farms'::regclass").Scan(&toast); err != nil {
		t.Fatal(err)
	}
	if encoded != int64(len(raw)) || toast <= 0 {
		t.Fatalf("fixture not TOAST backed: logical=%d stored=%d toast=%d", encoded, stored, toast)
	}
	t.Logf("synthetic fields=5624 objects=1185 raw_bytes=%d pg_column_size=%d farm_toast_relation_bytes=%d", encoded, stored, toast)
	policy := CooldownPolicy{Now: func() time.Time { return at.Add(time.Second) }, Recovery: 300 * time.Millisecond}
	hash := integrationHash("p21 perf replay")
	reply := []byte("{\n \"status\":\"harvested\",\"goods\":100\n}\n")
	if _, err := p.ApplyWithCooldown(ctx, integrationOwner, integrationFarm, "replay", 0, hash, policy, func(s Snapshot) (Snapshot, []byte, error) { return s, reply, nil }); err != nil {
		t.Fatal(err)
	}
	cfg = cfg.Copy()
	counts := &p21WireCounters{}
	originalDial := cfg.DialFunc
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var conn net.Conn
		var err error
		if originalDial != nil {
			conn, err = originalDial(ctx, network, addr)
		} else {
			conn, err = (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		if err != nil {
			return nil, err
		}
		return p21WireConn{Conn: conn, c: counts}, nil
	}
	cfg.Tracer = counts
	measured := stdlib.OpenDB(*cfg)
	measured.SetMaxOpenConns(1)
	measured.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = measured.Close() })
	if err := measured.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	counts.reset()
	return p21PerfFixture{observer: db, ctx: ctx, p: New(measured), c: counts, raw: raw, at: at, policy: policy, replayHash: hash, reply: reply}
}

// Flush this backend's PostgreSQL statistics, then inspect the isolated
// relation's TOAST block counters via a separate uninstrumented connection.
// Force-flush queries are outside wire/time samples.
func p21ToastBlocks(t *testing.T, f p21PerfFixture) int64 {
	t.Helper()
	if _, err := f.p.db.ExecContext(f.ctx, "SELECT pg_stat_force_next_flush()"); err != nil {
		t.Fatal(err)
	}
	var blocks int64
	if err := f.observer.QueryRowContext(f.ctx, "SELECT COALESCE(toast_blks_hit,0)+COALESCE(toast_blks_read,0) FROM pg_statio_user_tables WHERE relid='farms'::regclass").Scan(&blocks); err != nil {
		t.Fatal(err)
	}
	return blocks
}

func p21PerfRun(t *testing.T, f p21PerfFixture, name string, n int, run func(int), expectedSnapshotSelects int64) {
	t.Helper()
	// Warm both statement cache and connection before timing.
	run(-1)
	toastBefore := p21ToastBlocks(t, f)
	f.c.reset()
	durations := make([]time.Duration, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		run(i)
		durations[i] = time.Since(start)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	t.Logf("P21 %s n=%d median=%s p95=%s query/op=%.2f select_rows/op=%.2f snapshot_selects/op=%.2f read_wire_bytes/op=%.1f write_wire_bytes/op=%.1f",
		name, n, durations[n/2], durations[(n*95-1)/100], float64(f.c.queries.Load())/float64(n), float64(f.c.selectRows.Load())/float64(n), float64(f.c.snapshotSelects.Load())/float64(n), float64(f.c.in.Load())/float64(n), float64(f.c.out.Load())/float64(n))
	readWire := f.c.in.Load()
	toastAfter := p21ToastBlocks(t, f)
	t.Logf("P21 %s farm toast block hits+reads/op=%.2f", name, float64(toastAfter-toastBefore)/float64(n))
	if os.Getenv("COZYFARM_MMO_P21_EXPECT_FAST") == "1" && expectedSnapshotSelects == 0 && toastAfter != toastBefore {
		t.Fatalf("%s touched farm TOAST: %d blocks", name, toastAfter-toastBefore)
	}
	if expectedSnapshotSelects >= 0 && f.c.snapshotSelects.Load() != expectedSnapshotSelects*int64(n) {
		t.Fatalf("%s snapshot selects=%d expected %d", name, f.c.snapshotSelects.Load(), expectedSnapshotSelects*int64(n))
	}
	if os.Getenv("COZYFARM_MMO_P21_EXPECT_FAST") == "1" && expectedSnapshotSelects == 0 && readWire >= int64(n)*1024 {
		t.Fatalf("%s metadata/receipt unexpectedly transferred >=1KiB/op", name)
	}
}

func TestPostgresIntegrationP21WireAB(t *testing.T) {
	f := p21PerfSetup(t)
	p := f.p
	never := func(Snapshot) (Snapshot, []byte, error) {
		t.Error("rejected/replay command invoked mutator")
		return Snapshot{}, nil, ErrInvalid
	}
	const n = 100
	expectSkip := int64(-1)
	if os.Getenv("COZYFARM_MMO_P21_EXPECT_FAST") == "1" {
		expectSkip = 0
	}
	p21PerfRun(t, f, "replay", n, func(_ int) {
		r, err := p.ApplyWithCooldown(f.ctx, integrationOwner, integrationFarm, "replay", 0, f.replayHash, f.policy, never)
		if err != nil || !r.Replayed || !bytes.Equal(r.Response, f.reply) {
			t.Fatal("replay", r, err)
		}
	}, expectSkip)
	for _, scenario := range []struct {
		name, owner, req string
		rev              int64
		hash             [32]byte
		want             error
	}{
		{"foreign", integrationOtherOwner, "replay", 0, f.replayHash, ErrForbidden},
		{"hash_conflict", integrationOwner, "replay", 0, integrationHash("bad"), ErrRequestConflict},
		{"base_conflict", integrationOwner, "replay", 1, f.replayHash, ErrRequestConflict},
		{"stale", integrationOwner, "new", 0, f.replayHash, ErrStaleRevision},
		{"cooldown", integrationOwner, "new", 1, f.replayHash, ErrActionCooldown},
	} {
		p21PerfRun(t, f, scenario.name, n, func(_ int) {
			_, err := p.ApplyWithCooldown(f.ctx, scenario.owner, integrationFarm, scenario.req, scenario.rev, scenario.hash, f.policy, never)
			if !errors.Is(err, scenario.want) {
				t.Fatal("wrong rejection", scenario.name, err)
			}
		}, expectSkip)
	}
	sentinel := errors.New("no writes")
	p21PerfRun(t, f, "legacy_probe_noop", n, func(_ int) {
		_, err := p.Apply(f.ctx, integrationOwner, integrationFarm, "probe", 1, f.replayHash, func(s Snapshot) (Snapshot, []byte, error) {
			if !bytes.Equal(s.Data, f.raw) {
				t.Fatal("unexpected snapshot")
			}
			return Snapshot{}, nil, sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatal(err)
		}
	}, 1)
	// A real mutation must still read/validate the whole snapshot and write it
	// atomically with the receipt. Same bytes here intentionally isolate DB
	// cost from unrelated domain work.
	rev := int64(1)
	p21PerfRun(t, f, "new_mutate", 30, func(i int) {
		r, err := p.Apply(f.ctx, integrationOwner, integrationFarm, fmt.Sprintf("write-%d", i), rev, f.replayHash, func(s Snapshot) (Snapshot, []byte, error) {
			if !bytes.Equal(s.Data, f.raw) {
				t.Fatal("snapshot mismatch")
			}
			return s, f.reply, nil
		})
		if err != nil || r.Replayed || r.Revision != rev+1 || !bytes.Equal(r.Response, f.reply) {
			t.Fatal("write", r, err)
		}
		rev++
	}, 1)
}
