package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	river "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Real local HTTP + PostgreSQL proof: schema is generated and exclusively
// owned by this test. Never run against a production database.
func TestPostgresEndToEndHTTP(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to a disposable local database")
	}
	cfg, err := pgx.ParseConfig(dsn)
	hostOK := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if err != nil || !hostOK(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		t.Fatal("refusing non-local/non-dev integration DB")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !hostOK(fb.Host) {
			t.Fatal("refusing non-local DB fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_http_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create isolated schema failed")
	}
	defer func() {
		ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error("cleanup owned schema failed")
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
		t.Fatal("refuse writes outside owned schema")
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal("migration failed")
	}
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 123456789, time.UTC))
	makeServer := func() *httptest.Server {
		h, err := NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
		if err != nil {
			t.Fatal("initialize services failed")
		}
		return httptest.NewServer(h)
	}
	srv := makeServer()
	defer func() { srv.Close() }()
	client := &http.Client{Timeout: 15 * time.Second}
	call := func(method, path, token string, body any, want int) []byte {
		t.Helper()
		var b []byte
		if body != nil {
			var err error
			b, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal("HTTP request failed")
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, int64(protocol.MaxSnapshotBytes)+4096))
		if err != nil || resp.StatusCode != want {
			t.Fatalf("endpoint %s status=%d want=%d", path, resp.StatusCode, want)
		}
		return data
	}
	decode := func(data []byte, dst any) {
		t.Helper()
		if err := json.Unmarshal(data, dst); err != nil {
			t.Fatal("invalid response JSON", err)
		}
	}
	register := func(user string) protocol.AuthResponse {
		var v protocol.AuthResponse
		decode(call("POST", protocol.RouteRegister, "", protocol.RegisterRequest{Username: user, Password: "qa-test-passphrase-only"}, 201), &v)
		if v.Account.ID == "" || v.FarmID == "" || len(v.AccessToken) != 43 || len(v.RefreshToken) != 43 {
			t.Fatal("invalid auth response")
		}
		return v
	}
	read := func(token string) protocol.FarmResponse {
		var v protocol.FarmResponse
		decode(call("GET", protocol.RouteFarm, token, nil, 200), &v)
		return v
	}
	a, b := register("qa_http_a"), register("qa_http_b")
	if a.Account.ID == b.Account.ID || a.FarmID == b.FarmID {
		t.Fatal("shared farm identity")
	}
	call("POST", protocol.RouteLogin, "", protocol.LoginRequest{Username: "QA_HTTP_A", Password: "invalid-passphrase"}, 401)
	call("POST", protocol.RouteLogin, "", protocol.LoginRequest{Username: "unknown_user", Password: "invalid-passphrase"}, 401)
	firstA, firstB := read(a.AccessToken), read(b.AccessToken)
	if firstA.FarmID != a.FarmID || firstB.FarmID != b.FarmID || firstA.Revision != 0 || firstB.Revision != 0 {
		t.Fatal("own farm read failed")
	}
	if firstA.LastSimulatedAt.Nanosecond() != 0 {
		t.Fatal("initial clock cursor not canonical")
	}
	cmd := func(token, id string, rev int64, typ protocol.CommandType, payload string, want int) []byte {
		return call("POST", protocol.RouteFarmCommands, token, protocol.CommandRequest{RequestID: id, ExpectedRevision: rev, Type: typ, Payload: json.RawMessage(payload)}, want)
	}
	const plant = "10000000-0000-4000-8000-000000000001"
	const water = "10000000-0000-4000-8000-000000000002"
	const reap = "10000000-0000-4000-8000-000000000003"
	const extra = "10000000-0000-4000-8000-000000000004"
	sowPayload := `{"row":59,"col":94,"crop_id":0}`
	tile := `{"row":59,"col":94}`
	one := cmd(a.AccessToken, plant, 0, protocol.CommandSow, sowPayload, 200)
	cmd(a.AccessToken, plant, 0, protocol.CommandWater, tile, 409)
	cmd(a.AccessToken, water, 0, protocol.CommandWater, tile, 409)
	cmd(a.AccessToken, water, 1, protocol.CommandWater, tile, 200)
	if got := cmd(a.AccessToken, plant, 0, protocol.CommandSow, sowPayload, 200); !bytes.Equal(one, got) {
		t.Fatal("plant replay differs")
	}
	clock.Advance(299 * time.Minute)
	call("GET", protocol.RouteMe, a.AccessToken, nil, 401)
	var renewed protocol.AuthResponse
	decode(call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: a.RefreshToken}, 200), &renewed)
	call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: a.RefreshToken}, 401)
	cmd(renewed.AccessToken, reap, 2, protocol.CommandHarvest, tile, 400)
	clock.Advance(2 * time.Minute)
	cmd(renewed.AccessToken, reap, 2, protocol.CommandHarvest, `{"row":59,"col":94,"quantity":999999}`, 400)
	last := cmd(renewed.AccessToken, reap, 2, protocol.CommandHarvest, tile, 200)
	var receipt protocol.CommandResponse
	decode(last, &receipt)
	var result domain.Result
	decode(receipt.Result, &result)
	if receipt.Revision != 3 || result.Quantity != 100 {
		t.Fatal("server yield wrong")
	}
	if got := cmd(renewed.AccessToken, reap, 2, protocol.CommandHarvest, tile, 200); !bytes.Equal(last, got) {
		t.Fatal("harvest replay differs")
	}
	cmd(renewed.AccessToken, extra, 3, protocol.CommandHarvest, tile, 400)
	// Inspect only our synthetic accounts through the repository.
	snap, err := repo.GetFarm(ctx, a.Account.ID, a.FarmID)
	if err != nil {
		t.Fatal("read A failed")
	}
	state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil || snap.Revision != 3 || state.BagQty(river.ProduceItem(river.CropWheat)) != 100 {
		t.Fatal("durable harvest mismatch")
	}
	other, err := repo.GetFarm(ctx, b.Account.ID, b.FarmID)
	if err != nil || other.Revision != 0 || !bytes.Equal(other.Data, firstB.Snapshot) {
		t.Fatal("foreign farm changed")
	}
	// Restart the HTTP/auth process: RAM access grant is gone; durable refresh
	// and the command receipt remain. A fresh access token can replay exactly.
	srv.Close()
	srv = makeServer()
	call("GET", protocol.RouteMe, renewed.AccessToken, nil, 401)
	var reopened protocol.AuthResponse
	decode(call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: renewed.RefreshToken}, 200), &reopened)
	if got := cmd(reopened.AccessToken, reap, 2, protocol.CommandHarvest, tile, 200); !bytes.Equal(last, got) {
		t.Fatal("restart lost receipt")
	}
	call("POST", protocol.RouteLogout, reopened.AccessToken, nil, 204)
	call("GET", protocol.RouteMe, reopened.AccessToken, nil, 401)
	call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: reopened.RefreshToken}, 401)
}
