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
	"os"
	"strings"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

const (
	// 16 MiB snapshot plus bounded envelope overhead.
	maxResponse    = protocol.MaxSnapshotBytes + (1 << 20)
	requestTimeout = 20 * time.Second
)

// Wire DTO aliases keep transport and server protocol in lockstep.
type Account = protocol.Account
type Auth = protocol.AuthResponse
type Profile = protocol.MeResponse
type Farm = protocol.FarmResponse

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
	base       *url.URL
	http       *http.Client
	cadenceV3  bool
	cadenceV31 bool
}

// New permits unencrypted connections only to literal loopback development addresses.
// The runtime never follows redirects, especially with a credential body.
func New(raw string) (*HTTP, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.Opaque != "" {
		return nil, errors.New("invalid MMO server URL")
	}
	ip := net.ParseIP(u.Hostname())
	if strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost") {
		return nil, errors.New("use a literal loopback address for local MMO")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (ip != nil && ip.IsLoopback())) {
		return nil, errors.New("MMO requires HTTPS except local development")
	}
	// Local loopback requests must not accidentally use an environment proxy.
	t := http.DefaultTransport.(*http.Transport).Clone()
	if ip != nil && ip.IsLoopback() {
		t.Proxy = nil
	}
	return &HTTP{base: u, cadenceV3: os.Getenv("COZY_MMO_FARM_WS_V3_CLIENT") == "1", cadenceV31: os.Getenv("COZY_MMO_FARM_WS_V31_CLIENT") == "1", http: &http.Client{Transport: t, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (h *HTTP) request(ctx context.Context, method, path, token string, body, out any) error {
	u := *h.base
	u.Path = path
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
		if _, err := auth.DigestToken(token); err != nil {
			return ErrResponse
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := h.http.Do(req)
	if e != nil {
		return ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// Return only whitelisted stable codes, never remote messages.
		data, _ := io.ReadAll(io.LimitReader(res.Body, 8193))
		code := responseErrorCode(data)
		return &Error{res.StatusCode, code}
	}
	if out == nil {
		return nil
	}
	limit := maxResponseMetadata
	if _, ok := out.(*Farm); ok {
		limit = maxResponse
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if e != nil || len(b) > limit || decodeResponse(b, out) != nil {
		return ErrResponse
	}
	return nil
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
func (h *HTTP) authUsername(ctx context.Context, path, username, password string) (Auth, error) {
	want, err := auth.NormalizeUsername(username)
	if err != nil {
		return Auth{}, ErrResponse
	}
	a, err := h.auth(ctx, path, protocol.RegisterRequest{Username: want, Password: password})
	if err != nil {
		return Auth{}, err
	}
	// The initial login/register response must identify the requested
	// account, not merely agree with its own subsequent /me response. Keep
	// the raw server display name for legacy mixed-case usernames.
	observed, e := auth.NormalizeUsername(a.Account.Username)
	if e != nil || observed != want {
		return Auth{}, ErrIdentity
	}
	return a, nil
}
func (h *HTTP) Register(ctx context.Context, username, password string) (Auth, error) {
	return h.authUsername(ctx, protocol.RouteRegister, username, password)
}
func (h *HTTP) Login(ctx context.Context, username, password string) (Auth, error) {
	return h.authUsername(ctx, protocol.RouteLogin, username, password)
}
func (h *HTTP) Refresh(ctx context.Context, token string) (Auth, error) {
	if _, err := auth.DigestToken(token); err != nil {
		return Auth{}, ErrResponse
	}
	return h.auth(ctx, protocol.RouteRefresh, protocol.RefreshRequest{RefreshToken: token})
}
func (h *HTTP) Logout(ctx context.Context, a Auth) error {
	err := h.request(ctx, http.MethodPost, protocol.RouteLogout, a.AccessToken, nil, nil)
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
	return h.request(ctx, http.MethodPost, protocol.RouteLogout, b.AccessToken, nil, nil)
}
func (h *HTTP) Me(ctx context.Context, token string) (Profile, error) {
	var p Profile
	if e := h.request(ctx, http.MethodGet, protocol.RouteMe, token, nil, &p); e != nil {
		return p, e
	}
	return p, nil
}
func (h *HTTP) Farm(ctx context.Context, token string) (Farm, error) {
	var f Farm
	if e := h.request(ctx, http.MethodGet, protocol.RouteFarm, token, nil, &f); e != nil {
		return f, e
	}

	return f, nil
}

// Fetch checks the authenticated identity before exposing a snapshot. A
// refresh occurs at most once, only for 401 on a read. A failed rotation
// cannot silently reuse an unknown/rotated token: caller must log in again.
type Loaded struct {
	Profile Profile
	Farm    Farm
	// A proof is produced only by a successful full HTTP identity read.
	// It contains no raw access token, is immutable, and cannot be built
	// by desktop callers or a mock API. A profile supplied by a caller is
	// not by itself evidence of an earlier authenticated GET /me.
	profileProof *verifiedProfile
	deltaProof   *verifiedDeltaView
}

type verifiedProfile struct {
	origin  *HTTP
	access  [32]byte
	profile Profile
}

func fetchOwnedProfile(ctx context.Context, api API, a Auth) (Loaded, error) {
	p, e := api.Me(ctx, a.AccessToken)
	if e != nil {
		return Loaded{}, e
	}
	if p.Account != a.Account || p.FarmID != a.FarmID {
		return Loaded{}, ErrIdentity
	}
	f, e := api.Farm(ctx, a.AccessToken)
	if e != nil {
		return Loaded{}, e
	}
	if f.FarmID != p.FarmID {
		return Loaded{}, ErrIdentity
	}
	v := Loaded{Profile: p, Farm: f}
	if h, ok := api.(*HTTP); ok && h != nil && p.AppearanceID == protocol.DefaultAppearanceKey {
		if access, err := auth.DigestToken(a.AccessToken); err == nil {
			v.profileProof = &verifiedProfile{origin: h, access: access, profile: p}
		}
	}
	return v, nil
}

func fetchRefresh(ctx context.Context, api API, a Auth, fetch func(Auth) (Loaded, error)) (Auth, Loaded, error) {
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
	// Rotation always rechecks the profile; never reuse the old proof
	// for a different bearer. One refresh maximum even on a second 401.
	v, e = fetchOwnedProfile(ctx, api, b)
	if IsUnauthenticated(e) || errors.Is(e, ErrIdentity) {
		return Auth{}, Loaded{}, e
	}
	return b, v, e
}

func Fetch(ctx context.Context, api API, a Auth) (Auth, Loaded, error) {
	if !validAuth(a) {
		return Auth{}, Loaded{}, ErrResponse
	}
	return fetchRefresh(ctx, api, a, func(a Auth) (Loaded, error) { return fetchOwnedProfile(ctx, api, a) })
}

// FetchFarmAfterVerifiedProfile is for a subsequent read within the same
// active authenticated desktop session, after the caller has installed the
// previous full result. It still gets a fresh server-owned snapshot. A
// different API, token, owner, profile, or a result from a mock/conditional
// read without a proof falls back to the existing full identity path.
// Callers must apply their usual mode, revision and owner checks at install.
func FetchFarmAfterVerifiedProfile(ctx context.Context, api API, a Auth, prior Loaded) (Auth, Loaded, error) {
	if !validAuth(a) {
		return Auth{}, Loaded{}, ErrResponse
	}
	h, ok := api.(*HTTP)
	proof := prior.profileProof
	access, err := auth.DigestToken(a.AccessToken)
	if !ok || h == nil || proof == nil || err != nil || proof.origin != h || proof.access != access ||
		proof.profile != prior.Profile || proof.profile.Account != a.Account || proof.profile.FarmID != a.FarmID ||
		prior.Farm.FarmID != a.FarmID || proof.profile.AppearanceID != protocol.DefaultAppearanceKey {
		return Fetch(ctx, api, a)
	}
	return fetchRefresh(ctx, api, a, func(a Auth) (Loaded, error) {
		f, err := h.Farm(ctx, a.AccessToken)
		if err != nil {
			return Loaded{}, err
		}
		if f.FarmID != proof.profile.FarmID {
			return Loaded{}, ErrIdentity
		}
		return Loaded{Profile: proof.profile, Farm: f, profileProof: proof}, nil
	})
}
