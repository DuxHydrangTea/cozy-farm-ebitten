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
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// TestPostgresCadenceHTTP is the actual local TCP/WS+PG tool route witness.
// Only a disposable loopback dev/test DB and owned random schema is allowed.
// The trusted UTC clock is a deterministic QA clock; swing uses real server
// monotonic time. No fixture changes player position or user save.
func TestPostgresCadenceHTTP(t *testing.T) {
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
	ctx, stop := context.WithTimeout(context.Background(), 90*time.Second)
	defer stop()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal("schema nonce failed")
	}
	schema := "cozyfarm_cadence_http_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create isolated schema failed")
	}
	defer func() {
		c, s := context.WithTimeout(context.Background(), 15*time.Second)
		defer s()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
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
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	h, err := NewCadenceTownHTTP(ctx, repo, clock, auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if err != nil {
		t.Fatal("cadence edge failed")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		h.Close()
		t.Fatal("loopback listener unavailable")
	}
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); h.Close(); <-done }()
	baseURL := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 15 * time.Second}
	send := func(method, path, tok, gen string, body any) (int, []byte) {
		t.Helper()
		var b []byte
		if body != nil {
			var e error
			b, e = json.Marshal(body)
			if e != nil {
				t.Fatal(e)
			}
		}
		req, e := http.NewRequestWithContext(ctx, method, baseURL+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if gen != "" {
			req.Header.Set(protocol.FarmGenerationHeader, gen)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal("HTTP request failed")
		}
		defer resp.Body.Close()
		b, e = io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
		if e != nil {
			t.Fatal("response read failed")
		}
		return resp.StatusCode, b
	}
	call := func(method, path, tok, gen string, body any, want int) []byte {
		t.Helper()
		code, b := send(method, path, tok, gen, body)
		if code != want {
			t.Fatalf("endpoint %s status=%d want=%d", path, code, want)
		}
		return b
	}
	var player protocol.AuthResponse
	if err = json.Unmarshal(call("POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: "qa_cadence_http", Password: "qa-cadence-passphrase-only"}, 201), &player); err != nil || player.Account.ID == "" || player.FarmID == "" {
		t.Fatal("registration failed")
	}
	q := &farmWireHarness{h: h, url: baseURL, ws: "ws://" + ln.Addr().String()}
	fc := q.dial(t, protocol.RouteFarmWS, player.AccessToken, "", 101)
	defer fc.CloseNow()
	initial := farmReadPose(t, fc, func(farmservice.FarmPose) bool { return true })
	gen := strconv.FormatUint(initial.Generation, 10)
	req := protocol.ToolActionRequest{RequestID: "12345678-1234-4abc-8def-123456789abc", ExpectedRevision: 0, Type: protocol.CommandSow, Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}
	if initial.Revision != 0 {
		t.Fatal("unexpected initial revision")
	}
	call("POST", protocol.RouteFarmCommands, player.AccessToken, gen, req, 409)
	call("POST", protocol.RouteFarmActionArm, player.AccessToken, "", req, 403)
	var a protocol.FarmActionAck
	if err = json.Unmarshal(call("POST", protocol.RouteFarmActionArm, player.AccessToken, gen, req, 200), &a); err != nil || a.Phase != protocol.ActionArmed || a.Generation != initial.Generation || a.Revision != 0 {
		t.Fatal("invalid arm")
	}
	var b protocol.FarmActionAck
	if err = json.Unmarshal(call("POST", protocol.RouteFarmActionRelease, player.AccessToken, gen, req, 200), &b); err != nil || b.Phase != protocol.ActionScheduled || b.ImpactAt == nil {
		t.Fatal("invalid release")
	}
	time.Sleep(400 * time.Millisecond)
	var receipt []byte
	for i := 0; i < 40; i++ {
		code, msg := send("POST", protocol.RouteFarmActionStatus, player.AccessToken, gen, req)
		if code == 503 {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if code != 200 {
			t.Fatalf("status %d", code)
		}
		var shape map[string]json.RawMessage
		if err = json.Unmarshal(msg, &shape); err != nil {
			t.Fatal("invalid status JSON")
		}
		if _, ok := shape["result"]; ok {
			receipt = msg
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	var committed protocol.CommandResponse
	if len(receipt) == 0 || json.Unmarshal(receipt, &committed) != nil || committed.Revision != 1 {
		t.Fatal("missing committed receipt")
	}
	snap, err := repo.GetFarm(ctx, player.Account.ID, player.FarmID)
	if err != nil || snap.Revision != 1 {
		t.Fatal("invalid durable revision")
	}
	state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil || state.BagQty(r.SeedItem(r.CropWheat)) != 11 || !state.Fields[r.At(59, 94).ID()].Planted {
		t.Fatal("wrong durable sow")
	}
	var alternate protocol.AuthResponse
	if err = json.Unmarshal(call("POST", protocol.RouteLogin, "", "", protocol.LoginRequest{Username: "qa_cadence_http", Password: "qa-cadence-passphrase-only"}, 200), &alternate); err != nil || alternate.Account.ID != player.Account.ID {
		t.Fatal("alternate login failed")
	}
	if b := call("POST", protocol.RouteFarmActionStatus, alternate.AccessToken, "", req, 200); !bytes.Equal(b, receipt) {
		t.Fatal("old owner receipt changed")
	}
	next := protocol.ToolActionRequest{RequestID: "12345678-1234-4abc-8def-123456789abd", ExpectedRevision: 1, Type: protocol.CommandWater, Payload: json.RawMessage(`{"row":59,"col":94}`)}
	var cooldown protocol.ToolCooldownResponse
	if err = json.Unmarshal(call("POST", protocol.RouteFarmActionArm, player.AccessToken, gen, next, 409), &cooldown); err != nil || cooldown.Error.Code != protocol.CodeActionCooldown || cooldown.Error.RetryAt.IsZero() {
		t.Fatal("missing durable recovery deadline")
	}
	deadline, err := repo.NextActionNotBefore(ctx, player.Account.ID, player.FarmID)
	if err != nil || deadline.IsZero() || !deadline.Equal(cooldown.Error.RetryAt) {
		t.Fatal("cooldown not persisted")
	}
	clock.Advance(time.Second)
	time.Sleep(250 * time.Millisecond)
	if err = json.Unmarshal(call("POST", protocol.RouteFarmActionArm, player.AccessToken, gen, next, 200), &a); err != nil || a.Phase != protocol.ActionArmed {
		t.Fatal("second arm failed")
	}
	call("POST", protocol.RouteLogout, player.AccessToken, "", nil, 204)
	farmWaitClosed(t, fc)
	call("POST", protocol.RouteFarmActionRelease, player.AccessToken, gen, next, 401)
	if b := call("POST", protocol.RouteFarmActionStatus, alternate.AccessToken, "", req, 200); !bytes.Equal(b, receipt) {
		t.Fatal("replay changed after revoke")
	}
	final, err := repo.GetFarm(ctx, player.Account.ID, player.FarmID)
	if err != nil || final.Revision != snap.Revision || !bytes.Equal(final.Data, snap.Data) {
		t.Fatal("pending logout changed durable farm")
	}
	call("POST", protocol.RouteLogout, alternate.AccessToken, "", nil, 204)
}
