package server

import (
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

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Actual PostgreSQL-backed private farmhouse mode witness. Requires explicit
// local disposable DSN, random isolated schema, independent cleanup. The
// only synthetic setup is a trusted checkpoint at the real farmhouse doorstep.
func TestPostgresIndoorMode(t *testing.T) {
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
	indoorRegistry(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_indoor_it_" + hex.EncodeToString(nonce[:])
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
	h, err := NewCadenceTownHTTP(ctx, repo, clock, auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if err != nil {
		t.Fatal("initialize combined movement failed")
	}
	if !h.farmMovement.service.CadenceEnabled() {
		t.Fatal("not production cadence constructor")
	}
	h.joinRate = newTownRate(8192, 100, 100) // isolate mode assertions from limiter timing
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

	q := &farmWireHarness{h: h, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}
	post := func(path, token, header, gen, body string, want int) []byte {
		return indoorCall(t, q, "POST", path, token, header, gen, body, want)
	}
	var player protocol.AuthResponse
	if err := json.Unmarshal(post(protocol.RouteRegister, "", "", "", `{"username":"qa_indoor_player","password":"qa-test-passphrase-only"}`, 201), &player); err != nil {
		t.Fatal(err)
	}
	if player.Account.ID == "" || player.FarmID == "" {
		t.Fatal("invalid synthetic identity")
	}
	// Only test-owned schema fixture: safe exterior at actual authored door.
	hash := sha256.Sum256([]byte("qa-indoor-native-door"))
	seed, err := repo.Apply(ctx, player.Account.ID, player.FarmID, "qa-indoor-door", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		f := domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}
		st, err := domain.Decode(f)
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		f, err = domain.CheckpointPose(ctx, f, st.Objects[0].Door().Center())
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		before.Data = f.Data
		return before, []byte(`{"qa_door":true}`), nil
	})
	if err != nil || seed.Revision != 1 {
		t.Fatal("door fixture failed", err)
	}
	token := player.AccessToken
	// Conditional mode witness uses the real HTTP gate and the same isolated
	// PostgreSQL row. An exterior proof must not bypass indoor refresh or
	// alternate session read-only behavior.
	readRawView := func(access, view string) ([]byte, string) {
		t.Helper()
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, q.url+protocol.RouteFarm, nil)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", "Bearer "+access)
		if view != "" {
			req.Header.Set(protocol.FarmViewHeader, view)
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal("conditional HTTP request failed")
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(io.LimitReader(resp.Body, int64(protocol.MaxSnapshotBytes)+4096))
		if e != nil || resp.StatusCode != 200 {
			t.Fatalf("expected owned farm response; status=%d", resp.StatusCode)
		}
		return body, resp.Header.Get(protocol.FarmViewHeader)
	}
	readView := func(access, view string) (protocol.FarmResponse, string) {
		t.Helper()
		body, header := readRawView(access, view)
		var v protocol.FarmResponse
		if json.Unmarshal(body, &v) != nil || v.FarmID != player.FarmID || len(v.Snapshot) == 0 {
			t.Fatal("expected full response")
		}
		return v, header
	}
	exterior, exteriorToken := readView(token, protocol.FarmViewInit)
	if exterior.Revision != seed.Revision || !protocol.ValidFarmViewToken(exteriorToken) {
		t.Fatal("exterior token")
	}
	body, view := readRawView(token, exteriorToken)
	var unchanged protocol.FarmUnchangedResponse
	if json.Unmarshal(body, &unchanged) != nil || !unchanged.Unchanged || unchanged.Revision != exterior.Revision || unchanged.FarmID != exterior.FarmID || view != exteriorToken || !unchanged.LastSimulatedAt.Equal(exterior.LastSimulatedAt) || strings.Contains(string(body), `"snapshot"`) {
		t.Fatal("owned PG unchanged response")
	}
	farm := q.dial(t, protocol.RouteFarmWS, token, "", 101)
	fp := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	post(protocol.RouteIndoorEnter, token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 200)
	farmWaitClosed(t, farm)
	room := q.dial(t, protocol.RouteIndoorWS, token, "", 101)
	pose := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	gen := indoorGen(pose.Generation)
	buy := modeCommand(921, pose.Revision, "furniture_buy", `{"decor":"interior.chair"}`)
	receipt := post(protocol.RouteFarmCommands, token, protocol.IndoorGenerationHeader, gen, buy, 200)
	committed := indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == pose.Revision+1 && !p.Busy })
	durable, err := repo.GetFarm(ctx, player.Account.ID, player.FarmID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := domain.Decode(domain.Farm{SchemaVersion: durable.SchemaVersion, LastSimulatedAt: durable.LastSimulatedAt, Data: durable.Data})
	if err != nil || state.Interior == nil || state.Interior.Visit != nil || state.Player.X != fp.X || state.Player.Y != fp.Y || state.InteriorStock("interior.chair") != 1 || durable.Revision != committed.Revision {
		t.Fatal("durable indoor CAS mismatch", err)
	}
	// Login second same-owner session while indoor membership is active.
	var alternate protocol.AuthResponse
	if err = json.Unmarshal(post(protocol.RouteLogin, "", "", "", `{"username":"qa_indoor_player","password":"qa-test-passphrase-only"}`, 200), &alternate); err != nil {
		t.Fatal(err)
	}
	if alternate.AccessToken == token {
		t.Fatal("alternate session not distinct")
	}
	if got := post(protocol.RouteFarmCommands, alternate.AccessToken, "", "", buy, 200); string(got) != string(receipt) {
		t.Fatal("PostgreSQL receipt replay changed")
	}
	q.dial(t, protocol.RouteIndoorWS, alternate.AccessToken, "", 403)
	q.dial(t, protocol.RouteFarmWS, alternate.AccessToken, "", 403)

	// An exterior token sent indoors must be ignored, not issue a new proof.
	live, view := readView(token, exteriorToken)
	if view != "" || live.Revision != committed.Revision {
		t.Fatal("live indoor token bypass")
	}
	clock.Advance(time.Minute)
	// Alternate membership is committed/read-only despite due catch-up.
	grace, view := readView(alternate.AccessToken, protocol.FarmViewInit)
	if view != "" || grace.Revision != durable.Revision || !grace.LastSimulatedAt.Equal(durable.LastSimulatedAt) {
		t.Fatal("alternate indoor conditional changed revision/cursor")
	}
	afterGrace, e := repo.GetFarm(ctx, player.Account.ID, player.FarmID)
	if e != nil || afterGrace.Revision != durable.Revision || !afterGrace.LastSimulatedAt.Equal(durable.LastSimulatedAt) {
		t.Fatal("alternate conditional wrote DB")
	}
	// Matching live session must use Begin/FinishRefresh and perform the
	// due sync; the private interior pose/revision is reconciled intact.
	refreshed, view := readView(token, protocol.FarmViewInit)
	if view != "" || refreshed.Revision <= committed.Revision || !refreshed.LastSimulatedAt.After(durable.LastSimulatedAt) {
		t.Fatal("live indoor refresh not applied")
	}
	committed = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == refreshed.Revision && !p.Busy })
	post(protocol.RouteIndoorLeave, token, protocol.IndoorGenerationHeader, gen, indoorRev(committed.Revision), 204)
	farmWaitClosed(t, room)
	back := q.dial(t, protocol.RouteFarmWS, token, "", 101)
	final := farmReadPose(t, back, func(farmservice.FarmPose) bool { return true })
	if final.X != fp.X || final.Y != fp.Y || final.Revision != committed.Revision {
		t.Fatal("PostgreSQL return mismatch")
	}
	returned, newView := readView(token, exteriorToken)
	if returned.Revision != final.Revision || !protocol.ValidFarmViewToken(newView) || newView == exteriorToken {
		t.Fatal("exterior return must replace obsolete token")
	}
	post(protocol.RouteLogout, token, "", "", "{}", 204)
	farmWaitClosed(t, back)
	q.dial(t, protocol.RouteIndoorWS, token, "", 401)
}
