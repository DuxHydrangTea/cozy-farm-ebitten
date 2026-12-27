package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Real PostgreSQL/HTTP/WebSocket integration; only an explicitly configured
// local disposable database and a freshly generated schema are touched.
func TestPostgresTownEndToEnd(t *testing.T) {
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
	schema := "cozyfarm_town_it_" + hex.EncodeToString(nonce[:])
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
	h := NewTownHTTP(ctx, base, svc)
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
	wsURL := "ws://" + ln.Addr().String() + protocol.RouteTownWS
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
	a, b := register("qa_town_a"), register("qa_town_b")
	if a.Account.ID == b.Account.ID || a.FarmID == b.FarmID {
		t.Fatal("shared account/farm")
	}
	initialA, initialB := read(a.AccessToken), read(b.AccessToken)
	if initialA.FarmID != a.FarmID || initialB.FarmID != b.FarmID || initialA.Revision != 0 || initialB.Revision != 0 {
		t.Fatal("own farm read failed")
	}
	call("GET", protocol.RouteTownChannels, "", nil, 401)
	call("POST", protocol.RouteTownJoin, a.AccessToken, map[string]string{"channel_id": "town-001", "account_id": b.Account.ID}, 400)
	dial := func(token, target, origin string) (*websocket.Conn, *http.Response, error) {
		t.Helper()
		dctx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		header := http.Header{}
		if token != "" {
			header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			header.Set("Origin", origin)
		}
		return websocket.Dial(dctx, target, &websocket.DialOptions{HTTPHeader: header, CompressionMode: websocket.CompressionDisabled})
	}
	reject := func(token, target, origin string, want int) {
		t.Helper()
		c, r, e := dial(token, target, origin)
		if c != nil {
			_ = c.CloseNow()
			t.Fatal("unauthorized upgrade")
		}
		if r != nil && r.Body != nil {
			defer r.Body.Close()
		}
		if e == nil || r == nil || r.StatusCode != want {
			t.Fatalf("WebSocket guard failed; want HTTP %d", want)
		}
	}
	reject("", wsURL, "", 401)
	reject(a.AccessToken, wsURL+"?token=not-a-real-token", "", 400)
	reject(a.AccessToken, wsURL, baseURL, 403)
	join := func(token string) protocol.JoinResponse {
		t.Helper()
		var j protocol.JoinResponse
		decode(call("POST", protocol.RouteTownJoin, token, map[string]string{"channel_id": "town-001"}, 200), &j)
		if j.ChannelID != "town-001" || j.PublicActorID == "" {
			t.Fatal("invalid join")
		}
		return j
	}
	aj, bj := join(a.AccessToken), join(b.AccessToken)
	if aj.PublicActorID == bj.PublicActorID || aj.PublicActorID == a.Account.ID || bj.PublicActorID == b.Account.ID {
		t.Fatal("invalid public actor identity")
	}
	online := func(token string) int {
		t.Helper()
		var channels protocol.ChannelsResponse
		decode(call("GET", protocol.RouteTownChannels, token, nil, 200), &channels)
		for _, ch := range channels.Channels {
			if ch.ID == "town-001" {
				if ch.Capacity != protocol.MaxTownPeers {
					t.Fatal("wrong channel cap")
				}
				return ch.Online
			}
		}
		t.Fatal("missing channel")
		return -1
	}
	if online(b.AccessToken) != 2 {
		t.Fatal("two reservations not counted")
	}
	connect := func(token string) *websocket.Conn {
		t.Helper()
		c, r, e := dial(token, wsURL, "")
		if e != nil {
			if r != nil && r.Body != nil {
				r.Body.Close()
			}
			t.Fatal("authenticated upgrade failed")
		}
		return c
	}
	ac := connect(a.AccessToken)
	defer ac.CloseNow()
	bc := connect(b.AccessToken)
	defer bc.CloseNow()
	secrets := []string{a.Account.ID, b.Account.ID, a.FarmID, b.FarmID, a.AccessToken, b.AccessToken, a.RefreshToken, b.RefreshToken}
	readUntil := func(c *websocket.Conn, predicate func(protocol.TownSnapshot) bool) protocol.TownSnapshot {
		t.Helper()
		rctx, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		for {
			typ, data, e := c.Read(rctx)
			if e != nil || typ != websocket.MessageText {
				t.Fatal("snapshot read failed before predicate")
			}
			for _, secret := range secrets {
				if strings.Contains(string(data), secret) {
					t.Fatal("private data leaked into peer snapshot")
				}
			}
			var snap protocol.TownSnapshot
			decode(data, &snap)
			if snap.ChannelID != "town-001" || len(snap.Peers) > protocol.MaxTownPeers || snap.Type != protocol.SnapshotMessageType {
				t.Fatal("invalid snapshot")
			}
			if predicate(snap) {
				return snap
			}
		}
	}
	both := func(s protocol.TownSnapshot) bool {
		if len(s.Peers) != 2 {
			return false
		}
		seen := map[string]string{}
		for _, p := range s.Peers {
			seen[p.PublicActorID] = p.DisplayName
		}
		return seen[aj.PublicActorID] == a.Account.Username && seen[bj.PublicActorID] == b.Account.Username
	}
	first := readUntil(bc, both)
	_ = readUntil(ac, both)
	nav := town.RiverNavigator{}
	spawn := nav.Spawn()
	direction := protocol.DirectionStop
	for _, d := range []protocol.Direction{protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight} {
		if nav.Step(spawn, d) != spawn {
			direction = d
			break
		}
	}
	if direction == protocol.DirectionStop {
		t.Fatal("no shipped River spawn path")
	}
	var x, y, bx, by float64
	for _, p := range first.Peers {
		if p.PublicActorID == aj.PublicActorID {
			x, y = p.X, p.Y
		} else {
			bx, by = p.X, p.Y
		}
	}
	send := func(c *websocket.Conn, data string) {
		t.Helper()
		wctx, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		if e := c.Write(wctx, websocket.MessageText, []byte(data)); e != nil {
			t.Fatal("WebSocket write failed")
		}
	}
	if x != spawn.X || y != spawn.Y {
		t.Fatal("actor did not spawn at canonical River portal")
	}
	// Compute every valid swept position the server could reach in four seconds,
	// not a mock navigator nor an arbitrary coordinate delta.
	allowed := make(map[world.Vec]bool)
	pos := spawn
	for i := 0; i < town.TickHz*4; i++ {
		next := nav.Step(pos, direction)
		if next == pos {
			break
		}
		allowed[next] = true
		pos = next
	}
	send(ac, fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, direction))
	// B sees A move through the shipped River navigator; B must remain still.
	_ = readUntil(bc, func(s protocol.TownSnapshot) bool {
		if !both(s) {
			return false
		}
		moved := false
		for _, p := range s.Peers {
			if p.PublicActorID == aj.PublicActorID {
				moved = p.X != x || p.Y != y
				if moved && !allowed[world.Vec{X: p.X, Y: p.Y}] {
					t.Fatal("peer movement diverged from actual River sweep")
				}
			} else if p.X != bx || p.Y != by {
				t.Fatal("unrelated actor moved")
			}
		}
		return moved
	})
	send(ac, `{"type":"move","seq":2,"direction":"stop"}`)
	waitClosed := func(c *websocket.Conn, limit time.Duration) {
		t.Helper()
		rctx, stop := context.WithTimeout(ctx, limit)
		defer stop()
		for {
			_, _, e := c.Read(rctx)
			if e != nil {
				if rctx.Err() != nil {
					t.Fatal("socket did not close before bound")
				}
				return
			}
		}
	}
	ac2 := connect(a.AccessToken)
	defer ac2.CloseNow()
	_ = readUntil(ac2, both)
	waitClosed(ac, time.Second)
	var refreshed protocol.AuthResponse
	decode(call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: a.RefreshToken}, 200), &refreshed)
	if refreshed.Account.ID != a.Account.ID || refreshed.FarmID != a.FarmID || refreshed.AccessToken == a.AccessToken || refreshed.RefreshToken == a.RefreshToken {
		t.Fatal("refresh identity/grant mismatch")
	}
	secrets = append(secrets, refreshed.AccessToken, refreshed.RefreshToken)
	reject(a.AccessToken, wsURL, "", 401)
	call("POST", protocol.RouteLogout, a.AccessToken, nil, 401)
	ac3 := connect(refreshed.AccessToken)
	defer ac3.CloseNow()
	_ = readUntil(ac3, both)
	waitClosed(ac2, time.Second)
	call("POST", protocol.RouteLogout, refreshed.AccessToken, nil, 204)
	// HTTP observes membership release immediately, independently of the
	// periodic two-second socket authentication and reservation grace.
	if online(b.AccessToken) != 1 {
		t.Fatal("successful logout did not release exact slot")
	}
	waitClosed(ac3, time.Second)
	_ = readUntil(bc, func(s protocol.TownSnapshot) bool {
		return len(s.Peers) == 1 && s.Peers[0].PublicActorID == bj.PublicActorID
	})
	reject(refreshed.AccessToken, wsURL, "", 401)
	call("POST", protocol.RouteRefresh, "", protocol.RefreshRequest{RefreshToken: refreshed.RefreshToken}, 401)
	send(bc, `{"type":"move","seq":1,"direction":"fly"}`)
	waitClosed(bc, time.Second)
	call("POST", protocol.RouteLogout, b.AccessToken, nil, 204)
	if got := svc.Channels().Channels[0].Online; got != 0 {
		t.Fatal("last logout did not release slot")
	}
	for _, p := range []struct {
		auth     protocol.AuthResponse
		original protocol.FarmResponse
	}{{a, initialA}, {b, initialB}} {
		snapshot, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
		if e != nil || snapshot.Revision != 0 || snapshot.FarmID != p.auth.FarmID || !bytes.Equal(snapshot.Data, p.original.Snapshot) {
			t.Fatal("town activity mutated farm")
		}
	}
}
