package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
)

func TestTownHTTPStrictRoutesAndAuth(t *testing.T) {
	a := &fakeAuth{p: Principal{"secret-account", "secret-session", "public-farmer", "secret-farm"}}
	h := NewTownHTTP(context.Background(), NewHandler(a, &fakeFarm{}), town.NewService(town.RiverNavigator{}))
	defer h.Close()
	guard := localDevOnly(h)
	req := func(method, path, body, token, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		guard.ServeHTTP(w, r)
		return w
	}
	code(t, req("GET", protocol.RouteTownChannels, "", "", ""), 401, protocol.CodeUnauthenticated)
	code(t, req("POST", protocol.RouteTownJoin, `{"channel_id":"town-001","account_id":"other"}`, testToken, ""), 400, protocol.CodeInvalidJSON)
	code(t, req("GET", protocol.RouteTownWS+"?token="+testToken, "", testToken, ""), 400, protocol.CodeInvalidRequest)
	code(t, req("GET", protocol.RouteTownWS, "", testToken, "http://localhost"), 403, protocol.CodeForbidden)
	if r := req("GET", protocol.RouteTownJoin, "", testToken, ""); r.Code != 405 {
		t.Fatal(r.Code)
	}
	if r := req("POST", protocol.RouteTownJoin, `{"channel_id":"town-001"}`, testToken, ""); r.Code != 200 || strings.Contains(r.Body.String(), "secret-") {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := req("GET", protocol.RouteTownChannels, "", testToken, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"online":1`) {
		t.Fatal(r.Code, r.Body.String())
	}
	for i := 0; i < townMaxAuthInFlight; i++ {
		h.authSlots <- struct{}{}
	}
	before := a.calls
	code(t, req("GET", protocol.RouteTownChannels, "", testToken, ""), 503, protocol.CodeUnavailable)
	if a.calls != before {
		t.Fatal("auth backend was reached with saturated auth budget")
	}
	for i := 0; i < townMaxAuthInFlight; i++ {
		<-h.authSlots
	}
	if r := req("GET", protocol.RouteMe, "", testToken, ""); r.Code != 200 {
		t.Fatal("base route changed", r.Code)
	}
}

func TestTownBoundedRateAndConnectionSlots(t *testing.T) {
	r := newTownRate(2, 1, 2)
	now := time.Unix(100, 0)
	if !r.allow("peer-A", now) || !r.allow("peer-A", now) || r.allow("peer-A", now) || !r.allow("peer-B", now) || r.allow("peer-C", now) {
		t.Fatal("burst or map bound")
	}
	if !r.allow("peer-A", now.Add(time.Second)) || r.allow("peer-C", now.Add(time.Second)) {
		t.Fatal("live key eviction")
	}
	if !r.allow("peer-C", now.Add(2*time.Minute)) {
		t.Fatal("expired key not released")
	}
	h := NewTownHTTP(context.Background(), NewHandler(&fakeAuth{}, &fakeFarm{}), nil)
	for i := 0; i < townMaxConnections; i++ {
		if !h.beginSocket() {
			t.Fatal(i)
		}
	}
	if h.beginSocket() {
		t.Fatal("over-cap socket")
	}
	for i := 0; i < townMaxConnections; i++ {
		h.endSocket()
	}
	h.Close()
	if h.beginSocket() {
		t.Fatal("closed accepted socket")
	}
}

type socketAuth struct {
	fakeAuth
	mu    sync.Mutex
	users map[string]Principal
	calls int
}

func (a *socketAuth) Authenticate(ctx context.Context, token string) (Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	p, ok := a.users[token]
	if !ok {
		return Principal{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return p, nil
}
func (a *socketAuth) Logout(_ context.Context, token string) (RevokedSession, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.users[token]
	if !ok {
		return RevokedSession{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	for k, other := range a.users {
		if other.AccountID == p.AccountID && other.SessionID == p.SessionID {
			delete(a.users, k)
		}
	}
	return RevokedSession{p.AccountID, p.SessionID}, nil
}
func (a *socketAuth) revoke(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.users, token)
}

func openTownTestListener(t testing.TB) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Skipf("isolated loopback TCP unavailable: %v", err)
	}
	return ln
}

func TestTownActualWebSocketIsolationReconnectRevocation(t *testing.T) {
	ln := openTownTestListener(t)
	tokenA, tokenB := strings.Repeat("A", 43), strings.Repeat("B", 43)
	pA, pB := Principal{"private-account-A", "private-session-A", "farmer-a", "private-farm-A"}, Principal{"private-account-B", "private-session-B", "farmer-b", "private-farm-B"}
	auth := &socketAuth{users: map[string]Principal{tokenA: pA, tokenB: pB}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := town.NewService(town.RiverNavigator{})
	h := NewTownHTTP(ctx, NewHandler(auth, &fakeFarm{}), svc)
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		cancel()
		_ = srv.Close()
		ch := make(chan struct{})
		go func() { h.Close(); close(ch) }()
		select {
		case <-ch:
		case <-time.After(6 * time.Second):
			t.Error("socket shutdown exceeded bound")
		}
		<-done
	})
	baseURL := "http://" + ln.Addr().String()
	wsURL := "ws://" + ln.Addr().String() + protocol.RouteTownWS
	dial := func(token, url string, origin string) (*websocket.Conn, *http.Response, error) {
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		header := http.Header{}
		if token != "" {
			header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			header.Set("Origin", origin)
		}
		return websocket.Dial(c, url, &websocket.DialOptions{HTTPHeader: header, CompressionMode: websocket.CompressionDisabled})
	}
	for _, v := range []struct {
		token, url, origin string
		status             int
	}{
		{"", wsURL, "", 401},
		{tokenA, wsURL + "?token=" + tokenA, "", 400},
		{tokenA, wsURL, "http://" + ln.Addr().String(), 403},
	} {
		c, r, err := dial(v.token, v.url, v.origin)
		if c != nil {
			c.CloseNow()
			t.Fatal("unauthorized upgrade")
		}
		if err == nil || r == nil || r.StatusCode != v.status {
			t.Fatalf("upgrade guard status %v err %v", r, err)
		}
		if r.Body != nil {
			r.Body.Close()
		}
	}
	join := func(token, room string) protocol.JoinResponse {
		t.Helper()
		c, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		req, _ := http.NewRequestWithContext(c, "POST", baseURL+protocol.RouteTownJoin, strings.NewReader(fmt.Sprintf(`{"channel_id":%q}`, room)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		if resp.StatusCode != 200 {
			t.Fatalf("join %d %s", resp.StatusCode, body)
		}
		var out protocol.JoinResponse
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	aJoin := join(tokenA, "town-001")
	// Reserve the other 49 places using trusted synthetic principals; actual
	// network stress of 50/100 desktop peers remains M4.
	for i := 0; i < 49; i++ {
		id := town.Identity{AccountID: fmt.Sprintf("qa-acct-%d", i), SessionID: fmt.Sprintf("qa-sess-%d", i), DisplayName: fmt.Sprintf("qa-%d", i)}
		if _, err := svc.Join(id, "town-001"); err != nil {
			t.Fatal(err)
		}
	}
	bJoin := join(tokenB, "town-002")
	connect := func(token string) *websocket.Conn {
		t.Helper()
		c, r, err := dial(token, wsURL, "")
		if err != nil {
			t.Fatalf("connect: HTTP %v, %v", r, err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c
	}
	read := func(c *websocket.Conn) protocol.TownSnapshot {
		t.Helper()
		wctx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		typ, data, err := c.Read(wctx)
		if err != nil || typ != websocket.MessageText {
			t.Fatalf("snapshot read %v", err)
		}
		if strings.Contains(string(data), "private-") || strings.Contains(string(data), tokenA) || strings.Contains(string(data), tokenB) {
			t.Fatal("secret leak")
		}
		var snap protocol.TownSnapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			t.Fatal(err)
		}
		return snap
	}
	a, b := connect(tokenA), connect(tokenB)
	as, bs := read(a), read(b)
	if as.ChannelID != aJoin.ChannelID || bs.ChannelID != bJoin.ChannelID || len(as.Peers) != 1 || len(bs.Peers) != 1 || as.Peers[0].PublicActorID != aJoin.PublicActorID || bs.Peers[0].PublicActorID != bJoin.PublicActorID {
		t.Fatalf("cross-channel snapshot: %+v %+v", as, bs)
	}
	want := as.Peers[0]
	// Pick a clear direction in the *actual* shipped town.
	n := town.RiverNavigator{}
	p := n.Spawn()
	d := protocol.DirectionStop
	for _, dir := range []protocol.Direction{protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight} {
		if n.Step(p, dir) != p {
			d = dir
			break
		}
	}
	if d == protocol.DirectionStop {
		t.Fatal("no spawn route")
	}
	send := func(c *websocket.Conn, typ websocket.MessageType, raw string) {
		t.Helper()
		wctx, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		if err := c.Write(wctx, typ, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	send(a, websocket.MessageText, fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, d))
	send(a, websocket.MessageText, `{"type":"move","seq":1,"direction":"stop"}`)
	moved := false
	for i := 0; i < 5; i++ {
		s := read(a)
		q := s.Peers[0]
		if q.X != want.X || q.Y != want.Y {
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("real swept motion absent; stale seq may have overwritten direction")
	}
	if p := read(b).Peers[0]; p != bs.Peers[0] {
		t.Fatal("other room affected by movement")
	}
	a2 := connect(tokenA)
	if now := read(a2); now.Peers[0].PublicActorID != aJoin.PublicActorID {
		t.Fatal("reconnect changed public id")
	}
	waitClosed := func(c *websocket.Conn) {
		t.Helper()
		wctx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		for {
			_, _, err := c.Read(wctx)
			if err != nil {
				if wctx.Err() != nil {
					t.Fatal("socket did not close before deadline")
				}
				return
			}
		}
	}
	waitClosed(a)
	// Oversized input must release the active socket rather than hang a
	// malformed-frame close while the snapshot writer is active.
	send(b, websocket.MessageText, strings.Repeat("x", protocol.MaxMoveMessageBytes+1))
	waitClosed(b)
	auth.revoke(tokenA)
	waitClosed(a2)
	deadline := time.Now().Add(3 * time.Second)
	for len(h.slots) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.slots) != 0 {
		t.Fatal("socket slot leaked")
	}
	auth.mu.Lock()
	calls := auth.calls
	auth.mu.Unlock()
	if calls > 29 {
		t.Fatalf("auth queried on movement frames: %d", calls)
	}
}

// Check the compatibility-pinned library's server read/close path under
// concurrent malformed/oversize input, snapshots and teardown. An upstream
// newer lock-ordering fix warrants this explicit bounded regression.
func TestTownMalformedConcurrentCloseAndWrite(t *testing.T) {
	for i := 0; i < 30; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			ln := openTownTestListener(t)
			token := strings.Repeat("A", 43)
			p := Principal{"qa-account", "qa-session", "qa-farmer", "qa-farm"}
			auth := &socketAuth{users: map[string]Principal{token: p}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			svc := town.NewService(town.RiverNavigator{})
			if _, err := svc.Join(town.Identity{AccountID: p.AccountID, SessionID: p.SessionID, DisplayName: p.Username}, "town-001"); err != nil {
				t.Fatal(err)
			}
			h := NewTownHTTP(ctx, NewHandler(auth, &fakeFarm{}), svc)
			srv := HTTPServer(ln.Addr().String(), h)
			serverDone := make(chan struct{})
			go func() { defer close(serverDone); _ = srv.Serve(ln) }()
			defer func() { _ = srv.Close(); <-serverDone }()
			header := http.Header{"Authorization": []string{"Bearer " + token}}
			dctx, stop := context.WithTimeout(ctx, 2*time.Second)
			c, _, err := websocket.Dial(dctx, "ws://"+ln.Addr().String()+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: header})
			stop()
			if err != nil {
				h.Close()
				t.Fatal(err)
			}
			defer c.CloseNow()
			readCtx, stop := context.WithTimeout(ctx, time.Second)
			_, _, err = c.Read(readCtx)
			stop()
			if err != nil {
				h.Close()
				t.Fatal(err)
			}
			// Align near the periodic snapshot write; vary close offset.
			time.Sleep(time.Duration(95+i%7) * time.Millisecond)
			bad := []byte("{")
			if i%2 == 0 {
				bad = []byte(strings.Repeat("x", protocol.MaxMoveMessageBytes+10))
			}
			sent := make(chan struct{})
			go func() {
				defer close(sent)
				wctx, stop := context.WithTimeout(ctx, time.Second)
				defer stop()
				_ = c.Write(wctx, websocket.MessageText, bad)
			}()
			select {
			case <-sent:
			case <-time.After(2 * time.Second):
				t.Fatal("input write hung")
			}
			clientDone := make(chan struct{})
			go func() { defer close(clientDone); _ = c.Close(websocket.StatusNormalClosure, "") }()
			if i%3 != 0 {
				time.Sleep(time.Duration(i%3) * time.Millisecond)
			}
			shutdownDone := make(chan struct{})
			go func() { h.Close(); close(shutdownDone) }()
			select {
			case <-shutdownDone:
			case <-time.After(4 * time.Second):
				_ = c.CloseNow()
				t.Fatal("server close/read/write lock timeout")
			}
			select {
			case <-clientDone:
			case <-time.After(5 * time.Second):
				t.Fatal("client close hung")
			}
			if len(h.slots) != 0 {
				t.Fatal("socket slot retained")
			}
		})
	}
}

// Raw protocol frames exercise upstream read/close lock order, not merely
// malformed application JSON. All networking uses an ephemeral loopback port.
func TestTownRawProtocolConcurrentShutdown(t *testing.T) {
	cases := []byte{0xc1, 0x83, 0x09} // unexpected RSV1, reserved opcode, fragmented ping
	for i := 0; i < 30; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			ln := openTownTestListener(t)
			token := strings.Repeat("A", 43)
			p := Principal{"qa-account", "qa-session", "qa-farmer", "qa-farm"}
			auth := &socketAuth{users: map[string]Principal{token: p}}
			svc := town.NewService(town.RiverNavigator{})
			if _, err := svc.Join(town.Identity{AccountID: p.AccountID, SessionID: p.SessionID, DisplayName: p.Username}, "town-001"); err != nil {
				t.Fatal(err)
			}
			h := NewTownHTTP(context.Background(), NewHandler(auth, &fakeFarm{}), svc)
			srv := HTTPServer(ln.Addr().String(), h)
			done := make(chan struct{})
			go func() { defer close(done); _ = srv.Serve(ln) }()
			defer func() { _ = srv.Close(); <-done }()
			c, err := net.DialTimeout("tcp4", ln.Addr().String(), time.Second)
			if err != nil {
				h.Close()
				t.Fatal(err)
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			_, err = fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nAuthorization: Bearer %s\r\n\r\n", protocol.RouteTownWS, ln.Addr(), token)
			if err != nil {
				h.Close()
				t.Fatal(err)
			}
			reader := bufio.NewReader(c)
			r, err := http.ReadResponse(reader, &http.Request{Method: "GET"})
			if err != nil || r.StatusCode != 101 {
				h.Close()
				t.Fatalf("raw upgrade: %v %v", r, err)
			}
			// Initial snapshot frame proves the server entered the live read/write path.
			if header, err := reader.Peek(2); err != nil || header[0] != 0x81 {
				h.Close()
				t.Fatalf("initial snapshot %x %v", header, err)
			}
			time.Sleep(time.Duration(95+i%7) * time.Millisecond)
			// Client-to-server frames are masked; zero-length payload suffices.
			if _, err = c.Write([]byte{cases[i%len(cases)], 0x80, 1, 2, 3, 4}); err != nil {
				h.Close()
				t.Fatal(err)
			}
			// Let some iterations enter the library's protocol error close path;
			// other iterations race with application shutdown.
			if i%4 == 0 {
				// Prove protocol errors themselves close the socket even without
				// cancellation from the owning server.
				deadline := time.Now().Add(time.Second)
				for len(h.slots) > 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if len(h.slots) != 0 {
					_ = c.Close()
					h.Close()
					t.Fatal("malformed protocol did not independently close")
				}
			} else {
				time.Sleep(time.Duration(i%5) * time.Millisecond)
			}
			doneClose := make(chan struct{})
			go func() { h.Close(); close(doneClose) }()
			select {
			case <-doneClose:
			case <-time.After(4 * time.Second):
				_ = c.Close()
				t.Fatal("raw protocol read/close/write timeout")
			}
			if len(h.slots) != 0 {
				t.Fatal("raw malformed frame retained socket slot")
			}
		})
	}
}

func TestTownHTTPLogoutReleasesExactSession(t *testing.T) {
	ln := openTownTestListener(t)
	tokenA, tokenB, oldToken := strings.Repeat("A", 43), strings.Repeat("B", 43), strings.Repeat("C", 43)
	pA, pB := Principal{"account-A", "session-A", "farmer-a", "farm-A"}, Principal{"account-B", "session-B", "farmer-b", "farm-B"}
	a := &socketAuth{users: map[string]Principal{tokenA: pA, tokenB: pB}}
	svc := town.NewService(town.RiverNavigator{})
	h := NewTownHTTP(context.Background(), NewHandler(a, &fakeFarm{}), svc)
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); h.Close(); <-done }()
	httpClient := &http.Client{Timeout: 3 * time.Second}
	call := func(path, token, body string, want int) {
		t.Helper()
		r, err := http.NewRequest("POST", "http://"+ln.Addr().String()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := httpClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s status=%d want=%d", path, res.StatusCode, want)
		}
	}
	connect := func(token string) *websocket.Conn {
		t.Helper()
		call(protocol.RouteTownJoin, token, `{"channel_id":"town-001"}`, 200)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, "ws://"+ln.Addr().String()+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		if _, _, err = c.Read(ctx); err != nil {
			t.Fatal(err)
		}
		return c
	}
	cA, cB := connect(tokenA), connect(tokenB)
	if got := svc.Channels().Channels[0].Online; got != 2 {
		t.Fatalf("initial online=%d", got)
	}
	// A failed old access token logout must not release A's refreshed lease.
	call(protocol.RouteLogout, oldToken, "", 401)
	if got := svc.Channels().Channels[0].Online; got != 2 {
		t.Fatalf("failed logout removed lease: %d", got)
	}
	call(protocol.RouteLogout, tokenA, "", 204)
	if got := svc.Channels().Channels[0].Online; got != 1 {
		t.Fatalf("acknowledged logout didn't release slot immediately: %d", got)
	}
	// Slot removed before the two-second auth poll; socket canceled independently.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for {
		if _, _, err := cA.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("logout socket not closed immediately")
			}
			break
		}
	}
	if _, _, err := cB.Read(ctx); err != nil {
		t.Fatal("unrelated socket closed", err)
	}
	call(protocol.RouteTownJoin, tokenA, `{"channel_id":"town-001"}`, 401)
	// A separately authenticated new session may take the same account's slot.
	newToken := strings.Repeat("D", 43)
	pA.SessionID = "new-session-A"
	a.mu.Lock()
	a.users[newToken] = pA
	a.mu.Unlock()
	_ = connect(newToken)
	h.logout(RevokedSession{pA.AccountID, "session-A"})
	if got := svc.Channels().Channels[0].Online; got != 2 {
		t.Fatalf("stale logout removed new session: %d", got)
	}
}

type pausedTownAuth struct {
	*socketAuth
	paused                 atomic.Bool
	authenticated, release chan struct{}
}

func (a *pausedTownAuth) Authenticate(ctx context.Context, token string) (Principal, error) {
	p, err := a.socketAuth.Authenticate(ctx, token)
	if err == nil && a.paused.CompareAndSwap(false, true) {
		close(a.authenticated)
		select {
		case <-a.release:
		case <-ctx.Done():
		}
	}
	return p, err
}
func TestTownLogoutRejectsDelayedPreLogoutAuthentication(t *testing.T) {
	token := strings.Repeat("A", 43)
	p := Principal{"account", "session", "farmer", "farm"}
	auth := &pausedTownAuth{socketAuth: &socketAuth{users: map[string]Principal{token: p}}, authenticated: make(chan struct{}), release: make(chan struct{})}
	svc := town.NewService(town.RiverNavigator{})
	h := NewTownHTTP(context.Background(), NewHandler(auth, &fakeFarm{}), svc)
	defer h.Close()
	if _, err := svc.Join(town.Identity{AccountID: p.AccountID, SessionID: p.SessionID, DisplayName: p.Username}, "town-001"); err != nil {
		t.Fatal(err)
	}
	call := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	joined := make(chan *httptest.ResponseRecorder, 1)
	go func() { joined <- call(protocol.RouteTownJoin, `{"channel_id":"town-001"}`) }()
	select {
	case <-auth.authenticated:
	case <-time.After(time.Second):
		t.Fatal("prelogout auth not reached")
	}
	loggedOut := call(protocol.RouteLogout, "")
	close(auth.release)
	if loggedOut.Code != 204 {
		t.Fatal("logout status", loggedOut.Code)
	}
	select {
	case result := <-joined:
		code(t, result, 401, protocol.CodeUnauthenticated)
	case <-time.After(3 * time.Second):
		t.Fatal("delayed join did not return")
	}
	if got := svc.Channels().Channels[0].Online; got != 0 {
		t.Fatalf("prelogout principal recreated a lease: %d", got)
	}
}
