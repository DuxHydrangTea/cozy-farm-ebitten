//go:build !js

package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/seed"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Test-only compatibility proxy strips the additive proof to exercise the
// unchanged ambiguous old-server path. Never alters the status/body.
type cadenceRejectStripWriter struct{ http.ResponseWriter }

func (w cadenceRejectStripWriter) WriteHeader(code int) {
	w.Header().Del(protocol.FarmArmRejectedHeader)
	w.ResponseWriter.WriteHeader(code)
}

// Full desktop shell (scripted Update/poll, no GPU) with actual authenticated
// TCP/WS + PostgreSQL. Requires an isolated schema on a disposable local DB.
// Optional authorized seed manifest compares identical large farm snapshots.
func TestMMOCadenceDefinitiveRejectPostgresTiming(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" || os.Getenv("COZY_MMO_REJECT_TIMING") != "1" {
		t.Skip("opt-in local PostgreSQL timing")
	}
	cfg, err := pgx.ParseConfig(dsn)
	local := func(s string) bool { ip := net.ParseIP(s); return ip != nil && ip.IsLoopback() }
	if err != nil || !local(cfg.Host) || !strings.HasSuffix(cfg.Database, "_test") {
		t.Fatal("refuse non-local/non-test DB")
	}
	for _, f := range cfg.Fallbacks {
		if f == nil || !local(f.Host) {
			t.Fatal("refuse non-local fallback")
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), 120*time.Second)
	defer stop()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [8]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "mai_arm_reject_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error("cleanup owned schema", err)
		}
	}()
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(8)
	var active string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active); err != nil || active != schema {
		t.Fatal("refuse outside isolated schema")
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	old := rc.Active()
	reg, err := rc.LoadDir("../../content/river")
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(reg); err != nil {
		t.Fatal(err)
	}
	defer rc.Activate(old)
	epoch := time.Date(2026, 12, 30, 1, 0, 11, 0, time.UTC)
	username := "mai_cadence_reject"
	pw, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := os.Getenv("COZY_MMO_REJECT_FIXTURE")
	if manifestPath != "" {
		m, err := seed.LoadManifest(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		m.Username = username
		m.ImportID = "mai-cadence-reject-witness"
		m.FarmName = "QA rejection"
		plan, err := seed.Prepare(ctx, m, epoch)
		if err != nil {
			t.Fatal(err)
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = plan.Import(ctx, repo, t.TempDir(), hash, epoch); err != nil {
			t.Fatal(err)
		}
		t.Logf("authorized fixture: %d fields, %d objects", plan.Stats.Fields, plan.Stats.Objects)
	}
	h, err := server.NewCadenceTownHTTP(ctx, repo, realtime.NewFakeClock(epoch), auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if err != nil {
		t.Fatal(err)
	}
	var strip atomic.Bool
	var arms, statuses, cancels, reads, releases atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case protocol.RouteFarmActionArm:
			arms.Add(1)
			if strip.Load() {
				w = cadenceRejectStripWriter{w}
			}
		case protocol.RouteFarmActionStatus:
			statuses.Add(1)
		case protocol.RouteFarmActionCancel:
			cancels.Add(1)
		case protocol.RouteFarmActionRelease:
			releases.Add(1)
		case protocol.RouteFarm:
			reads.Add(1)
		}
		h.ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	defer h.Close()
	api, err := client.New(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	var a client.Auth
	if manifestPath != "" {
		a, err = api.Login(ctx, username, pw)
	} else {
		a, err = api.Register(ctx, username, pw)
	}
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadMMO(ctx, api, a)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	g := &mmoShell{api: api, auth: a, ui: &Game{riverMetrics: &riverTextMetrics{}}, movement: mmoMovementUI{enabled: true}, farmPredictionEnabled: true}
	g.cachedPreview = &riverGame{s: loaded.state, ui: g.ui}
	if !g.installMMOSnapshot(loaded.loaded, loaded.state) {
		t.Fatal(g.notice)
	}
	defer func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement() }()
	g.openFarmMovement()
	feelMovementUntil(t, "ready", func() bool {
		feelMovementFrame(g, protocol.DirectionStop)
		st := g.movement.prediction.core.Status()
		return g.farmMovementReady() && st.ServerTick > 0 && !st.NeedsNeutral && !st.NeedsFresh
	})
	before, err := repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if err != nil {
		t.Fatal(err)
	}
	// Invalid but syntactically valid tool target; bypass separate UX
	// precheck intentionally and measure only the server rejection lane.
	run := func(forceOld bool) time.Duration {
		t.Helper()
		strip.Store(forceOld)
		q, err := client.NewToolIntent(g.loaded.Farm.Revision, protocol.CommandHarvest, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if !g.beginCadence(q) || !g.cadencePending() {
			t.Fatal("ARM did not start", g.notice)
		}
		g.advanceCadence(true, false) // physical release before ARM callback
		for time.Since(start) < 5*time.Second {
			g.poll()
			if !g.cadencePending() && g.pending == nil {
				if g.commands.busy || g.cadence.busy || g.cadenceVisualActive() {
					t.Fatal("terminal reject still locks presentation")
				}
				return time.Since(start)
			}
			g.pollFarmMovementPose()
			g.advanceCadence(false, false)
			time.Sleep(time.Millisecond)
		}
		t.Fatal("timed out", g.notice, g.cadenceTracker().Phase())
		return 0
	}
	arm0, st0, ca0, read0 := arms.Load(), statuses.Load(), cancels.Load(), reads.Load()
	oldTime := run(true)
	if arms.Load()-arm0 != 1 || statuses.Load()-st0 != 1 || cancels.Load()-ca0 != 1 || reads.Load()-read0 < 1 {
		t.Fatal("old path did not reconcile", arms.Load()-arm0, statuses.Load()-st0, cancels.Load()-ca0, reads.Load()-read0)
	}
	arm0, st0, ca0, read0 = arms.Load(), statuses.Load(), cancels.Load(), reads.Load()
	times := make([]time.Duration, 0, 300)
	for i := 0; i < 300; i++ {
		begin := time.Now()
		times = append(times, run(false))
		// Honor actual per-account 8/sec rate (do not disable limiter).
		if left := 135*time.Millisecond - time.Since(begin); left > 0 {
			time.Sleep(left)
		}
	}
	if arms.Load()-arm0 != 300 || statuses.Load() != st0 || cancels.Load() != ca0 || reads.Load() != read0 || releases.Load() != 0 {
		t.Fatal("reject issued follow-up traffic", arms.Load()-arm0, statuses.Load()-st0, cancels.Load()-ca0, reads.Load()-read0, releases.Load())
	}
	after, err := repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if err != nil || after.Revision != before.Revision || !bytes.Equal(after.Data, before.Data) {
		t.Fatal("reject mutated durable state")
	}
	var receipts int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", a.FarmID).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("reject minted receipt", receipts)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("unproved old-server path: %v, 1 ARM + 1 status + 1 cancel + GET; proved: n=300 p50=%v p95=%v max=%v, only 300 ARM, zero status/cancel/GET; snapshot %d bytes unchanged, same live generation", oldTime, times[150], times[284], times[299], len(before.Data))
}
