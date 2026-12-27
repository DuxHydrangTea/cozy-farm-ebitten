// Package client implements the native MMO HTTP transport. It does not
// persist tokens, mutate a farm, or import local/offline save files.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// 16 MiB snapshot plus bounded envelope overhead.
	maxResponse    = 17 << 20
	requestTimeout = 20 * time.Second
)

type Account struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}
type Auth struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	Account          Account   `json:"account"`
	FarmID           string    `json:"farm_id"`
}
type Profile struct {
	Account      Account `json:"account"`
	FarmID       string  `json:"farm_id"`
	AppearanceID string  `json:"appearance_id"`
}
type Farm struct {
	FarmID          string          `json:"farm_id"`
	SchemaVersion   int             `json:"schema_version"`
	Revision        int64           `json:"revision"`
	ServerTime      time.Time       `json:"server_time"`
	LastSimulatedAt time.Time       `json:"last_simulated_at"`
	Snapshot        json.RawMessage `json:"snapshot"`
}

// API is deliberately small. M2 authoritative commands and town sockets
// will extend the client through their own adapters, not local save writes.
type API interface {
	Register(context.Context, string, string) (Auth, error)
	Login(context.Context, string, string) (Auth, error)
	Refresh(context.Context, string) (Auth, error)
	Logout(context.Context, Auth) error
	Me(context.Context, string) (Profile, error)
	Farm(context.Context, string) (Farm, error)
}

