package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// This is a deliberately local synthetic protocol peer. It validates the harness,
// not the game server, PostgreSQL, or real latency.
type mockAccount struct {
	ID, FarmID, User, Password string
	Rev                        uint64
	Requests                   map[string]mockRequest
}
type mockRequest struct {
	Body   []byte
	Result map[string]any
}
type mockAPI struct {
	mu              sync.Mutex
	Users           map[string]*mockAccount
	Tokens, Refresh map[string]*mockAccount
	BrokenReplay    bool
}

func mockPeer(broken bool) *mockAPI {
	return &mockAPI{Users: map[string]*mockAccount{}, Tokens: map[string]*mockAccount{}, Refresh: map[string]*mockAccount{}, BrokenReplay: broken}
}
func reply(w http.ResponseWriter, status int, n any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(n)
}
func apiError(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]any{"error": map[string]string{"code": code, "message": "synthetic mock error"}})
}
func (m *mockAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if r.URL.Path == "/api/v1/auth/register" || r.URL.Path == "/api/v1/auth/login" {
		var b struct{ Username, Password string }
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Username == "" || b.Password == "" {
			apiError(w, 400, "INVALID_ACTION")
			return
		}
		a := m.Users[b.Username]
		if r.URL.Path == "/api/v1/auth/register" {
			if a != nil {
				apiError(w, 409, "REQUEST_CONFLICT")
				return
			}
			a = &mockAccount{ID: "acct_" + rng(), FarmID: "farm_" + rng(), User: b.Username, Password: b.Password, Rev: 1, Requests: map[string]mockRequest{}}
			m.Users[b.Username] = a
		} else if a == nil || a.Password != b.Password {
			apiError(w, 401, "UNAUTHENTICATED")
			return
		}
		tok, ref := rng(), rng()
		m.Tokens[tok] = a
		m.Refresh[ref] = a
		reply(w, 200, map[string]any{"access_token": tok, "access_expires_at": now, "refresh_token": ref, "refresh_expires_at": now, "account": map[string]string{"id": a.ID, "username": a.User}, "farm_id": a.FarmID})
		return
	}
	if r.URL.Path == "/api/v1/auth/refresh" {
		var b struct {
			Refresh string `json:"refresh_token"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			apiError(w, 400, "INVALID_ACTION")
			return
		}
		a := m.Refresh[b.Refresh]
		if a == nil {
			apiError(w, 401, "UNAUTHENTICATED")
			return
		}
		delete(m.Refresh, b.Refresh)
		tok, ref := rng(), rng()
		m.Tokens[tok] = a
		m.Refresh[ref] = a
		reply(w, 200, map[string]any{"access_token": tok, "access_expires_at": now, "refresh_token": ref, "refresh_expires_at": now, "account": map[string]string{"id": a.ID, "username": a.User}, "farm_id": a.FarmID})
		return
	}
	a := m.Tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if a == nil {
		apiError(w, 401, "UNAUTHENTICATED")
		return
	}
	switch r.URL.Path {
	case "/api/v1/me":
		reply(w, 200, map[string]any{"account": map[string]string{"id": a.ID, "username": a.User}, "farm_id": a.FarmID, "appearance_id": "mock"})
	case "/api/v1/farm":
		reply(w, 200, map[string]any{"farm_id": a.FarmID, "schema_version": 12, "revision": a.Rev, "server_time": now, "last_simulated_at": now, "snapshot": map[string]int{"counter": int(a.Rev - 1)}})
	case "/api/v1/farm/commands":
		raw, e := io.ReadAll(r.Body)
		var b Command
		if e != nil || json.Unmarshal(raw, &b) != nil || b.RequestID == "" || b.Type != "mock.increment" {
			apiError(w, 400, "INVALID_ACTION")
			return
		}
		if old, ok := a.Requests[b.RequestID]; ok {
			if m.BrokenReplay {
				a.Rev++
				reply(w, 200, map[string]any{"revision": a.Rev, "server_time": now, "result": map[string]int{"counter": int(a.Rev - 1)}})
				return
			}
			if !jsonEqual(raw, old.Body) {
				apiError(w, 409, "REQUEST_CONFLICT")
				return
			}
			reply(w, 200, old.Result)
			return
		}
		if b.ExpectedRevision != a.Rev {
			apiError(w, 409, "STALE_REVISION")
			return
		}
		a.Rev++
		result := map[string]any{"revision": a.Rev, "server_time": now, "result": map[string]int{"counter": int(a.Rev - 1)}}
		a.Requests[b.RequestID] = mockRequest{raw, result}
		reply(w, 200, result)
	default:
		apiError(w, 404, "INVALID_ACTION")
	}
}
func TestLocalURL(t *testing.T) {
	for _, x := range []string{"https://example.org:443", "http://192.168.0.1:80", "http://localhost", "http://localhost:1234/a", "http://user:pass@localhost:8888", "http://localhost:444?x=1", "http://127.0.0.1.evil.example:1234"} {
		if _, e := localURL(x); e == nil {
			t.Fatalf("accepted unsafe origin %s", x)
		}
	}
	for _, x := range []string{"http://localhost:8443", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		if _, e := localURL(x); e != nil {
			t.Fatal(e)
		}
	}
}
func mockConfig(s *httptest.Server, n int, write bool) Config {
	c := defaults()
	c.Base = s.URL
	c.Clients = n
	c.Rounds = 1
	c.Interval = 0
	if write {
		c.CommandType = "mock.increment"
		c.Payload = json.RawMessage(`{"delta":1}`)
		c.ConflictPayload = json.RawMessage(`{"delta":2}`)
	}
	return c
}
func TestMockReadAndWriteHarness(t *testing.T) {
	for _, n := range []int{50, 100} {
		for _, write := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/command=%v", n, write), func(t *testing.T) {
				s := httptest.NewServer(mockPeer(false))
				defer s.Close()
				r, e := run(context.Background(), mockConfig(s, n, write))
				if e != nil {
					t.Fatal(e, r.Failures)
				}
				want := n * 2
				if write {
					want = n * 4
				}
				if r.Requests != want || r.Errors != 0 || r.ContractPassed != true || r.WriteContractPassed != write || r.ConcurrentContractPassed != write {
					t.Fatal(r)
				}
				t.Logf("MOCK HARNESS ONLY clients=%d write=%v requests=%d errors=%d metrics=%+v", n, write, r.Requests, r.Errors, r.Metrics)
			})
		}
	}
}
func TestMockHarnessDetectsReplayFault(t *testing.T) {
	s := httptest.NewServer(mockPeer(true))
	defer s.Close()
	r, e := run(context.Background(), mockConfig(s, 2, true))
	if e == nil || r.ContractPassed || len(r.Failures) == 0 || !strings.Contains(r.Failures[0], "identical request") {
		t.Fatal("did not detect injected bad replay", r, e)
	}
	t.Log("MOCK negative control detected duplicate request mutation")
}

func TestMockRefreshReplay(t *testing.T) {
	s := httptest.NewServer(mockPeer(false))
	defer s.Close()
	c := mockConfig(s, 2, true)
	c.CheckRefresh = true
	r, e := run(context.Background(), c)
	if e != nil || !r.RefreshReplayChecked || !r.WriteContractPassed {
		t.Fatal(r, e)
	}
	t.Log("MOCK ONLY refresh then identical request replay accepted")
}

func TestMockConcurrentNegativeControl(t *testing.T) {
	s := httptest.NewServer(mockPeer(true))
	defer s.Close()
	c, e := newClient(mockConfig(s, 2, true))
	if e != nil {
		t.Fatal(e)
	}
	defer c.http.CloseIdleConnections()
	a, e := c.registerLogin(context.Background(), "neg"+rng()[:4], 0)
	if e != nil {
		t.Fatal(e)
	}
	b, e := c.registerLogin(context.Background(), "neg"+rng()[:4], 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = c.concurrentContract(context.Background(), a, b); e == nil || !strings.Contains(e.Error(), "concurrent identical") {
		t.Fatal("missed broken concurrent replay", e)
	}
	t.Log("MOCK negative control detected broken concurrent identical receipt")
}

func TestSetup429DefaultDoesNotRetry(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		mu.Unlock()
		w.Header().Set("Retry-After", "0")
		apiError(w, http.StatusTooManyRequests, "RATE_LIMITED")
	}))
	defer s.Close()
	c := mockConfig(s, 2, false)
	r, e := run(context.Background(), c)
	if e == nil || r.SetupWorkers != 2 || r.SetupErrors != 4 || r.SetupRateLimited != 4 || r.SetupRetried != 0 || r.Requests != 0 || r.Errors != 0 || len(r.SetupFailures) != 4 || attempts != 4 {
		t.Fatalf("setup rate limiting unexpectedly masked: %+v attempts=%d err=%v", r, attempts, e)
	}
	t.Log("MOCK 429 default: all four provisioning attempts fail; zero retries/gameplay requests; setup errors separate")
}

func TestSetup429HonorsRetryAfterAndDoesNotDuplicate(t *testing.T) {
	peer := mockPeer(false)
	var mu sync.Mutex
	calls := map[string]int{}
	first429 := time.Time{}
	retriedAt := time.Time{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/register" || r.URL.Path == "/api/v1/auth/login" {
			raw, e := io.ReadAll(r.Body)
			if e != nil {
				t.Error(e)
				return
			}
			r.Body.Close()
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
			var b struct{ Username string }
			if json.Unmarshal(raw, &b) != nil {
				t.Error("bad auth body")
				return
			}
			key := r.URL.Path + ":" + b.Username
			mu.Lock()
			calls[key]++
			// Gate each register and login exactly once, without forwarding that
			// unsuccessful attempt to the peer that can mutate account storage.
			count := calls[key]
			header := "0"
			if first429.IsZero() && count == 1 {
				first429 = time.Now()
				header = "1"
				calls["delayed-key-marker"] = 1
				calls["delayed-"+key] = 1
			}
			if count == 2 && calls["delayed-"+key] == 1 {
				retriedAt = time.Now()
			}
			mu.Unlock()
			if count == 1 {
				w.Header().Set("Retry-After", header)
				apiError(w, http.StatusTooManyRequests, "RATE_LIMITED")
				return
			}
		}
		peer.ServeHTTP(w, r)
	})
	s := httptest.NewServer(h)
	defer s.Close()
	c := mockConfig(s, 2, false)
	c.SetupRetries = 1
	r, e := run(context.Background(), c)
	if e != nil || r.SetupErrors != 0 || r.SetupRateLimited != 8 || r.SetupRetried != 8 || r.Requests != 4 || r.SetupAccounts != 4 {
		t.Fatalf("retry accounting %+v %v", r, e)
	}
	if retriedAt.Sub(first429) < 950*time.Millisecond {
		t.Fatalf("Retry-After violated: %v", retriedAt.Sub(first429))
	}
	if len(peer.Users) != 4 {
		t.Fatal("duplicate mutation", len(peer.Users))
	}
	for k, n := range calls {
		if strings.HasPrefix(k, "/api/v1/") && n != 2 {
			t.Fatal("unexpected retry count", n)
		}
	}
	t.Logf("MOCK setup retry: %d rate limited, %d retried; one server delay respected (%v); %d actual fresh accounts, %d gameplay GETs", r.SetupRateLimited, r.SetupRetried, retriedAt.Sub(first429), len(peer.Users), r.Requests)
}

func TestSetupRetryDelayParsingAndCommandNoRetry(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, row := range []struct {
		header string
		want   time.Duration
		bad    bool
	}{
		{"", 250 * time.Millisecond, false}, {"0", 0, false}, {"2", 2 * time.Second, false}, {now.Add(time.Second).Format(http.TimeFormat), time.Second, false}, {now.Add(-time.Second).Format(http.TimeFormat), 0, false},
		{"31", 0, true}, {"garbage", 0, true}, {"-1", 0, true},
	} {
		d, e := setupRateLimitDelay(row.header, now, 250*time.Millisecond, 30*time.Second)
		if (e != nil) != row.bad || (!row.bad && d != row.want) {
			t.Fatal(row, d, e)
		}
	}
	var calls int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "0")
		apiError(w, 429, "RATE_LIMITED")
	}))
	defer s.Close()
	cfg := mockConfig(s, 2, true)
	cfg.SetupRetries = 5
	c, e := newClient(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.http.CloseIdleConnections()
	res, e := c.post(context.Background(), Account{Token: "synthetic"}, commandBody(reqID(), 1, cfg.CommandType, cfg.Payload))
	if e != nil || res.Status != 429 || calls != 1 || c.setup429.Load() != 0 || c.setupRetry.Load() != 0 {
		t.Fatal("command incorrectly retried", calls, res.Status, e)
	}
	t.Log("MOCK setup Retry-After valid/expired/date/delta and malformed/over-budget fail closed; rate-limited gameplay write sends exactly once")
}
