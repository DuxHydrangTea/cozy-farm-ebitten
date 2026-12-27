// Local-only HTTP contract and concurrency probe. Never use player accounts or live services.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	Base, RegisterPath, LoginPath, MePath, FarmPath, CommandPath                       string
	RegisterMethod, LoginMethod, CommandMethod                                         string
	IdentityField, PasswordField, TokenPath, MeIDPath, FarmOwnerPath, FarmRevisionPath string
	FarmSnapshotPath, CommandRevisionPath, ErrorPath, ErrorCodePath, ErrorMessagePath  string
	CommandType, IdempotencyCode, StaleCode, OwnershipCode                             string
	Payload, ConflictPayload                                                           json.RawMessage
	IdempotencyStatus, StaleStatus, AuthStatus                                         int
	Clients, Rounds, SetupWorkers, SetupRetries                                        int
	Timeout, Interval, SetupRetryDelay, SetupRetryMaxWait, SetupRequestInterval        time.Duration
	CheckRefresh                                                                       bool
	PacedCommandRate                                                                   int
	PacedFarmGETInterval                                                               time.Duration
	// Test-only observer of actual monotonic setup gate claims, never HTTP arrival.
	setupAdmissionHook func(time.Time)
}

func defaults() Config {
	return Config{
		RegisterPath: "/api/v1/auth/register", LoginPath: "/api/v1/auth/login", MePath: "/api/v1/me", FarmPath: "/api/v1/farm", CommandPath: "/api/v1/farm/commands",
		RegisterMethod: "POST", LoginMethod: "POST", CommandMethod: "POST",
		IdentityField: "username", PasswordField: "password", TokenPath: "access_token", MeIDPath: "account.id", FarmOwnerPath: "farm_id", FarmRevisionPath: "revision", FarmSnapshotPath: "snapshot", CommandRevisionPath: "revision",
		ErrorPath: "error", ErrorCodePath: "code", ErrorMessagePath: "message", IdempotencyStatus: 409, StaleStatus: 409, AuthStatus: 401, IdempotencyCode: "REQUEST_CONFLICT", StaleCode: "STALE_REVISION",
		Clients: 50, Rounds: 1, Timeout: 30 * time.Second, Interval: time.Second, SetupWorkers: 2, SetupRetries: 0, SetupRetryDelay: time.Second, SetupRetryMaxWait: 30 * time.Second,
	}
}

type Client struct {
	cfg                  Config
	http                 *http.Client
	origin               string
	setup429, setupRetry atomic.Int64
	setupPaceMu          sync.Mutex
	setupNext            time.Time
}
type Response struct {
	Status     int
	Node       any
	Raw        []byte
	Dur        time.Duration
	RetryAfter string
}
type Account struct{ Name, Password, Token, ID, FarmID, Refresh string }
type Farm struct {
	Owner    string
	Revision uint64
	Snapshot map[string]any
}
type Command struct {
	RequestID        string          `json:"request_id"`
	ExpectedRevision uint64          `json:"expected_revision"`
	Type             string          `json:"type"`
	Payload          json.RawMessage `json:"payload"`
}

