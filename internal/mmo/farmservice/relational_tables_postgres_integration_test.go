package farmservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type rel3WireTracer struct {
	bytesIn, bytesOut     atomic.Int64
	tileWrites, objWrites atomic.Int64
	snapshotUpdates       atomic.Int64
	tileReads, objReads   atomic.Int64
}

type rel3CountConn struct {
	net.Conn
	t *rel3WireTracer
}

func (c rel3CountConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.t.bytesIn.Add(int64(n))
	return n, err
}

func (c rel3CountConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.t.bytesOut.Add(int64(n))
	return n, err
}

func (t *rel3WireTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q := strings.ToLower(strings.TrimSpace(d.SQL))
	switch {
	case strings.Contains(q, "insert into farm_tiles") || strings.Contains(q, "delete from farm_tiles"):
		t.tileWrites.Add(1)
	case strings.Contains(q, "insert into farm_objects") || strings.Contains(q, "delete from farm_objects"):
		t.objWrites.Add(1)
	case strings.HasPrefix(q, "update farms") && strings.Contains(q, "snapshot ="):
		t.snapshotUpdates.Add(1)
	case strings.HasPrefix(q, "select ") && strings.Contains(q, "from farm_tiles"):
		t.tileReads.Add(1)
	case strings.HasPrefix(q, "select ") && strings.Contains(q, "from farm_objects"):
		t.objReads.Add(1)
	}
	return ctx
}

func (*rel3WireTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (t *rel3WireTracer) reset() {
	t.bytesIn.Store(0)
	t.bytesOut.Store(0)
	t.tileWrites.Store(0)
	t.objWrites.Store(0)
	t.snapshotUpdates.Store(0)
	t.tileReads.Store(0)
	t.objReads.Store(0)
}

func openIsolatedRelationalPG(t *testing.T) (context.Context, *sql.DB, *storage.Postgres, *rel3WireTracer) {
	t.Helper()
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to disposable local PostgreSQL")
	}
	cfg, err := parseDisposablePGConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_rel3_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_, _ = admin.ExecContext(clean, "DROP SCHEMA "+quoted+" CASCADE")
	})

	tracer := &rel3WireTracer{}
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	origDial := cfg.DialFunc
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var c net.Conn
		var err error
		if origDial != nil {
			c, err = origDial(ctx, network, addr)
		} else {
			c, err = (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		if err != nil {
			return nil, err
		}
		return rel3CountConn{Conn: c, t: tracer}, nil
	}
	cfg.Tracer = tracer
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	t.Cleanup(func() { _ = db.Close() })

	var active string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active); err != nil || active != schema {
		t.Fatalf("wrong schema scope: %q %v", active, err)
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal("Migrate:", err)
	}
	return ctx, db, repo, tracer
}

