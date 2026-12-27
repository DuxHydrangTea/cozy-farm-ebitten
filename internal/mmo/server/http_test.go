package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

const testToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
const requestID = "12345678-1234-4abc-8def-123456789abc"

type fakeAuth struct {
	p       Principal
	calls   int
	lastIP  string
	lastReq protocol.RegisterRequest
	err     error
	logout  bool
}

func (f *fakeAuth) Register(_ context.Context, ip string, req protocol.RegisterRequest) (protocol.AuthResponse, error) {
	f.calls++
	f.lastIP = ip
	f.lastReq = req
	return protocol.AuthResponse{AccessToken: testToken, Account: protocol.Account{ID: f.p.AccountID, Username: f.p.Username}, FarmID: f.p.FarmID}, f.err
}
func (f *fakeAuth) Login(ctx context.Context, ip string, req protocol.LoginRequest) (protocol.AuthResponse, error) {
	return f.Register(ctx, ip, req)
}
func (f *fakeAuth) Refresh(_ context.Context, ip string, req protocol.RefreshRequest) (protocol.AuthResponse, error) {
	f.calls++
	f.lastIP = ip
	return protocol.AuthResponse{Account: protocol.Account{ID: f.p.AccountID, Username: f.p.Username}, FarmID: f.p.FarmID}, f.err
}
func (f *fakeAuth) Authenticate(_ context.Context, token string) (Principal, error) {
	f.calls++
	if token != testToken || f.logout {
		return Principal{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return f.p, f.err
}
func (f *fakeAuth) Logout(_ context.Context, token string) (RevokedSession, error) {
	f.calls++
	if token != testToken || f.logout {
		return RevokedSession{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	if f.err != nil {
		return RevokedSession{}, f.err
	}
	f.logout = true
	return RevokedSession{f.p.AccountID, f.p.SessionID}, nil
}

type fakeFarm struct {
	calls   int
	p       Principal
	last    protocol.CommandRequest
	err     error
	reply   []byte
	foreign bool
}

func (f *fakeFarm) Read(_ context.Context, p Principal) (protocol.FarmResponse, error) {
	f.calls++
	f.p = p
	id := p.FarmID
	if f.foreign {
		id = "foreign"
	}
	return protocol.FarmResponse{FarmID: id, SchemaVersion: 12, Revision: 0, ServerTime: time.Unix(20, 0).UTC(), Snapshot: json.RawMessage(`{"version":12}`)}, f.err
}
func (f *fakeFarm) Command(_ context.Context, p Principal, req protocol.CommandRequest) ([]byte, error) {
	f.calls++
	f.p = p
	f.last = req
	return bytes.Clone(f.reply), f.err
}
func call(h http.Handler, method, url, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1212"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func code(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, want protocol.ErrorCode) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status=%d want=%d body=%s", w.Code, wantStatus, w.Body.String())
	}
	var v protocol.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Error.Code != want {
		t.Fatalf("code=%s want=%s err=%v", v.Error.Code, want, err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
}
func fixture() (*Handler, *fakeAuth, *fakeFarm) {
	a := &fakeAuth{p: Principal{AccountID: "account-a", SessionID: "session-a", Username: "qa_player", FarmID: "farm-a"}}
	f := &fakeFarm{reply: []byte(`{"revision":1,"server_time":"2026-12-27T14:00:00Z","result":{"quantity":100}}`)}
	return NewHandler(a, f), a, f
}
func TestHTTPAuthRoutesAndNoTokenURL(t *testing.T) {
	h, a, f := fixture()
	w := call(h, "POST", protocol.RouteRegister, `{"username":"qa_player","password":"proper-passphrase"}`, "")
	if w.Code != 201 || a.lastIP != "127.0.0.1" || a.lastReq.Username != "qa_player" {
		t.Fatalf("register %d ip=%q", w.Code, a.lastIP)
	}
	code(t, call(h, "POST", protocol.RouteLogin, `{"username":"qa_player","password":"proper-passphrase","coins":999}`, ""), 400, protocol.CodeInvalidJSON)
	code(t, call(h, "GET", protocol.RouteFarm+"?access_token=sensitive", "", ""), 400, protocol.CodeInvalidRequest)
	if f.calls != 0 || a.calls != 1 {
		t.Fatal("invalid requests touched backend")
	}
	w = call(h, "GET", protocol.RouteMe, "", testToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"farm_id":"farm-a"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(h, "POST", protocol.RouteLogout, "", testToken)
	if w.Code != 204 || !a.logout {
		t.Fatal("logout failed")
	}
	code(t, call(h, "GET", protocol.RouteFarm, "", testToken), 401, protocol.CodeUnauthenticated)
}
func TestHTTPFarmOwnOnlyAndReceiptExact(t *testing.T) {
	h, _, f := fixture()
	code(t, call(h, "GET", protocol.RouteFarm, "", ""), 401, protocol.CodeUnauthenticated)
	w := call(h, "GET", protocol.RouteFarm, "", testToken)
	if w.Code != 200 || f.p.AccountID != "account-a" || f.p.FarmID != "farm-a" || !strings.Contains(w.Body.String(), `"snapshot":{"version":12}`) {
		t.Fatal(w.Code, w.Body.String())
	}
	f.foreign = true
	code(t, call(h, "GET", protocol.RouteFarm, "", testToken), 500, protocol.CodeInternal)
	f.foreign = false
	body := `{"request_id":"` + requestID + `","expected_revision":0,"type":"harvest","payload":{"row":1,"col":2}}`
	before := f.calls
	w = call(h, "POST", protocol.RouteFarmCommands, body, testToken)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), f.reply) || f.calls != before+1 || f.last.RequestID != requestID {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(h, "POST", protocol.RouteFarmCommands, body, testToken)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), f.reply) {
		t.Fatal("replay receipt changed")
	}
	before = f.calls
	bad := strings.Replace(body, `"col":2`, `"col":2,"quantity":999999`, 1)
	code(t, call(h, "POST", protocol.RouteFarmCommands, bad, testToken), 400, protocol.CodeInvalidAction)
	if f.calls != before {
		t.Fatal("forged request reached backend")
	}
}
func TestHTTPMethodBoundsGenericErrors(t *testing.T) {
	h, a, f := fixture()
	code(t, call(h, "DELETE", protocol.RouteFarm, "", testToken), 405, protocol.CodeInvalidRequest)
	code(t, call(h, "GET", "/api/v1/unknown", "", testToken), 404, protocol.CodeNotFound)
	r := httptest.NewRequest("POST", protocol.RouteRegister, strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	code(t, w, 400, protocol.CodeInvalidRequest)
	code(t, call(h, "POST", protocol.RouteRegister, strings.Repeat("a", protocol.MaxAuthBodyBytes+1), ""), 413, protocol.CodeRequestTooLarge)
	r = httptest.NewRequest("GET", protocol.RouteFarm, nil)
	r.Header.Add("Authorization", "Bearer "+testToken)
	r.Header.Add("Authorization", "Bearer "+testToken)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	code(t, w, 401, protocol.CodeUnauthenticated)
	if a.calls != 0 {
		t.Fatal("bad header/body reached auth")
	}
	f.err = errors.New("postgres password=do-not-reflect")
	w = call(h, "GET", protocol.RouteFarm, "", testToken)
	code(t, w, 500, protocol.CodeInternal)
	if strings.Contains(w.Body.String(), "password") {
		t.Fatal("backend secret reflected")
	}
	f.err = protocol.ErrorFor(protocol.CodeStaleRevision)
	w = call(h, "GET", protocol.RouteFarm, "", testToken)
	code(t, w, 409, protocol.CodeStaleRevision)
}

func TestDevelopmentHostAndOriginGuard(t *testing.T) {
	h, a, _ := fixture()
	guarded := HTTPServer("127.0.0.1:8080", h).Handler
	for _, v := range []struct{ host, origin string }{
		{"attacker.example:8080", ""},
		{"127.0.0.1:8080", "https://attacker.example"},
		{"localhost:8080", "null"},
		{"", ""},
	} {
		r := httptest.NewRequest("GET", protocol.RouteMe, nil)
		r.Host = v.host
		if v.origin != "" {
			r.Header.Set("Origin", v.origin)
		}
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		guarded.ServeHTTP(w, r)
		code(t, w, 403, protocol.CodeForbidden)
	}
	if a.calls != 0 {
		t.Fatal("forbidden Host/Origin reached auth")
	}
	for _, host := range []string{"127.0.0.1:8080", "[::1]:8080", "localhost:8080"} {
		r := httptest.NewRequest("GET", protocol.RouteMe, nil)
		r.Host = host
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		guarded.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("loopback host %s status %d", host, w.Code)
		}
	}
}
