package client

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Actual loopback WebSocket and HTTP against the combined edge and disposable
// PostgreSQL. No local/offline save or imported QA account participates.
func TestPostgresFarmClientMovement(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("local disposable database required")
	}
	cfg, e := pgx.ParseConfig(dsn)
	local := func(s string) bool { ip := net.ParseIP(s); return ip != nil && ip.IsLoopback() }
	if e != nil || !local(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		t.Fatal("unsafe DB")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !local(fb.Host) {
			t.Fatal("unsafe fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [8]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	schema := "cozyfarm_farmclient_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, e = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); e != nil {
		t.Fatal("create schema")
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("schema cleanup")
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
	var current string
	if e = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&current); e != nil || current != schema {
		t.Fatal("not owned schema")
	}
	repo := storage.New(db)
	if e = repo.Migrate(ctx); e != nil {
		t.Fatal("migration", e)
	}
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	base, e := server.NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
	if e != nil {
		t.Fatal(e)
	}
	h, e := server.NewFarmTownHTTP(ctx, base, town.NewService(town.RiverNavigator{}))
	if e != nil {
		t.Fatal(e)
	}
	httpServer := httptest.NewServer(h)
	defer httpServer.Close()
	defer h.Close()
	api, e := New(httpServer.URL)
	if e != nil {
		t.Fatal(e)
	}
	pw, e := auth.GenerateToken()
	if e != nil {
		t.Fatal(e)
	}
	a, e := api.Register(ctx, "pink_move_a", pw)
	if e != nil {
		t.Fatal("register a", e)
	}
	b, e := api.Register(ctx, "pink_move_b", pw)
	if e != nil {
		t.Fatal("register b", e)
	}
	_, loaded, e := Fetch(ctx, api, a)
	if e != nil {
		t.Fatal(e)
	}
	state, e := domain.Decode(domain.Farm{SchemaVersion: loaded.Farm.SchemaVersion, LastSimulatedAt: loaded.Farm.LastSimulatedAt, Data: loaded.Farm.Snapshot})
	if e != nil {
		t.Fatal(e)
	}
	aa, e := api.OpenFarmSocket(ctx, a)
	if e != nil {
		t.Fatal("farm A", e)
	}
	defer aa.Close()
	bb, e := api.OpenFarmSocket(ctx, b)
	if e != nil {
		t.Fatal("farm B", e)
	}
	defer bb.Close()
	first, _ := aa.LatestPose()
	other, _ := bb.LatestPose()
	start := world.Vec{X: first.X, Y: first.Y}
	var dir protocol.Direction
	for _, d := range []struct {
		dir    protocol.Direction
		dx, dy float64
	}{{protocol.DirectionUp, 0, -26}, {protocol.DirectionDown, 0, 26}, {protocol.DirectionLeft, -26, 0}, {protocol.DirectionRight, 26, 0}} {
		if state.FarmSweepClear(start, world.Vec{X: start.X + d.dx, Y: start.Y + d.dy}) {
			dir = d.dir
			break
		}
	}
	if dir == "" {
		t.Fatal("no safe native movement direction from fixture")
	}
	aa.SetDirection(dir)
	wait := func(s *FarmSocket, cond func(FarmPose) bool) FarmPose {
		t.Helper()
		deadline := time.After(4 * time.Second)
		for {
			if p, ok := s.LatestPose(); ok && cond(p) {
				return p
			}
			select {
			case <-deadline:
				t.Fatal("pose timeout", s.Err())
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	moved := wait(aa, func(p FarmPose) bool { return p.Moving && world.Dist2(start, world.Vec{X: p.X, Y: p.Y}) >= 100 })
	aa.SetDirection(protocol.DirectionStop)
	stopped := wait(aa, func(p FarmPose) bool { return !p.Moving && p.AckSeq > moved.AckSeq })
	still, _ := bb.LatestPose()
	if still.X != other.X || still.Y != other.Y || still.Moving {
		t.Fatal("another account moved")
	}
	leaseA, _ := aa.CadenceLease()
	// Same-owner new login supersedes the old socket. The replacement
	// resumes the actual durable checkpoint, not client-supplied feet.
	next, e := api.Login(ctx, "pink_move_a", pw)
	if e != nil {
		t.Fatal(e)
	}
	cc, e := api.OpenFarmSocket(ctx, next)
	if e != nil {
		t.Fatal("new generation", e)
	}
	defer cc.Close()
	leaseC, _ := cc.CadenceLease()
	restored, _ := cc.LatestPose()
	if leaseC.Generation == leaseA.Generation || leaseC.Connection == leaseA.Connection || restored.X != stopped.X || restored.Y != stopped.Y {
		t.Fatal("checkpoint or generation wrong")
	}
	select {
	case <-aa.Done():
	case <-time.After(4 * time.Second):
		t.Fatal("old generation alive")
	}
	if e = api.Logout(ctx, next); e != nil {
		t.Fatal("logout", e)
	}
	select {
	case <-cc.Done():
	case <-time.After(4 * time.Second):
		t.Fatal("logout did not revoke socket")
	}
	if _, ok := bb.LatestPose(); !ok {
		t.Fatal("logout impacted other player")
	}
	if e = api.Logout(ctx, b); e != nil {
		t.Fatal(e)
	}
	t.Log("actual TCP+PG: input-only movement and stop, two accounts isolated, checkpoint/resume, old generation and exact logout revoked")
}
