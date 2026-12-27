package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// QA-only real integrated server and PostgreSQL, isolated owned schema.
func TestPostgresClientVerticalSlice(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("local QA DB required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	local := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if err != nil || !local(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		t.Fatal("refusing nonlocal or non-disposable database")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !local(fb.Host) {
			t.Fatal("unsafe DB fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_client_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create isolated schema failed")
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("cleanup owned test schema failed")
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
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&current); err != nil || current != schema {
		t.Fatal("not own schema")
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal("migration failed")
	}
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	clock := realtime.NewFakeClock(epoch)
	handler, err := server.NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
	if err != nil {
		t.Fatal("server init failed", err)
	}
	var drop atomic.Bool
	var mu sync.Mutex
	var lostBody, lostResponse, replayResponse []byte
	var lostStatus int
	wrapper := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == protocol.RouteFarmCommands {
			if drop.Swap(false) {
				b, _ := io.ReadAll(req.Body)
				req.Body = io.NopCloser(bytes.NewReader(b))
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				mu.Lock()
				lostBody = bytes.Clone(b)
				lostResponse = bytes.Clone(rr.Body.Bytes())
				lostStatus = rr.Code
				mu.Unlock()
				h, ok := w.(http.Hijacker)
				if !ok {
					w.WriteHeader(500)
					return
				}
				conn, _, e := h.Hijack()
				if e == nil {
					_ = conn.Close()
				}
				return
			}
			b, _ := io.ReadAll(req.Body)
			req.Body = io.NopCloser(bytes.NewReader(b))
			mu.Lock()
			isRetry := len(lostBody) > 0 && bytes.Equal(lostBody, b)
			mu.Unlock()
			if isRetry {
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				mu.Lock()
				replayResponse = bytes.Clone(rr.Body.Bytes())
				mu.Unlock()
				for k, values := range rr.Header() {
					for _, v := range values {
						w.Header().Add(k, v)
					}
				}
				w.WriteHeader(rr.Code)
				_, _ = w.Write(rr.Body.Bytes())
				return
			}
		}
		handler.ServeHTTP(w, req)
	})
	httpServer := httptest.NewServer(wrapper)
	defer httpServer.Close()
	h, err := New(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	password, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an account already created by an older/other client that
	// preserved the original display case, using the actual server route.
	rawReg, _ := json.Marshal(protocol.RegisterRequest{Username: "Pink_Legacy", Password: password})
	rawReq, e := http.NewRequestWithContext(ctx, "POST", httpServer.URL+protocol.RouteRegister, bytes.NewReader(rawReg))
	if e != nil {
		t.Fatal(e)
	}
	rawReq.Header.Set("Content-Type", "application/json")
	rawResp, e := http.DefaultClient.Do(rawReq)
	if e != nil {
		t.Fatal("legacy registration", e)
	}
	var legacy Auth
	e = json.NewDecoder(rawResp.Body).Decode(&legacy)
	rawResp.Body.Close()
	if e != nil || rawResp.StatusCode != 201 || legacy.Account.Username != "Pink_Legacy" {
		t.Fatalf("legacy server fixture status=%d usernameCase=%v", rawResp.StatusCode, legacy.Account.Username == "Pink_Legacy")
	}
	mixed, e := h.Login(ctx, "pink_legacy", password)
	if e != nil || mixed.Account.Username != "Pink_Legacy" {
		t.Fatal("mixed-case legacy login", e)
	}
	_, mixedFarm, e := Fetch(ctx, h, mixed)
	if e != nil || mixedFarm.Profile.Account != mixed.Account {
		t.Fatal("mixed-case /me identity", e)
	}
	if e = h.Logout(ctx, mixed); e != nil {
		t.Fatal("legacy logout", e)
	}
	if e = h.Logout(ctx, legacy); e != nil {
		t.Fatal("legacy register logout", e)
	}
	t.Log("actual legacy mixed-case registration -> canonical login -> raw display and /farm match PASS")
	a, err := h.Register(ctx, "Pink_Vertical", password)
	if err != nil {
		t.Fatal("register", err)
	}
	if a.Account.Username != "pink_vertical" {
		t.Fatal("username binding")
	}
	a, loaded, err := Fetch(ctx, h, a)
	if err != nil {
		t.Fatal("read after register", err)
	}
	decode := func(l Loaded) *r.State {
		t.Helper()
		s, e := domain.Decode(domain.Farm{SchemaVersion: l.Farm.SchemaVersion, LastSimulatedAt: l.Farm.LastSimulatedAt, Data: l.Farm.Snapshot})
		if e != nil {
			t.Fatal("decode", e)
		}
		return s
	}
	initial := decode(loaded)
	tile := r.At(59, 94)
	seedQty := initial.BagQty(r.SeedItem(r.CropWheat))
	makeReq := func(kind protocol.CommandType) protocol.CommandRequest {
		t.Helper()
		q, e := NewCommand(loaded.Farm.Revision, kind, tile.Row, tile.Col, 0)
		if e != nil {
			t.Fatal(e)
		}
		return q
	}
	apply := func(kind protocol.CommandType) {
		t.Helper()
		q := makeReq(kind)
		out := ExecuteCommand(ctx, h, a, q)
		if out.CommandErr != nil || out.ReadErr != nil || out.Receipt == nil || out.RetrySame {
			t.Fatalf("%s command=%v read=%v", kind, out.CommandErr, out.ReadErr)
		}
		a, loaded = out.Auth, out.Loaded
	}
	apply(protocol.CommandSow)
	planted := decode(loaded)
	if !planted.Fields[tile.ID()].Planted || planted.BagQty(r.SeedItem(r.CropWheat)) != seedQty-1 {
		t.Fatal("sow state wrong")
	}
	apply(protocol.CommandWater)
	watered := decode(loaded)
	if watered.Fields[tile.ID()].Moist != 100 {
		t.Fatal("water state wrong")
	}
	clock.Set(epoch.Add(299 * time.Minute))
	early := ExecuteCommand(ctx, h, a, makeReq(protocol.CommandHarvest))
	a = early.Auth
	var he *Error
	if !errors.As(early.CommandErr, &he) || he.Code != string(protocol.CodeInvalidAction) || early.RetrySame || early.Receipt != nil || early.ReadErr != nil || early.Loaded.Farm.FarmID != loaded.Farm.FarmID {
		t.Fatal("early harvest not refused/reconciled")
	}
	// A read can legitimately settle elapsed production and increment the
	// revision without adding a player command receipt.
	loaded = early.Loaded
	clock.Set(epoch.Add(301 * time.Minute))
	q := makeReq(protocol.CommandHarvest)
	drop.Store(true)
	first := ExecuteCommand(ctx, h, a, q)
	a = first.Auth
	if !first.RetrySame || first.Receipt != nil {
		t.Fatal("lost response not retained")
	}
	mu.Lock()
	ls := lostStatus
	mu.Unlock()
	if ls != http.StatusOK {
		t.Fatalf("lost response status=%d", ls)
	}
	replay := ExecuteCommand(ctx, h, a, q)
	if replay.CommandErr != nil || replay.ReadErr != nil || replay.Receipt == nil {
		returnErr(t, "retry", replay)
	}
	a, loaded = replay.Auth, replay.Loaded
	var result domain.Result
	if json.Unmarshal(replay.Receipt.Result, &result) != nil || result.Quantity != 100 {
		t.Fatal("wrong server quantity")
	}
	final := decode(loaded)
	if final.BagQty(r.ProduceItem(r.CropWheat)) != 100 || final.Fields[tile.ID()].Planted {
		t.Fatal("wrong durable harvest")
	}
	mu.Lock()
	same := bytes.Equal(lostResponse, replayResponse)
	mu.Unlock()
	if !same {
		t.Fatal("receipt replay bytes differ")
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", a.FarmID, q.RequestID).Scan(&count); err != nil || count != 1 {
		t.Fatal("harvest receipt not unique")
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND left(request_id, length($2)) <> $2", a.FarmID, "__server_sync:").Scan(&count); err != nil || count != 3 {
		t.Fatal("unexpected extra player command receipt")
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND left(request_id, length($2)) = $2", a.FarmID, "__server_sync:").Scan(&count); err != nil || count < 1 {
		t.Fatal("reconciliation should have a server sync receipt")
	}
	// M2 inventory UI transfer: exact server-owned quantity, no immediate
	// payout, and both directions commit once to the durable farm.
	coins := final.Coins
	for _, item := range []struct {
		kind             protocol.CommandType
		qty, bag, queued int
	}{
		{protocol.CommandShip, 40, 60, 40}, {protocol.CommandWithdrawShip, 10, 70, 30},
	} {
		req, err := NewShipmentCommand(loaded.Farm.Revision, item.kind, int(r.ProduceItem(r.CropWheat)), item.qty)
		if err != nil {
			t.Fatal(err)
		}
		out := ExecuteCommand(ctx, h, a, req)
		if out.CommandErr != nil || out.ReadErr != nil || out.Receipt == nil || out.RetrySame {
			returnErr(t, "shipment", out)
		}
		a, loaded = out.Auth, out.Loaded
		state := decode(loaded)
		if state.BagQty(r.ProduceItem(r.CropWheat)) != item.bag || state.ShipQty(r.ProduceItem(r.CropWheat)) != item.queued || state.Coins != coins {
			t.Fatal("shipment state incorrect")
		}
		replay := ExecuteCommand(ctx, h, a, req)
		if replay.Receipt == nil || replay.ReadErr != nil || !bytes.Equal(replay.Receipt.Result, out.Receipt.Result) {
			t.Fatal("shipment replay invalid")
		}
		a, loaded = replay.Auth, replay.Loaded
		state = decode(loaded)
		if state.BagQty(r.ProduceItem(r.CropWheat)) != item.bag || state.ShipQty(r.ProduceItem(r.CropWheat)) != item.queued {
			t.Fatal("shipment replay changed inventory")
		}
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND left(request_id, length($2)) <> $2", a.FarmID, "__server_sync:").Scan(&count); err != nil || count != 5 {
		t.Fatal("expected five player receipts")
	}
	if err = h.Logout(ctx, a); err != nil {
		t.Fatal("logout", err)
	}
	if _, err = h.Me(ctx, a.AccessToken); !IsUnauthenticated(err) {
		t.Fatal("revoked access still active")
	}
	a2, err := h.Login(ctx, "pink_vertical", password)
	if err != nil {
		t.Fatal("login again", err)
	}
	_, again, err := Fetch(ctx, h, a2)
	if err != nil || again.Farm.FarmID != loaded.Farm.FarmID || decode(again).BagQty(r.ProduceItem(r.CropWheat)) != 70 || decode(again).ShipQty(r.ProduceItem(r.CropWheat)) != 30 {
		t.Fatal("relogin lost or duplicated harvest")
	}
	if err = h.Logout(ctx, a2); err != nil {
		t.Fatal("final logout", err)
	}
	t.Logf("HTTP+PG real: sow/water/early rejection, refresh, lost POST/retry exact bytes, harvest +100, ship40/withdraw10, bag70/queued30, rev=%d, logout/relogin PASS", again.Farm.Revision)
}
func returnErr(t *testing.T, msg string, o CommandOutcome) {
	t.Helper()
	t.Fatalf("%s command=%v read=%v", msg, o.CommandErr, o.ReadErr)
}