type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string { return fmt.Sprintf("MMO HTTP %d (%s)", e.Status, e.Code) }
func IsUnauthenticated(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

var ErrTransport = errors.New("MMO transport unavailable")
var ErrResponse = errors.New("MMO invalid server response")
var ErrIdentity = errors.New("MMO account/farm identity mismatch")

type HTTP struct {
	base *url.URL
	http *http.Client
}

// New permits unencrypted connections only to loopback development servers.
// The runtime never follows redirects, especially with a credential body.
func New(raw string) (*HTTP, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.Opaque != "" {
		return nil, errors.New("invalid MMO server URL")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback())) {
		return nil, errors.New("MMO requires HTTPS except local development")
	}
	// Local loopback requests must not accidentally use an environment proxy.
	t := http.DefaultTransport.(*http.Transport).Clone()
	if strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback() {
		t.Proxy = nil
	}
	return &HTTP{base: u, http: &http.Client{Transport: t, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (h *HTTP) request(ctx context.Context, method, path, token string, body, out any) error {
	u := *h.base
	u.Path = "/api/v1" + path
	var data io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return ErrResponse
		}
		data = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, u.String(), data)
	if e != nil {
		return ErrTransport
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := h.http.Do(req)
	if e != nil {
		return ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var env struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		// Expose only the stable error code. Never display/log arbitrary remote
		// messages, headers, or secret-bearing request/response bodies.
		data, _ := io.ReadAll(io.LimitReader(res.Body, 8193))
		code := "HTTP_ERROR"
		if len(data) <= 8192 && json.Unmarshal(data, &env) == nil {
			switch env.Error.Code {
			case "UNAUTHENTICATED", "FORBIDDEN", "STALE_REVISION", "REQUEST_CONFLICT", "INVALID_ACTION", "BAG_FULL", "CHANNEL_FULL", "INVALID_CREDENTIALS", "USERNAME_TAKEN", "INVALID_REQUEST", "INVALID_JSON", "REQUEST_TOO_LARGE", "UNAVAILABLE", "RATE_LIMITED", "NOT_FOUND", "INTERNAL":
				code = env.Error.Code
			}
		}
		return &Error{res.StatusCode, code}
	}
	if out == nil {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if e != nil || len(b) > maxResponse || json.Unmarshal(b, out) != nil {
		return ErrResponse
	}
	return nil
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}
type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func validAuth(a Auth) bool {
	return a.Account.ID != "" && a.Account.Username != "" && a.FarmID != "" && a.AccessToken != "" && a.RefreshToken != "" && !a.AccessExpiresAt.IsZero() && !a.RefreshExpiresAt.IsZero() && a.AccessExpiresAt.Before(a.RefreshExpiresAt)
}
func (h *HTTP) auth(ctx context.Context, path string, body any) (Auth, error) {
	var a Auth
	if e := h.request(ctx, http.MethodPost, path, "", body, &a); e != nil {
		return Auth{}, e
	}
	if !validAuth(a) {
		return Auth{}, ErrResponse
	}
	return a, nil
}
func (h *HTTP) Register(ctx context.Context, username, password string) (Auth, error) {
	return h.auth(ctx, "/auth/register", credentials{username, password})
}
func (h *HTTP) Login(ctx context.Context, username, password string) (Auth, error) {
	return h.auth(ctx, "/auth/login", credentials{username, password})
}
func (h *HTTP) Refresh(ctx context.Context, token string) (Auth, error) {
	return h.auth(ctx, "/auth/refresh", refreshRequest{token})
}
func (h *HTTP) Logout(ctx context.Context, a Auth) error {
	err := h.request(ctx, http.MethodPost, "/auth/logout", a.AccessToken, nil, nil)
	if !IsUnauthenticated(err) {
		return err
	}
	b, err := h.Refresh(ctx, a.RefreshToken)
	if err != nil {
		return err
	}
	if b.Account != a.Account || b.FarmID != a.FarmID {
		return ErrIdentity
	}
	return h.request(ctx, http.MethodPost, "/auth/logout", b.AccessToken, nil, nil)
}
func (h *HTTP) Me(ctx context.Context, token string) (Profile, error) {
	var p Profile
	if e := h.request(ctx, http.MethodGet, "/me", token, nil, &p); e != nil {
		return p, e
	}
	if p.Account.ID == "" || p.Account.Username == "" || p.FarmID == "" || p.AppearanceID == "" {
		return Profile{}, ErrResponse
	}
	return p, nil
}
func (h *HTTP) Farm(ctx context.Context, token string) (Farm, error) {
	var f Farm
	if e := h.request(ctx, http.MethodGet, "/farm", token, nil, &f); e != nil {
		return f, e
	}
	raw := bytes.TrimSpace(f.Snapshot)
	if f.FarmID == "" || f.SchemaVersion <= 0 || f.Revision < 0 || f.ServerTime.IsZero() || f.LastSimulatedAt.IsZero() || len(raw) == 0 || raw[0] != '{' {
		return Farm{}, ErrResponse
	}
	return f, nil
}

// Fetch checks the authenticated identity before exposing a snapshot. A
// refresh occurs at most once, only for 401 on a read. A failed rotation
// cannot silently reuse an unknown/rotated token: caller must log in again.
type Loaded struct {
	Profile Profile
	Farm    Farm
}

func Fetch(ctx context.Context, api API, a Auth) (Auth, Loaded, error) {
	if !validAuth(a) {
		return Auth{}, Loaded{}, ErrResponse
	}
	fetch := func(a Auth) (Loaded, error) {
		p, e := api.Me(ctx, a.AccessToken)
		if e != nil {
			return Loaded{}, e
		}
		if p.Account.ID != a.Account.ID || p.Account.Username != a.Account.Username || p.FarmID != a.FarmID {
			return Loaded{}, ErrIdentity
		}
		f, e := api.Farm(ctx, a.AccessToken)
		if e != nil {
			return Loaded{}, e
		}
		if f.FarmID != p.FarmID {
			return Loaded{}, ErrIdentity
		}
		return Loaded{p, f}, nil
	}
	v, e := fetch(a)
	if errors.Is(e, ErrIdentity) {
		return Auth{}, Loaded{}, e
	}
	if !IsUnauthenticated(e) {
		return a, v, e
	}
	b, e := api.Refresh(ctx, a.RefreshToken)
	if e != nil {
		return Auth{}, Loaded{}, e
	}
	if !validAuth(b) || b.Account != a.Account || b.FarmID != a.FarmID {
		return Auth{}, Loaded{}, ErrIdentity
	}
	v, e = fetch(b)
	if IsUnauthenticated(e) || errors.Is(e, ErrIdentity) {
		return Auth{}, Loaded{}, e
	}
	return b, v, e
}