func localURL(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil {
		return "", errors.New("invalid local base URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("base URL must use HTTP(S)")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("base must be a bare origin, no credentials/query/path")
	}
	h := u.Hostname()
	if h != "localhost" {
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() {
			return "", errors.New("only explicit loopback localhost/127.x/[::1] permitted")
		}
	}
	if u.Port() == "" {
		return "", errors.New("explicit local dev port required")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
func newClient(c Config) (*Client, error) {
	origin, e := localURL(c.Base)
	if e != nil {
		return nil, e
	}
	for _, p := range []string{c.RegisterPath, c.LoginPath, c.MePath, c.FarmPath, c.CommandPath} {
		if !strings.HasPrefix(p, "/api/v1/") || strings.ContainsAny(p, "?#\\") || strings.Contains(p, "//") || strings.Contains(p, "..") {
			return nil, errors.New("only absolute /api/v1/... paths allowed")
		}
	}
	if c.CommandType != "" && (!validObject(c.Payload) || !validObject(c.ConflictPayload) || jsonEqual(c.Payload, c.ConflictPayload)) {
		return nil, errors.New("explicit mutating command type, valid JSON object payload and different conflict payload required")
	}
	if c.CommandType == "" && (len(c.Payload) > 0 || len(c.ConflictPayload) > 0) {
		return nil, errors.New("payloads require explicit command type")
	}
	if c.SetupRequestInterval < 0 || c.SetupRequestInterval > time.Minute {
		return nil, errors.New("setup request interval must be 0..1m")
	}
	if c.SetupWorkers < 1 || c.SetupWorkers > 8 || c.SetupRetries < 0 || c.SetupRetries > 5 || c.SetupRetryDelay <= 0 || c.SetupRetryMaxWait < c.SetupRetryDelay || c.SetupRetryMaxWait > time.Minute {
		return nil, errors.New("setup workers 1..8, retries 0..5, positive fallback delay <= max wait <=1m required")
	}
	if c.Clients < 2 || c.Clients > 100 || c.Rounds < 1 || c.Rounds > 20 || c.Timeout <= 0 || c.Interval < 0 {
		return nil, errors.New("clients 2..100, rounds 1..20, positive timeout required")
	}
	if e := c.validatePaced(); e != nil {
		return nil, e
	}
	transport := &http.Transport{
		Proxy: nil, MaxIdleConns: 200, MaxIdleConnsPerHost: 100, MaxConnsPerHost: 120, IdleConnTimeout: 30 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, e := net.SplitHostPort(addr)
			if e != nil {
				return nil, e
			}
			// Do not trust host resolution; localhost is pinned to loopback. No proxies.
			if host == "localhost" {
				host = "127.0.0.1"
			}
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				return nil, errors.New("blocked non-loopback dial")
			}
			return (&net.Dialer{Timeout: c.Timeout}).DialContext(ctx, network, net.JoinHostPort(host, port))
		},
	}
	hc := &http.Client{Transport: transport, Timeout: c.Timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error { return errors.New("redirect blocked") }}
	return &Client{cfg: c, http: hc, origin: origin}, nil
}

func validObject(b []byte) bool {
	var m map[string]any
	return json.Unmarshal(b, &m) == nil && m != nil
}
func decode(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var n any
	if e := d.Decode(&n); e != nil {
		return nil, e
	}
	var x any
	if e := d.Decode(&x); e != io.EOF {
		return nil, errors.New("multiple/invalid JSON values")
	}
	return n, nil
}
func jsonEqual(a, b []byte) bool {
	x, e := decode(a)
	y, f := decode(b)
	if e != nil || f != nil {
		return false
	}
	m, _ := json.Marshal(x)
	n, _ := json.Marshal(y)
	return bytes.Equal(m, n)
}
func lookup(n any, p string) (any, bool) {
	if p == "" {
		return n, true
	}
	for _, k := range strings.Split(p, ".") {
		m, ok := n.(map[string]any)
		if !ok {
			return nil, false
		}
		n, ok = m[k]
		if !ok {
			return nil, false
		}
	}
	return n, true
}
func str(n any, p string) (string, error) {
	v, ok := lookup(n, p)
	if !ok {
		return "", fmt.Errorf("missing field: %s", p)
	}
	switch x := v.(type) {
	case string:
		if x != "" {
			return x, nil
		}
	case json.Number:
		return string(x), nil
	}
	return "", fmt.Errorf("expected nonempty scalar field: %s", p)
}
func rev(n any, p string) (uint64, error) {
	s, e := str(n, p)
	if e != nil {
		return 0, e
	}
	v, e := strconv.ParseUint(s, 10, 64)
	if e != nil {
		return 0, fmt.Errorf("invalid revision field %s", p)
	}
	return v, nil
}
func obj(n any, p string) (map[string]any, error) {
	v, ok := lookup(n, p)
	m, ok2 := v.(map[string]any)
	if !ok || !ok2 || m == nil {
		return nil, fmt.Errorf("expected object field %s", p)
	}
	return m, nil
}
func reqID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic("crypto/rand unavailable")
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func rng() string {
	var b [12]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic("crypto/rand unavailable")
	}
	return hex.EncodeToString(b[:])
}

func (c *Client) request(ctx context.Context, method, path, token string, b []byte) (Response, error) {
	req, e := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(b))
	if e != nil {
		return Response{}, e
	}
	req.Header.Set("Accept", "application/json")
	if b != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	ts := time.Now()
	res, e := c.http.Do(req)
	dur := time.Since(ts)
	if e != nil {
		return Response{Dur: dur}, fmt.Errorf("%s %s transport failed: %w", method, path, e)
	}
	defer res.Body.Close()
	// Explicit bounded response. No auth/token/payload/body dumps in errors.
	raw, e := io.ReadAll(io.LimitReader(res.Body, 16*1024*1024+1))
	dur = time.Since(ts)
	if e != nil || len(raw) > 16*1024*1024 {
		return Response{Status: res.StatusCode, Dur: dur}, fmt.Errorf("%s %s read/size error", method, path)
	}
	n, e := decode(raw)
	if e != nil {
		return Response{Status: res.StatusCode, Dur: dur}, fmt.Errorf("%s %s HTTP %d expected JSON", method, path, res.StatusCode)
	}
	return Response{Status: res.StatusCode, Node: n, Raw: raw, Dur: dur, RetryAfter: res.Header.Get("Retry-After")}, nil
}
func success(r Response) bool { return r.Status >= 200 && r.Status < 300 }
func (c *Client) expectError(r Response, status int, code string) error {
	if r.Status != status {
		return fmt.Errorf("expected HTTP %d got %d", status, r.Status)
	}
	er, e := obj(r.Node, c.cfg.ErrorPath)
	if e != nil {
		return e
	}
	actual, e := str(er, c.cfg.ErrorCodePath)
	if e != nil {
		return e
	}
	if code != "" && actual != code {
		return fmt.Errorf("unexpected error code (expected %s)", code)
	}
	if _, e = str(er, c.cfg.ErrorMessagePath); e != nil {
		return e
	}
	return nil
}