func buildDensePlayableV12Snapshot(t *testing.T, at time.Time) ([]byte, int, int) {
	t.Helper()
	s := r.New()
	a, err := s.StageRealtimeMigration(at.UTC(), realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	st, err := b.StageUnitEconomyMigration()
	if err != nil {
		t.Fatal(err)
	}
	// Populate >5,000 cultivable ripe plots across the farm without blocking routes.
	addedPlots := 0
	for row := 4; row < r.Rows-4 && len(st.Fields) < 5600; row++ {
		for col := 4; col < r.Cols-4 && len(st.Fields) < 5600; col++ {
			cell := r.At(row, col)
			if _, exists := st.Fields[cell.ID()]; exists {
				continue
			}
			if !st.CanCultivate(cell) {
				continue
			}
			st.Fields[cell.ID()] = r.Plot{
				Planted: true,
				Crop:    r.CropWheat,
				Growth:  1.0,
				Moist:   40,
			}
			addedPlots++
		}
	}
	// Ensure starter plot (59,94) near starter player (59,93) is ripe and ready to harvest.
	st.Fields[r.At(59, 94).ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1.0, Moist: 80}
	if err = st.ValidateLoaded(); err != nil {
		t.Fatalf("dense playable fixture invalid (plots=%d, objects=%d): %v", len(st.Fields), len(st.Objects), err)
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return raw, len(st.Fields), len(st.Objects)
}

func TestPostgresRelationalThreeTablesLegacyMigrationAndDirtyWrite(t *testing.T) {
	ctx, db, repo, tracer := openIsolatedRelationalPG(t)
	clock := realtime.NewFakeClock(start)

	denseRaw, wantTiles, wantObjects := buildDensePlayableV12Snapshot(t, start)
	t.Logf("dense playable V12 fixture: bytes=%d tiles=%d objects=%d", len(denseRaw), wantTiles, wantObjects)

	// Insert intentionally as legacy storage_format = 0 (simulating an existing pre-004 farm like cozyfarm_mmo_dev).
	acc := storage.Account{ID: owner, Username: "dense_farmer", UsernameNorm: "dense_farmer", PasswordHash: "opaque-hash", CreatedAt: start}
	if _, err := db.ExecContext(ctx, `
INSERT INTO accounts (account_id, username, username_norm, password_hash, created_at)
VALUES ($1, $2, $3, $4, $5)`, acc.ID, acc.Username, acc.UsernameNorm, acc.PasswordHash, start); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO farms (farm_id, owner_id, schema_version, revision, last_simulated_at, snapshot, storage_format)
VALUES ($1, $2, 12, 30, $3, $4, 0)`, farmID, owner, start, denseRaw); err != nil {
		t.Fatal(err)
	}

	// Run MigrateLegacyFarms and verify conversion into farms + farm_tiles + farm_objects.
	migrated, err := repo.MigrateLegacyFarms(ctx)
	if err != nil || migrated != 1 {
		t.Fatalf("MigrateLegacyFarms: migrated=%d err=%v", migrated, err)
	}

	var format, coreBytes, tileCount, objCount int
	var rev int64
	if err = db.QueryRowContext(ctx, `SELECT storage_format, revision, octet_length(snapshot) FROM farms WHERE farm_id = $1`, farmID).Scan(&format, &rev, &coreBytes); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM farm_tiles WHERE farm_id = $1`, farmID).Scan(&tileCount); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM farm_objects WHERE farm_id = $1`, farmID).Scan(&objCount); err != nil {
		t.Fatal(err)
	}
	t.Logf("after relational migration: format=%d rev=%d core_snapshot_bytes=%d (down from %d) farm_tiles=%d farm_objects=%d",
		format, rev, coreBytes, len(denseRaw), tileCount, objCount)
	if format != 1 || rev != 30 || tileCount != wantTiles || objCount != wantObjects || coreBytes >= len(denseRaw)/10 {
		t.Fatalf("unexpected migrated table state: format=%d rev=%d coreBytes=%d tiles=%d/%d objects=%d/%d",
			format, rev, coreBytes, tileCount, wantTiles, objCount, wantObjects)
	}

	// Reconstructed GetFarm must match original dense snapshot byte-for-byte!
	reloaded, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil {
		t.Fatal("GetFarm after relational migration:", err)
	}
	if reloaded.Revision != 30 || !bytes.Equal(reloaded.Data, denseRaw) {
		t.Fatalf("reconstructed JSON differs from original dense snapshot: got=%d want=%d", len(reloaded.Data), len(denseRaw))
	}

	// Boot cadence-enabled service and measure live movement checkpoint, water, and harvest!
	svc, err := NewWithCadence(repo, clock, CadenceOptions{
		MonotonicNow: clock.Now,
		ImpactGate:   func(_ context.Context, _, _, _ string, run func() error) error { return run() },
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, pose := openTest(t, svc, owner, farmID, "rel3-live-session")
	if pose.Revision != 30 {
		t.Fatalf("expected revision 30, got %d", pose.Revision)
	}

	// 1. Movement checkpoint: must update ONLY farms scalars (0 tile writes, 0 object writes, 0 snapshot updates, 0 child reads!).
	_ = move(t, svc, lease, 1, protocol.DirectionDown, 1)
	_ = move(t, svc, lease, 2, protocol.DirectionStop, 1)
	for i := 0; i < MovementCheckpointTicks; i++ {
		if i%100 == 0 {
			_ = svc.TouchMovement(lease)
		}
		svc.TickMovement()
	}
	tracer.reset()
	nCkpt, err := svc.CheckpointMovement(ctx)
	if err != nil || nCkpt != 1 {
		t.Fatalf("CheckpointMovement: n=%d err=%v", nCkpt, err)
	}
	ckptWire := tracer.bytesIn.Load() + tracer.bytesOut.Load()
	t.Logf("28s pose checkpoint on %d-tile farm: pg_wire_bytes=%d tileWrites=%d objWrites=%d snapshotUpdates=%d tileReads=%d objReads=%d",
		wantTiles, ckptWire, tracer.tileWrites.Load(), tracer.objWrites.Load(), tracer.snapshotUpdates.Load(), tracer.tileReads.Load(), tracer.objReads.Load())
	if tracer.tileWrites.Load() != 0 || tracer.objWrites.Load() != 0 || tracer.snapshotUpdates.Load() != 0 ||
		tracer.tileReads.Load() != 0 || tracer.objReads.Load() != 0 || ckptWire > 8192 {
		t.Fatalf("checkpoint performed unnecessary heavy I/O: wire=%d", ckptWire)
	}

	// 2. Single-tile Water cadence action: 1 tile upsert, 0 object writes, 0 core snapshot updates, 0 child table reads!
	waterReq := toolReq(9101, 31, "water", `{"row":59,"col":94}`)
	plotBefore, err := readSinglePlotSQL(ctx, db, farmID, r.At(59, 94).ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE farm_tiles SET moist = 25 WHERE farm_id = $1 AND cell_id = $2`, farmID, r.At(59, 94).ID()); err != nil {
		t.Fatal(err)
	}
	// Reopen movement so actor view observes the 25 moisture test setup.
	lease, pose = openTest(t, svc, owner, farmID, "rel3-live-session-2")
	waterReq = toolReq(9101, pose.Revision, "water", `{"row":59,"col":94}`)
	tracer.reset()
	t0 := time.Now()
	armTest(t, svc, lease, waterReq)
	releaseTest(t, svc, lease, waterReq)
	intentW, _ := domain.PrepareToolIntent(waterReq)
	clock.Advance(intentW.ImpactDelay())
	done := svc.RunDueActions(ctx, 1)
	waterElapsed := time.Since(t0)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
		t.Fatalf("water impact failed: %+v", done)
	}
	waterWire := tracer.bytesIn.Load() + tracer.bytesOut.Load()
	t.Logf("single-tile WATER on %d-tile farm: latency=%s pg_wire_bytes=%d tileWrites=%d objWrites=%d snapshotUpdates=%d tileReads=%d objReads=%d (beforeMoist=%.0f)",
		wantTiles, waterElapsed, waterWire, tracer.tileWrites.Load(), tracer.objWrites.Load(), tracer.snapshotUpdates.Load(), tracer.tileReads.Load(), tracer.objReads.Load(), plotBefore)
	if tracer.tileWrites.Load() != 1 || tracer.objWrites.Load() != 0 || tracer.snapshotUpdates.Load() != 0 ||
		tracer.tileReads.Load() != 0 || tracer.objReads.Load() != 0 || waterWire > 12288 {
		t.Fatalf("water impact performed unnecessary I/O: wire=%d snapUpdates=%d", waterWire, tracer.snapshotUpdates.Load())
	}
	moistAfter, err := readSinglePlotSQL(ctx, db, farmID, r.At(59, 94).ID())
	if err != nil || moistAfter != 100 {
		t.Fatalf("expected farm_tiles moist=100 in SQL, got %.1f err=%v", moistAfter, err)
	}

	// 3. Single-tile Harvest cadence action: 1 tile upsert, 0 object writes, ~2-4 KB core update (down from >630 KB!).
	clock.Advance(time.Second)
	harvestReq := toolReq(9102, done[0].Receipt.Revision, "harvest", `{"row":59,"col":94}`)
	tracer.reset()
	t1 := time.Now()
	armTest(t, svc, lease, harvestReq)
	releaseTest(t, svc, lease, harvestReq)
	intentH, _ := domain.PrepareToolIntent(harvestReq)
	clock.Advance(intentH.ImpactDelay())
	done = svc.RunDueActions(ctx, 1)
	harvestElapsed := time.Since(t1)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
		t.Fatalf("harvest impact failed: %+v", done)
	}
	harvestWire := tracer.bytesIn.Load() + tracer.bytesOut.Load()
	t.Logf("single-tile HARVEST on %d-tile (~%d KB) farm: latency=%s pg_wire_bytes=%d (vs >1.2 MB legacy!) tileWrites=%d objWrites=%d tileReads=%d objReads=%d",
		wantTiles, len(denseRaw)/1024, harvestElapsed, harvestWire, tracer.tileWrites.Load(), tracer.objWrites.Load(), tracer.tileReads.Load(), tracer.objReads.Load())
	if tracer.tileWrites.Load() != 1 || tracer.objWrites.Load() != 0 ||
		tracer.tileReads.Load() != 0 || tracer.objReads.Load() != 0 || harvestWire > 32768 {
		t.Fatalf("harvest impact exceeded relational wire budget: wire=%d", harvestWire)
	}

	// Cold reload from a brand new service instance must validate and see harvested wheat + updated XP!
	svcCold, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	coldRead, err := svcCold.Read(ctx, owner, farmID)
	if err != nil {
		t.Fatal("cold Read:", err)
	}
	coldState, err := domain.Decode(fromSnapshot(coldRead.Snapshot))
	if err != nil {
		t.Fatal("cold Decode:", err)
	}
	if coldState.Fields[r.At(59, 94).ID()].Planted || coldState.TotalXP <= 0 || len(coldState.Fields) != wantTiles {
		t.Fatalf("cold state mismatch: planted=%v xp=%d fields=%d", coldState.Fields[r.At(59, 94).ID()].Planted, coldState.TotalXP, len(coldState.Fields))
	}
}

func readSinglePlotSQL(ctx context.Context, db *sql.DB, fID string, cellID int) (float64, error) {
	var moist float64
	err := db.QueryRowContext(ctx, `SELECT moist FROM farm_tiles WHERE farm_id = $1 AND cell_id = $2`, fID, cellID).Scan(&moist)
	return moist, err
}
