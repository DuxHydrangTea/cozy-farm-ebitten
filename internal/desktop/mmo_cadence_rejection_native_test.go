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
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/seed"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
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
	testMMOCadencePostgresShell(t, false, false, false)
}
func TestMMOCadenceV3ShellPushPostgres(t *testing.T) {
	testMMOCadencePostgresShell(t, true, false, false)
}
func TestMMOCadenceV31ShellDeltaPostgres(t *testing.T) {
	testMMOCadencePostgresShell(t, true, true, false)
}
func TestMMOCadenceV31ShellStaleDeltaPostgres(t *testing.T) {
	testMMOCadencePostgresShell(t, true, true, true)
}
func testMMOCadencePostgresShell(t *testing.T, v3, delta, stale bool) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" || !v3 && os.Getenv("COZY_MMO_REJECT_TIMING") != "1" {
		t.Skip("opt-in local PostgreSQL timing")
	}
	t.Setenv("COZY_MMO_FARM_WS_V3_CLIENT", "")
	t.Setenv("COZY_MMO_FARM_WS_V3_SERVER", "")
	t.Setenv("COZY_MMO_FARM_WS_V31_CLIENT", "")
	t.Setenv("COZY_MMO_FARM_WS_V31_SERVER", "")
	if delta {
		t.Setenv("COZY_MMO_FARM_WS_V31_CLIENT", "1")
		t.Setenv("COZY_MMO_FARM_WS_V31_SERVER", "1")
	}
	if v3 {
		t.Setenv("COZY_MMO_FARM_WS_V3_CLIENT", "1")
		t.Setenv("COZY_MMO_FARM_WS_V3_SERVER", "1")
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
	if v3 {
		manifestPath = ""
	}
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
	if v3 {
		tile := r.At(59, 94)
		seedItem := r.SeedItem(r.CropWheat)
		qty := g.preview.s.BagQty(seedItem)
		base := g.loaded.Farm.Revision
		read0 := reads.Load()
		q, e := client.NewToolIntent(base, protocol.CommandSow, tile.Row, tile.Col, 0)
		if e != nil || !g.beginCadence(q) {
			t.Fatal("starter v3 ARM", e, g.notice)
		}
		g.advanceCadence(true, false) // release edge before ARM callback
		feelMovementUntil(t, "scheduled", func() bool {
			g.poll()
			g.pollFarmMovementPose()
			tr := g.cadenceTracker()
			return g.pending == nil && tr != nil && tr.Phase() == client.CadenceScheduled
		})
		if g.preview.s.Fields[tile.ID()].Planted || g.preview.s.BagQty(seedItem) != qty || g.loaded.Farm.Revision != base {
			t.Fatal("ACK mutated snapshot")
		}
		// Make ordinary STATUS polling ineligible. Only the push can cause
		// Update to issue the tracker status ticket and install a verified GET.
		g.cadence.nextPoll = time.Now().Add(10 * time.Second)
		start := time.Now()
		var staged mmoResult
		if stale {
			// Hold the actual detached validated delta result, then replace
			// the base view identity before Update polls it. No optimistic
			// install is allowed; the normal authoritative GET must run.
			caught := false
			deadline := time.Now().Add(5 * time.Second)
			for !caught && time.Now().Before(deadline) {
				if g.pending != nil {
					select {
					case result := <-g.pending.done:
						g.pending.done <- result
						if result.cadenceDelta != nil {
							staged = result
							caught = true
						}
					default:
					}
				}
				if !caught {
					g.poll()
					g.pollFarmMovementPose()
					g.advanceCadence(false, false)
					time.Sleep(time.Millisecond)
				}
			}
			if !caught {
				t.Fatal("no staged delta candidate")
			}
			if !g.validCadenceDeltaInstall(staged) {
				t.Fatal("unaltered staged result did not pass scope guard")
			}
			// A detached result cannot cross the Update-owned authority seam.
			// Each negative case mutates only the corresponding witness, then
			// restores the exact live state before the actual fallback below.
			for name, mutate := range map[string]func(*mmoCadenceDeltaScope){
				"content digest":   func(s *mmoCadenceDeltaScope) { s.contentDigest += "other" },
				"owner account":    func(s *mmoCadenceDeltaScope) { s.owner.account += "other" },
				"owner farm":       func(s *mmoCadenceDeltaScope) { s.owner.farm += "other" },
				"session epoch":    func(s *mmoCadenceDeltaScope) { s.epoch++ },
				"access":           func(s *mmoCadenceDeltaScope) { s.access += "other" },
				"socket":           func(s *mmoCadenceDeltaScope) { s.socket = nil },
				"lease generation": func(s *mmoCadenceDeltaScope) { s.lease.Generation++ },
				"intent":           func(s *mmoCadenceDeltaScope) { s.requestID += "other" },
				"result revision":  func(s *mmoCadenceDeltaScope) { s.revision++ },
				"base revision":    func(s *mmoCadenceDeltaScope) { s.baseRevision++ },
				"base state":       func(s *mmoCadenceDeltaScope) { s.baseState = nil },
				"base raw":         func(s *mmoCadenceDeltaScope) { s.baseRaw = bytes.Clone(s.baseRaw) },
			} {
				clone := staged
				scope := *staged.cadenceDelta
				clone.cadenceDelta = &scope
				mutate(&scope)
				if g.validCadenceDeltaInstall(clone) {
					t.Fatalf("staged delta crossed changed %s", name)
				}
			}
			owner := g.commandOwner()
			oldAck, ackOK := g.acknowledgedFloor[owner]
			if g.acknowledgedFloor == nil {
				g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
			}
			g.acknowledgedFloor[owner] = staged.cadenceDelta.revision + 1
			if g.validCadenceDeltaInstall(staged) {
				t.Fatal("stale acknowledged floor")
			}
			if ackOK {
				g.acknowledgedFloor[owner] = oldAck
			} else {
				delete(g.acknowledgedFloor, owner)
			}
			oldSeen, seenOK := g.observedFloor[owner]
			g.observedFloor[owner] = staged.cadenceDelta.revision + 1
			if g.validCadenceDeltaInstall(staged) {
				t.Fatal("stale observed floor")
			}
			if seenOK {
				g.observedFloor[owner] = oldSeen
			} else {
				delete(g.observedFloor, owner)
			}
			oldPose := g.movement.pose
			oldHas := g.movement.hasPose
			g.movement.pose.Revision = staged.cadenceDelta.revision + 1
			g.movement.hasPose = true
			if g.validCadenceDeltaInstall(staged) {
				t.Fatal("stale pose floor")
			}
			g.movement.pose = oldPose
			g.movement.hasPose = oldHas
			if !g.validCadenceDeltaInstall(staged) {
				t.Fatal("scope did not restore")
			}
			t.Log("real staged delta: 12 changed scope fields, acknowledged/observed/pose floor all reject")
			g.loaded.Farm.Snapshot = bytes.Clone(g.loaded.Farm.Snapshot)
			g.poll()
			if g.loaded.Farm.Revision != base || g.preview.s.Fields[tile.ID()].Planted || g.pending == nil {
				t.Fatal("stale candidate was installed instead of full GET")
			}
		}
		feelMovementUntil(t, "v3 committed push", func() bool {
			g.poll()
			g.pollFarmMovementPose()
			g.advanceCadence(false, false)
			return !g.cadencePending() && g.pending == nil
		})
		wantGET := int32(1)
		if delta && !stale {
			wantGET = 0
		}
		if time.Since(start) > 3*time.Second || g.loaded.Farm.Revision != base+1 || !g.preview.s.Fields[tile.ID()].Planted || g.preview.s.BagQty(seedItem) != qty-1 || arms.Load() != 0 || statuses.Load() != 0 || releases.Load() != 0 || cancels.Load() != 0 || reads.Load()-read0 != wantGET {
			t.Fatal("push did not resolve through expected GET count and zero HTTP action calls", g.notice, reads.Load()-read0, arms.Load(), statuses.Load())
		}
		if stale && g.validCadenceDeltaInstall(staged) {
			t.Fatal("late/duplicate staged delta accepted after authoritative GET")
		}
		if g.cadence.feel.impact.witness.id != q.RequestID {
			t.Fatal("no exact committed FX witness")
		}
		var receipts int
		if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", a.FarmID, q.RequestID).Scan(&receipts); e != nil || receipts != 1 {
			t.Fatal("receipt count", receipts, e)
		}
		if delta {
			reference, e := api.Farm(ctx, a.AccessToken)
			if e != nil {
				t.Fatal(e)
			}
			got, _, ge := farmdelta.Canonical(g.loaded.Farm.Snapshot)
			want, _, we := farmdelta.Canonical(reference.Snapshot)
			if ge != nil || we != nil || !bytes.Equal(got, want) {
				t.Fatal("desktop delta differs from actual projected full GET", ge, we)
			}
		}
		t.Logf("scripted actual desktop shell + real local PG/TCP/WS: push settled %s with timer suppressed, 0 HTTP action calls, %d GET, exactly one receipt, seed/plant/FX correct", time.Since(start), wantGET)
		return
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