// setupRateLimitDelay accepts standard delta-seconds or HTTP-date. Never shorten
// a server-specified wait to fit our local budget; fail the setup instead.
func setupRateLimitDelay(value string, now time.Time, fallback, maxWait time.Duration) (time.Duration, error) {
	if value == "" {
		return fallback, nil
	}
	if n, e := strconv.ParseInt(strings.TrimSpace(value), 10, 64); e == nil && n >= 0 {
		if n > int64(maxWait/time.Second) {
			return 0, errors.New("Retry-After exceeds setup wait budget")
		}
		d := time.Duration(n) * time.Second
		if d > maxWait {
			return 0, errors.New("Retry-After exceeds setup wait budget")
		}
		return d, nil
	}
	if when, e := http.ParseTime(value); e == nil {
		d := when.Sub(now)
		if d < 0 {
			d = 0
		}
		if d > maxWait {
			return 0, errors.New("Retry-After exceeds setup wait budget")
		}
		return d, nil
	}
	return 0, errors.New("invalid Retry-After on provisioning rate limit")
}

// Global admission-rate gate for provisioning only. A late waking worker does
// not spend an expired reservation or catch up with a burst. Wait outside mutex,
// then claim the next actual slot. Cancellation before claiming starts no new
// request. Claim spacing is not a guarantee of network/server arrival spacing.
func (c *Client) waitSetupSlot(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.cfg.SetupRequestInterval == 0 {
			return nil
		}
		c.setupPaceMu.Lock()
		if err := ctx.Err(); err != nil {
			c.setupPaceMu.Unlock()
			return err
		}
		now := time.Now()
		wait := c.setupNext.Sub(now)
		if wait <= 0 {
			c.setupNext = now.Add(c.cfg.SetupRequestInterval)
			if hook := c.cfg.setupAdmissionHook; hook != nil {
				hook(now)
			}
			c.setupPaceMu.Unlock()
			return nil
		}
		c.setupPaceMu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Only login/register provisioning may be retried and only explicit HTTP 429.
// Never retry transport ambiguity, unsuccessful JSON parsing, or a successful mutation.
func (c *Client) setupRequest(ctx context.Context, method, path string, b []byte) (Response, error) {
	for attempt := 0; ; attempt++ {
		if e := c.waitSetupSlot(ctx); e != nil {
			return Response{}, e
		}
		r, e := c.request(ctx, method, path, "", b)
		if e != nil {
			return r, e
		}
		if r.Status != http.StatusTooManyRequests {
			return r, nil
		}
		c.setup429.Add(1)
		if attempt >= c.cfg.SetupRetries {
			return r, nil
		}
		wait, e := setupRateLimitDelay(r.RetryAfter, time.Now(), c.cfg.SetupRetryDelay, c.cfg.SetupRetryMaxWait)
		if e != nil {
			return r, e
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return r, ctx.Err()
		case <-timer.C:
		}
		c.setupRetry.Add(1)
	}
}

func (c *Client) registerLogin(ctx context.Context, prefix string, i int) (Account, error) {
	a := Account{Name: fmt.Sprintf("qa_%s_%d", prefix, i), Password: "Q@" + rng() + "s9"}
	b, _ := json.Marshal(map[string]string{c.cfg.IdentityField: a.Name, c.cfg.PasswordField: a.Password})
	r, e := c.setupRequest(ctx, c.cfg.RegisterMethod, c.cfg.RegisterPath, b)
	if e != nil {
		return a, e
	}
	if !success(r) {
		return a, fmt.Errorf("register HTTP %d", r.Status)
	}
	// Register success alone is not authentication. Independently login using generated credentials.
	r, e = c.setupRequest(ctx, c.cfg.LoginMethod, c.cfg.LoginPath, b)
	if e != nil {
		return a, e
	}
	if !success(r) {
		return a, fmt.Errorf("login HTTP %d", r.Status)
	}
	a.Token, e = str(r.Node, c.cfg.TokenPath)
	if e != nil {
		return a, e
	}
	if _, e = str(r.Node, "access_expires_at"); e != nil {
		return a, e
	}
	a.Refresh, e = str(r.Node, "refresh_token")
	if e != nil {
		return a, e
	}
	if _, e = str(r.Node, "refresh_expires_at"); e != nil {
		return a, e
	}
	a.ID, e = str(r.Node, c.cfg.MeIDPath)
	if e != nil {
		return a, e
	}
	a.FarmID, e = str(r.Node, c.cfg.FarmOwnerPath)
	if e != nil {
		return a, e
	}
	// Discard password immediately; never log account names or tokens.
	a.Password = ""
	if e = c.me(ctx, &a); e != nil {
		return a, e
	}
	return a, nil
}
func (c *Client) me(ctx context.Context, a *Account) error {
	r, e := c.request(ctx, "GET", c.cfg.MePath, a.Token, nil)
	if e != nil {
		return e
	}
	if !success(r) {
		return fmt.Errorf("me HTTP %d", r.Status)
	}
	id, e := str(r.Node, c.cfg.MeIDPath)
	if e != nil {
		return e
	}
	if a.ID != "" && a.ID != id {
		return errors.New("authenticated identity changed")
	}
	a.ID = id
	farm, e := str(r.Node, c.cfg.FarmOwnerPath)
	if e != nil {
		return e
	}
	if a.FarmID != "" && farm != a.FarmID {
		return errors.New("authenticated farm changed")
	}
	a.FarmID = farm
	return nil
}
func (c *Client) farm(ctx context.Context, a Account) (Farm, Response, error) {
	r, e := c.request(ctx, "GET", c.cfg.FarmPath, a.Token, nil)
	if e != nil {
		return Farm{}, r, e
	}
	if !success(r) {
		return Farm{}, r, fmt.Errorf("farm HTTP %d", r.Status)
	}
	owner, e := str(r.Node, c.cfg.FarmOwnerPath)
	if e != nil {
		return Farm{}, r, e
	}
	if owner != a.FarmID {
		return Farm{}, r, errors.New("farm ownership mismatch")
	}
	v, e := rev(r.Node, c.cfg.FarmRevisionPath)
	if e != nil {
		return Farm{}, r, e
	}
	if _, e = rev(r.Node, "schema_version"); e != nil {
		return Farm{}, r, e
	}
	for _, key := range []string{"server_time", "last_simulated_at"} {
		if _, e = str(r.Node, key); e != nil {
			return Farm{}, r, e
		}
	}
	s, e := obj(r.Node, c.cfg.FarmSnapshotPath)
	return Farm{Owner: owner, Revision: v, Snapshot: s}, r, e
}
func commandBody(id string, revision uint64, kind string, p json.RawMessage) []byte {
	b, e := json.Marshal(Command{id, revision, kind, p})
	if e != nil {
		panic(e)
	}
	return b
}
func (c *Client) post(ctx context.Context, a Account, b []byte) (Response, error) {
	return c.request(ctx, c.cfg.CommandMethod, c.cfg.CommandPath, a.Token, b)
}
func (c *Client) checkCommit(res Response, before uint64) error {
	if !success(res) {
		return fmt.Errorf("command HTTP %d", res.Status)
	}
	v, e := rev(res.Node, c.cfg.CommandRevisionPath)
	if e != nil {
		return e
	}
	if _, e = str(res.Node, "server_time"); e != nil {
		return e
	}
	if _, ok := lookup(res.Node, "result"); !ok {
		return errors.New("missing command result")
	}
	if before == math.MaxUint64 || v != before+1 {
		return fmt.Errorf("expected one revision increment: %d→%d", before, v)
	}
	return nil
}

// Concurrent requests share a start barrier; each runs on the same owner's token.
func (c *Client) concurrentPair(ctx context.Context, a Account, first, second []byte) ([2]Response, error) {
	var out [2]Response
	var es [2]error
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, body := range [][]byte{first, second} {
		wg.Add(1)
		go func(i int, body []byte) { defer wg.Done(); <-start; out[i], es[i] = c.post(ctx, a, body) }(i, body)
	}
	close(start)
	wg.Wait()
	if es[0] != nil {
		return out, es[0]
	}
	return out, es[1]
}
func (c *Client) concurrentContract(ctx context.Context, a, b Account) error {
	before, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	body := commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload)
	pair, e := c.concurrentPair(ctx, a, body, body)
	if e != nil {
		return e
	}
	if e = c.checkCommit(pair[0], before.Revision); e != nil {
		return fmt.Errorf("concurrent identical first: %w", e)
	}
	if !success(pair[1]) || !bytes.Equal(pair[0].Raw, pair[1].Raw) {
		return errors.New("concurrent identical request did not replay same receipt")
	}
	after, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	if after.Revision != before.Revision+1 {
		return errors.New("concurrent identical committed more/less than once")
	}
	before, _, e = c.farm(ctx, b)
	if e != nil {
		return e
	}
	pair, e = c.concurrentPair(ctx, b, commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload), commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload))
	if e != nil {
		return e
	}
	winners := 0
	stale := 0
	for _, r := range pair {
		if success(r) {
			if e = c.checkCommit(r, before.Revision); e != nil {
				return e
			}
			winners++
		} else {
			if e = c.expectError(r, c.cfg.StaleStatus, c.cfg.StaleCode); e != nil {
				return fmt.Errorf("concurrent distinct id: %w", e)
			}
			stale++
		}
	}
	if winners != 1 || stale != 1 {
		return errors.New("concurrent different ids did not yield exactly one success and one stale")
	}
	after, _, e = c.farm(ctx, b)
	if e != nil {
		return e
	}
	if after.Revision != before.Revision+1 {
		return errors.New("concurrent different ids did not commit exactly once")
	}
	return nil
}
func (c *Client) contract(ctx context.Context, a, b Account) error {
	if a.Token == b.Token || a.ID == b.ID || a.FarmID == b.FarmID {
		return errors.New("accounts not distinct")
	}
	for _, path := range []string{c.cfg.MePath, c.cfg.FarmPath} {
		r, e := c.request(ctx, "GET", path, "", nil)
		if e != nil {
			return e
		}
		if e = c.expectError(r, c.cfg.AuthStatus, "UNAUTHENTICATED"); e != nil {
			return fmt.Errorf("anonymous GET %s: %w", path, e)
		}
	}
	before, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	other, _, e := c.farm(ctx, b)
	if e != nil {
		return e
	}
	if c.cfg.CommandType == "" {
		return nil
	}
	id := reqID()
	body := commandBody(id, before.Revision, c.cfg.CommandType, c.cfg.Payload)
	r, e := c.post(ctx, Account{}, body)
	if e != nil {
		return e
	}
	if e = c.expectError(r, c.cfg.AuthStatus, "UNAUTHENTICATED"); e != nil {
		return fmt.Errorf("anonymous command: %w", e)
	}
	r, e = c.post(ctx, a, body)
	if e != nil {
		return e
	}
	if e = c.checkCommit(r, before.Revision); e != nil {
		return e
	}
	current, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	if current.Revision != before.Revision+1 {
		return errors.New("durable farm revision did not advance exactly once")
	}
	if c.cfg.CheckRefresh {
		rb, _ := json.Marshal(map[string]string{"refresh_token": a.Refresh})
		rr, e := c.request(ctx, "POST", "/api/v1/auth/refresh", "", rb)
		if e != nil {
			return e
		}
		if !success(rr) {
			return fmt.Errorf("refresh HTTP %d", rr.Status)
		}
		tok, e := str(rr.Node, c.cfg.TokenPath)
		if e != nil {
			return e
		}
		if tok == a.Token {
			return errors.New("refresh did not issue new access token")
		}
		a.Token = tok
		if _, e = str(rr.Node, "refresh_token"); e != nil {
			return e
		}
		if e = c.me(ctx, &a); e != nil {
			return e
		}
	}
	again, e := c.post(ctx, a, body)
	if e != nil {
		return e
	}
	if !success(again) || !bytes.Equal(r.Raw, again.Raw) {
		return errors.New("identical request id/body did not replay byte-identical success")
	}
	conf := commandBody(id, before.Revision, c.cfg.CommandType, c.cfg.ConflictPayload)
	r, e = c.post(ctx, a, conf)
	if e != nil {
		return e
	}
	if e = c.expectError(r, c.cfg.IdempotencyStatus, c.cfg.IdempotencyCode); e != nil {
		return fmt.Errorf("conflicting same id: %w", e)
	}
	r, e = c.post(ctx, a, commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload))
	if e != nil {
		return e
	}
	if e = c.expectError(r, c.cfg.StaleStatus, c.cfg.StaleCode); e != nil {
		return fmt.Errorf("stale different id: %w", e)
	}
	after, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	if after.Revision != current.Revision {
		return errors.New("duplicate/conflict/stale also advanced farm revision")
	}
	otherAfter, _, e := c.farm(ctx, b)
	if e != nil {
		return e
	}
	if otherAfter.Revision != other.Revision {
		return errors.New("A command mutated B farm")
	}
	// A request ID must not be globally scoped across owners. Same ID can independently commit on B.
	otherBody := commandBody(id, other.Revision, c.cfg.CommandType, c.cfg.Payload)
	r, e = c.post(ctx, b, otherBody)
	if e != nil {
		return e
	}
	if e = c.checkCommit(r, other.Revision); e != nil {
		return fmt.Errorf("request-id ownership scope: %w", e)
	}
	aFinal, _, e := c.farm(ctx, a)
	if e != nil {
		return e
	}
	if aFinal.Revision != after.Revision {
		return errors.New("B command mutated A farm")
	}
	bFinal, _, e := c.farm(ctx, b)
	if e != nil {
		return e
	}
	if bFinal.Revision != other.Revision+1 {
		return errors.New("B farm revision incorrect")
	}
	return nil
}

