package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Actual PostgreSQL-backed strict combined mode witness. Requires explicit
// local disposable DSN, random isolated schema, independent cleanup. The
// only synthetic setup is a trusted checkpoint at the real farm gate.
func TestPostgresTownModeTrade(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_mode_it_" + hex.EncodeToString(nonce[:])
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

	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	base, err := NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
	if err != nil {
		t.Fatal("initialize real services failed")
	}
	svc := town.NewService(town.RiverNavigator{})
	h, err := NewFarmTownHTTP(ctx, base, svc)
	if err != nil {
		t.Fatal("initialize combined movement failed")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		h.Close()
		t.Fatal("isolated loopback listener unavailable")
	}
	srv := HTTPServer(ln.Addr().String(), h)
	serverDone := make(chan struct{})
	go func() { defer close(serverDone); _ = srv.Serve(ln) }()
	defer func() {
		_ = srv.Close()
		done := make(chan struct{})
		go func() { h.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("town shutdown exceeded bound")
		}
		<-serverDone
	}()
	baseURL := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 15 * time.Second}
	call := func(method, path, token string, body any, want int, headers ...testModeHeader) []byte {
		t.Helper()
		var b []byte
		if body != nil {
			var err error
			b, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, baseURL+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for _, h := range headers {
			req.Header.Add(h.name, h.value)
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
	player := register("qa_mode_player")
	original := read(player.AccessToken)
	if original.Revision != 0 {
		t.Fatal("unexpected new farm revision")
	}
	// Trusted fixture commits a collision-valid real gate checkpoint solely
	// inside this test-owned schema, never a public client pose API.
	hash := sha256.Sum256([]byte("qa-mode-gate-fixture-v1"))
	seeded, err := repo.Apply(ctx, player.Account.ID, player.FarmID, "qa-mode-gate", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		f, e := domain.CheckpointPose(ctx, domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}, r.FarmTownGate().Center())
		if e != nil {
			return storage.Snapshot{}, nil, e
		}
		before.Data = f.Data
		before.LastSimulatedAt = f.LastSimulatedAt
		return before, []byte(`{"qa_gate":true}`), nil
	})
	if err != nil || seeded.Revision != 1 {
		t.Fatal("trusted gate fixture failed", err)
	}
	getState := func() (storage.Snapshot, *r.State) {
		t.Helper()
		snap, e := repo.GetFarm(ctx, player.Account.ID, player.FarmID)
		if e != nil {
			t.Fatal("read isolated farm")
		}
		st, e := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
		if e != nil {
			t.Fatal("decode isolated farm")
		}
		return snap, st
	}
	_, before := getState()
	gate := before.Player
	coins, qty := before.Coins, before.BagQty(r.SeedItem(r.CropWheat))
	trade := protocol.CommandRequest{RequestID: "12345678-1234-4abc-8def-123456789abc", ExpectedRevision: 1, Type: protocol.CommandTownTrade, Payload: json.RawMessage(`{"mode":"buy","item_id":0,"quantity":2}`)}
	call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 403) // no live movement mode
	connect := func(path, token string) *websocket.Conn {
		t.Helper()
		dctx, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		opts := &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}, CompressionMode: websocket.CompressionDisabled}
		if path == protocol.RouteTownWS {
			opts.Subprotocols = []string{protocol.FishingTownSubprotocol}
		}
		c, res, e := websocket.Dial(dctx, strings.Replace(baseURL, "http://", "ws://", 1)+path, opts)
		if e != nil {
			if res != nil && res.Body != nil {
				res.Body.Close()
			}
			t.Fatal("authenticated mode upgrade failed")
		}
		return c
	}
	fc := connect(protocol.RouteFarmWS, player.AccessToken)
	defer fc.CloseNow()
	fpose := farmReadPose(t, fc, func(farmservice.FarmPose) bool { return true })
	if fpose.X != gate.X || fpose.Y != gate.Y || fpose.Revision != 1 {
		t.Fatal("wrong initial gate checkpoint")
	}
	call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 403)
	var joined protocol.JoinResponse
	decode(call("POST", protocol.RouteTownJoin, player.AccessToken, map[string]string{"channel_id": "town-001"}, 200), &joined)
	farmWaitClosed(t, fc)
	call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 403) // reservation only
	tc := connect(protocol.RouteTownWS, player.AccessToken)
	defer tc.CloseNow()
	townGen := readBoundTownGeneration(t, tc)
	call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 400, testGeneration(protocol.TownGenerationHeader, townGen)) // spawn not counter
	var target world.Vec
	found := false
	for _, v := range rc.Active().Town.Fixtures {
		if v.Service == "seed_shop" && v.Approach != nil {
			target = r.At(v.Approach[0], v.Approach[1]).Center()
			found = true
			break
		}
	}
	if !found {
		t.Fatal("authored seed shop missing")
	}
	var seq uint64
	observer := newTownWireObserver(tc, joined.PublicActorID)
	_ = walkTownWire(t, observer, &seq, target, func(v world.Vec) bool { return world.Dist2(v, target) <= 64 })
	receipt := call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 200, testGeneration(protocol.TownGenerationHeader, townGen))
	var envelope protocol.CommandResponse
	var result domain.Result
	decode(receipt, &envelope)
	decode(envelope.Result, &result)
	if envelope.Revision != 2 || result.Commerce == nil || result.Commerce.UnitPrice != 200 || result.Commerce.CoinDelta != -400 || result.Quantity != 2 {
		t.Fatal("wrong actual PostgreSQL receipt")
	}
	committed, st := getState()
	if committed.Revision != 2 || st.TownVisit != nil || st.InInterior() || st.Player != gate || st.Coins != coins-400 || st.BagQty(r.SeedItem(r.CropWheat)) != qty+2 {
		t.Fatal("durable gate/actual commerce mismatch")
	}
	var alternate protocol.AuthResponse
	decode(call("POST", protocol.RouteLogin, "", protocol.LoginRequest{Username: "qa_mode_player", Password: "qa-test-passphrase-only"}, 200), &alternate)
	if alternate.Account.ID != player.Account.ID || alternate.FarmID != player.FarmID {
		t.Fatal("same owner login mismatch")
	}
	if replay := call("POST", protocol.RouteFarmCommands, alternate.AccessToken, trade, 200); !bytes.Equal(receipt, replay) {
		t.Fatal("real PostgreSQL alternate-session replay mismatch")
	}
	changed := trade
	changed.Payload = json.RawMessage(`{"mode":"buy","item_id":0,"quantity":1}`)
	call("POST", protocol.RouteFarmCommands, alternate.AccessToken, changed, 409)
	newTrade := trade
	newTrade.RequestID = "12345678-1234-4abc-8def-123456789abd"
	newTrade.ExpectedRevision = 2
	call("POST", protocol.RouteFarmCommands, alternate.AccessToken, newTrade, 403)
	_ = walkTownWire(t, observer, &seq, r.TownExit().Center(), r.TownPortalReach)
	call("POST", protocol.RouteTownLeave, player.AccessToken, nil, 204)
	observer.waitClosed(t)
	reopened := connect(protocol.RouteFarmWS, player.AccessToken)
	defer reopened.CloseNow()
	pose := farmReadPose(t, reopened, func(farmservice.FarmPose) bool { return true })
	if pose.X != gate.X || pose.Y != gate.Y || pose.Revision != 2 {
		t.Fatal("PostgreSQL private gate return mismatch")
	}
	if replay := call("POST", protocol.RouteFarmCommands, player.AccessToken, trade, 200); !bytes.Equal(receipt, replay) {
		t.Fatal("real receipt did not replay after mode return")
	}
	call("POST", protocol.RouteFarmCommands, player.AccessToken, newTrade, 403)
	final, _ := getState()
	if final.Revision != committed.Revision || !bytes.Equal(final.Data, committed.Data) {
		t.Fatal("mode handoff/replay changed actual durable state")
	}
	call("POST", protocol.RouteLogout, player.AccessToken, nil, 204)
	farmWaitClosed(t, reopened)
	call("POST", protocol.RouteLogout, alternate.AccessToken, nil, 204)
}