type Sample struct {
	Kind   string
	Dur    time.Duration
	Failed bool
}
type Metric struct {
	Kind                       string `json:"kind"`
	Count, Failed              int
	P50MS, P95MS, P99MS, MaxMS float64
}

func percentile(ds []time.Duration, p float64) float64 {
	if len(ds) == 0 {
		return 0
	}
	i := int(math.Ceil(p*float64(len(ds)))) - 1
	if i < 0 {
		i = 0
	}
	return float64(ds[i]) / float64(time.Millisecond)
}
func summarize(samples []Sample) []Metric {
	by := map[string][]time.Duration{}
	fail := map[string]int{}
	for _, s := range samples {
		by[s.Kind] = append(by[s.Kind], s.Dur)
		if s.Failed {
			fail[s.Kind]++
		}
	}
	out := make([]Metric, 0, len(by))
	for k, ds := range by {
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		out = append(out, Metric{k, len(ds), fail[k], percentile(ds, .50), percentile(ds, .95), percentile(ds, .99), percentile(ds, 1)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

type Report struct {
	Paced                                                                                                                 *PacedReport `json:",omitempty"`
	Mode                                                                                                                  string
	Clients, Rounds, Requests, Errors                                                                                     int
	SetupSeconds, LoadSeconds, RequestsPerSecond, SuccessfulRequestsPerSecond, CommandsPerSecond                          float64
	SetupWorkers, SetupAccounts, SetupAccountsPlanned, SetupErrors                                                        int
	SetupRateLimited, SetupRetried                                                                                        int64
	SetupRequestIntervalSeconds                                                                                           float64
	SetupFailures                                                                                                         []string
	ContractPassed, WriteContractPassed, RefreshReplayChecked, ConcurrentContractPassed                                   bool
	MetricsComplete                                                                                                       bool
	ExpectedRequests, ExpectedCommandSamples, SuccessfulCommands                                                          int
	RevisionObservedAccounts, RevisionChangedAccounts, PossibleSyncChangedAccounts                                        int
	ObservedRevisionDeltaSum, ObservedRevisionDeltaMax, ObservedCommandWrites, PossibleSyncDeltaSum, PossibleSyncDeltaMax uint64
	CommandP95TargetMS                                                                                                    float64
	CommandP95TargetMet                                                                                                   *bool
	Metrics                                                                                                               []Metric
	Failures                                                                                                              []string
}

type revisionObservation struct{ initial, final, commands uint64 }

func (c *Client) load(ctx context.Context, accounts []Account) (Report, error) {
	if c.cfg.PacedCommandRate != 0 {
		return c.pacedLoad(ctx, accounts)
	}
	mode := "loopback no client commands; possible sync writes"
	if c.cfg.CommandType != "" {
		mode = "loopback HTTP commands + GET; possible sync writes"
	}
	report := Report{Mode: mode, Clients: len(accounts), Rounds: c.cfg.Rounds}
	samples := make(chan Sample, len(accounts)*(c.cfg.Rounds*4+1))
	observations := make(chan revisionObservation, len(accounts))
	errs := make(chan string, len(accounts))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, a := range accounts {
		wg.Add(1)
		go func(i int, a Account) {
			defer wg.Done()
			<-start
			var initial, last, commands uint64
			haveInitial := false
			observe := func(revision uint64) error {
				if !haveInitial {
					initial = revision
					haveInitial = true
				} else if revision < last {
					return errors.New("farm revision regressed")
				}
				last = revision
				return nil
			}
			// A single-round no-command load still needs two observed revisions.
			// Baseline GET is measured separately, not hidden as a warmup.
			if c.cfg.CommandType == "" {
				f, r, e := c.farm(ctx, a)
				if e == nil {
					e = observe(f.Revision)
				}
				samples <- Sample{"GET /farm baseline", r.Dur, e != nil}
				if e != nil {
					errs <- fmt.Sprintf("client %d baseline farm: %v", i, e)
					return
				}
			}
			for k := 0; k < c.cfg.Rounds; k++ {
				ts := time.Now()
				e := c.me(ctx, &a)
				samples <- Sample{"GET /me", time.Since(ts), e != nil}
				if e != nil {
					errs <- fmt.Sprintf("client %d round %d me: %v", i, k, e)
					return
				}
				before, r, e := c.farm(ctx, a)
				if e == nil {
					e = observe(before.Revision)
				}
				samples <- Sample{"GET /farm", r.Dur, e != nil}
				if e != nil {
					errs <- fmt.Sprintf("client %d round %d farm: %v", i, k, e)
					return
				}
				if c.cfg.CommandType == "" {
					continue
				}
				body := commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload)
				r, e = c.post(ctx, a, body)
				if e == nil {
					e = c.checkCommit(r, before.Revision)
				}
				samples <- Sample{"POST command", r.Dur, e != nil}
				if e != nil {
					errs <- fmt.Sprintf("client %d round %d command: %v", i, k, e)
					return
				}
				commands++
				after, r, e := c.farm(ctx, a)
				if e == nil {
					// GET itself may perform lazy UTC catch-up and advance revisions.
					// The receipt remains exact +1; the subsequent GET must not predate it.
					if after.Revision < before.Revision+1 {
						e = errors.New("durable revision predates receipt")
					} else {
						e = observe(after.Revision)
					}
				}
				samples <- Sample{"GET /farm verify", r.Dur, e != nil}
				if e != nil {
					errs <- fmt.Sprintf("client %d round %d verify: %v", i, k, e)
					return
				}
				if k+1 < c.cfg.Rounds {
					if wait := c.cfg.Interval - time.Since(ts); wait > 0 {
						select {
						case <-ctx.Done():
							errs <- fmt.Sprintf("client %d canceled", i)
							return
						case <-time.After(wait):
						}
					}
				}
			}
			if !haveInitial || last < initial || last-initial < commands {
				errs <- fmt.Sprintf("client %d invalid revision accounting", i)
				return
			}
			observations <- revisionObservation{initial, last, commands}
		}(i, a)
	}
	ts := time.Now()
	close(start)
	wg.Wait()
	report.LoadSeconds = time.Since(ts).Seconds()
	close(samples)
	close(errs)
	close(observations)
	var all []Sample
	for x := range samples {
		all = append(all, x)
		if x.Failed {
			report.Errors++
		}
	}
	for x := range errs {
		report.Failures = append(report.Failures, x)
	}
	report.Requests = len(all)
	report.RequestsPerSecond = float64(len(all)) / report.LoadSeconds
	report.SuccessfulRequestsPerSecond = float64(len(all)-report.Errors) / report.LoadSeconds
	report.Metrics = summarize(all)

	for o := range observations {
		delta := o.final - o.initial
		syncDelta := delta - o.commands
		report.RevisionObservedAccounts++
		if delta > 0 {
			report.RevisionChangedAccounts++
		}
		if syncDelta > 0 {
			report.PossibleSyncChangedAccounts++
		}
		if delta > report.ObservedRevisionDeltaMax {
			report.ObservedRevisionDeltaMax = delta
		}
		if syncDelta > report.PossibleSyncDeltaMax {
			report.PossibleSyncDeltaMax = syncDelta
		}
		if math.MaxUint64-report.ObservedRevisionDeltaSum < delta || math.MaxUint64-report.PossibleSyncDeltaSum < syncDelta || math.MaxUint64-report.ObservedCommandWrites < o.commands {
			report.Failures = append(report.Failures, "revision delta aggregate overflow")
			continue
		}
		report.ObservedRevisionDeltaSum += delta
		report.PossibleSyncDeltaSum += syncDelta
		report.ObservedCommandWrites += o.commands
	}
	expectedRounds := len(accounts) * c.cfg.Rounds
	report.ExpectedRequests = 2*expectedRounds + len(accounts)
	expectedByKind := map[string]int{"GET /me": expectedRounds, "GET /farm": expectedRounds, "GET /farm baseline": len(accounts)}
	if c.cfg.CommandType != "" {
		report.ExpectedRequests = 4 * expectedRounds
		report.ExpectedCommandSamples = expectedRounds
		report.CommandP95TargetMS = 150
		delete(expectedByKind, "GET /farm baseline")
		expectedByKind["POST command"] = expectedRounds
		expectedByKind["GET /farm verify"] = expectedRounds
	}
	complete := report.Errors == 0 && len(report.Failures) == 0 && report.RevisionObservedAccounts == len(accounts) && len(all) == report.ExpectedRequests
	for _, m := range report.Metrics {
		if expectedByKind[m.Kind] != m.Count || m.Failed != 0 {
			complete = false
		}
		delete(expectedByKind, m.Kind)
		if m.Kind == "POST command" {
			report.SuccessfulCommands = m.Count - m.Failed
			report.CommandsPerSecond = float64(report.SuccessfulCommands) / report.LoadSeconds
		}
	}
	if len(expectedByKind) != 0 {
		complete = false
	}
	report.MetricsComplete = complete
	if complete && report.ExpectedCommandSamples > 0 {
		for _, m := range report.Metrics {
			if m.Kind == "POST command" && m.Count == report.ExpectedCommandSamples && m.Failed == 0 {
				ok := m.P95MS < 150
				report.CommandP95TargetMet = &ok
			}
		}
	}
	if !complete {
		return report, errors.New("load contract failures or incomplete requests; metrics diagnostic only")
	}

	return report, nil
}
func run(ctx context.Context, cfg Config) (Report, error) {
	c, e := newClient(cfg)
	if e != nil {
		return Report{}, e
	}
	defer c.http.CloseIdleConnections()
	prefix := rng()[:10]
	start := time.Now()
	contractClients := 2
	if cfg.CommandType != "" {
		contractClients = 4
	}
	accounts := make([]Account, cfg.Clients+contractClients)
	// Bound setup concurrency independently: measure sustained gameplay, not password hashing/register in load window.
	jobs := make(chan int, len(accounts))
	errs := make(chan error, len(accounts))
	var wg sync.WaitGroup
	for worker := 0; worker < min(cfg.SetupWorkers, len(accounts)); worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				a, e := c.registerLogin(ctx, prefix, i)
				if e != nil {
					errs <- fmt.Errorf("setup client %d: %w", i, e)
					continue
				}
				accounts[i] = a
			}
		}()
	}
	for i := range accounts {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	close(errs)
	setupSeconds := time.Since(start).Seconds()
	report := Report{Mode: "actual loopback server", Clients: cfg.Clients, Rounds: cfg.Rounds, SetupSeconds: setupSeconds}
	for e := range errs {
		report.SetupFailures = append(report.SetupFailures, e.Error())
	}
	report.SetupRequestIntervalSeconds = cfg.SetupRequestInterval.Seconds()
	report.SetupWorkers = cfg.SetupWorkers
	report.SetupAccountsPlanned = len(accounts)
	report.SetupErrors = len(report.SetupFailures)
	report.SetupAccounts = report.SetupAccountsPlanned - report.SetupErrors
	report.SetupRateLimited = c.setup429.Load()
	report.SetupRetried = c.setupRetry.Load()
	if report.SetupErrors > 0 {
		return report, errors.New("generated account setup failed")
	}
	seen := map[string]bool{}
	tokens := map[string]bool{}
	farms := map[string]bool{}
	for _, a := range accounts {
		if seen[a.ID] || tokens[a.Token] || farms[a.FarmID] {
			return report, errors.New("duplicate account or token")
		}
		seen[a.ID] = true
		tokens[a.Token] = true
		farms[a.FarmID] = true
	}
	if e = c.contract(ctx, accounts[0], accounts[1]); e != nil {
		report.Failures = append(report.Failures, e.Error())
		return report, fmt.Errorf("contract probe failed: %w", e)
	}
	if cfg.CommandType != "" {
		if e = c.concurrentContract(ctx, accounts[2], accounts[3]); e != nil {
			report.Failures = append(report.Failures, e.Error())
			return report, fmt.Errorf("concurrent contract failed: %w", e)
		}
	}
	report, e = c.load(ctx, accounts[contractClients:])
	report.SetupSeconds = setupSeconds
	report.SetupRequestIntervalSeconds = cfg.SetupRequestInterval.Seconds()
	report.SetupWorkers = cfg.SetupWorkers
	report.SetupAccountsPlanned = len(accounts)
	report.SetupAccounts = len(accounts)
	report.SetupRateLimited = c.setup429.Load()
	report.SetupRetried = c.setupRetry.Load()
	report.ContractPassed = true
	report.WriteContractPassed = cfg.CommandType != ""
	report.RefreshReplayChecked = cfg.CommandType != "" && cfg.CheckRefresh
	report.ConcurrentContractPassed = cfg.CommandType != ""
	return report, e
}
func main() {
	c := defaults()
	var optIn bool
	var payload, conflict string
	flag.IntVar(&c.PacedCommandRate, "paced-command-rate", 0, "optional finite sow schedule: 10, 20 or 50 commands/s, 100 clients and 1 round")
	flag.DurationVar(&c.PacedFarmGETInterval, "paced-farm-get-interval", 0, "optional per-account farm poll gap >=1s in paced mode; no overlap")
	flag.BoolVar(&c.CheckRefresh, "refresh-replay", false, "refresh access token before identical command retry (opt-in)")
	flag.BoolVar(&optIn, "allow-local-dev", false, "explicitly permit creation of disposable QA accounts on loopback dev server")
	flag.StringVar(&c.Base, "base", "", "local dev origin (explicit port; no public host)")
	flag.DurationVar(&c.SetupRequestInterval, "setup-request-interval", c.SetupRequestInterval, "global minimum client admission gap for register/login attempts, including 429 retries; use >=2.1s with default 30/min/IP")
	flag.IntVar(&c.SetupWorkers, "setup-workers", c.SetupWorkers, "account provisioning workers; default 2 matches KDF concurrency")
	flag.IntVar(&c.SetupRetries, "setup-retries", c.SetupRetries, "optional per-register/login 429 retries, default 0, max 5")
	flag.DurationVar(&c.SetupRetryDelay, "setup-retry-delay", c.SetupRetryDelay, "fallback delay only if 429 lacks Retry-After")
	flag.DurationVar(&c.SetupRetryMaxWait, "setup-retry-max-wait", c.SetupRetryMaxWait, "max allowed wait; fail rather than truncate Retry-After")
	flag.IntVar(&c.Clients, "clients", 50, "distinct generated accounts 2..100")
	flag.IntVar(&c.Rounds, "rounds", 1, "commands per account 1..20")
	flag.DurationVar(&c.Timeout, "timeout", 30*time.Second, "per-request timeout")
	flag.DurationVar(&c.Interval, "interval", time.Second, "min interval per write round/account")
	flag.StringVar(&c.RegisterPath, "register-path", c.RegisterPath, "register path")
	flag.StringVar(&c.LoginPath, "login-path", c.LoginPath, "login path")
	flag.StringVar(&c.MePath, "me-path", c.MePath, "identity path")
	flag.StringVar(&c.FarmPath, "farm-path", c.FarmPath, "farm path")
	flag.StringVar(&c.CommandPath, "command-path", c.CommandPath, "command path")
	flag.StringVar(&c.IdentityField, "identity-field", c.IdentityField, "register/login field")
	flag.StringVar(&c.PasswordField, "password-field", c.PasswordField, "register/login password field")
	flag.StringVar(&c.TokenPath, "token-path", c.TokenPath, "login dotted token JSON field")
	flag.StringVar(&c.MeIDPath, "me-id-path", c.MeIDPath, "dotted account identity field")
	flag.StringVar(&c.FarmOwnerPath, "farm-owner-path", c.FarmOwnerPath, "dotted farm owner id field")
	flag.StringVar(&c.FarmRevisionPath, "farm-revision-path", c.FarmRevisionPath, "dotted farm revision field")
	flag.StringVar(&c.FarmSnapshotPath, "farm-snapshot-path", c.FarmSnapshotPath, "dotted farm snapshot object path")
	flag.StringVar(&c.CommandRevisionPath, "command-revision-path", c.CommandRevisionPath, "dotted updated revision")
	flag.StringVar(&c.ErrorPath, "error-path", c.ErrorPath, "dotted error object")
	flag.StringVar(&c.ErrorCodePath, "error-code-path", c.ErrorCodePath, "relative code field")
	flag.StringVar(&c.ErrorMessagePath, "error-message-path", c.ErrorMessagePath, "relative message field")
	flag.IntVar(&c.AuthStatus, "auth-status", c.AuthStatus, "unauthenticated HTTP status")
	flag.IntVar(&c.StaleStatus, "stale-status", c.StaleStatus, "stale revision HTTP status")
	flag.IntVar(&c.IdempotencyStatus, "conflict-status", c.IdempotencyStatus, "same id/different body HTTP status")
	flag.StringVar(&c.StaleCode, "stale-code", c.StaleCode, "expected stale envelope code (optional until contract finalized)")
	flag.StringVar(&c.IdempotencyCode, "conflict-code", c.IdempotencyCode, "expected idempotency envelope code (optional until contract finalized)")
	flag.StringVar(&c.CommandType, "type", "", "confirmed mutating command type (omit for GET-only mode)")
	flag.StringVar(&payload, "payload", "", "confirmed valid JSON command payload (required with -type)")
	flag.StringVar(&conflict, "conflict-payload", "", "different valid JSON object payload (required with -type)")
	flag.Parse()
	if !optIn {
		fmt.Fprintln(os.Stderr, "Refusing to create accounts without -allow-local-dev.")
		os.Exit(2)
	}
	c.Payload = json.RawMessage(payload)
	c.ConflictPayload = json.RawMessage(conflict)
	report, e := run(context.Background(), c)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(report)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
