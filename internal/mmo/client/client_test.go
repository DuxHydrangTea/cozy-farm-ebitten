package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(status int, value any) *http.Response {
	b, _ := json.Marshal(value)
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}
}
func qaToken(n byte) string { return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{n}, 32)) }
func fixtureAuth() Auth {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	return Auth{AccessToken: qaToken(1), AccessExpiresAt: now.Add(time.Minute), RefreshToken: qaToken(2), RefreshExpiresAt: now.Add(time.Hour), Account: Account{ID: "account", Username: "pink_qa"}, FarmID: "farm"}
}
func fixtureFarm() Farm {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	return Farm{FarmID: "farm", SchemaVersion: 12, Revision: 1, ServerTime: now, LastSimulatedAt: now, Snapshot: json.RawMessage(`{"Version":12}`)}
}
func mock(t *testing.T, f roundTrip) *HTTP {
	t.Helper()
	h, e := New("http://127.0.0.1:8080")
	if e != nil {
		t.Fatal(e)
	}
	h.http.Transport = f
	return h
}
func TestURLPolicy(t *testing.T) {
	for _, u := range []string{"https://game.example", "https://game.example:443/", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		if _, e := New(u); e != nil {
			t.Errorf("valid %s: %v", u, e)
		}
	}
	for _, u := range []string{"http://localhost:8080", "https://LOCALHOST./", "http://game.example", "http://localhost.evil", "https://user:pw@game.example", "https://game.example/?key=x", "https://game.example/a", "https://game.example/#anchor", "ftp://localhost", "", "https://game.example/%2F"} {
		if _, e := New(u); e == nil {
			t.Errorf("accepted unsafe %s", u)
		}
	}
}
func TestAuthSnapshotAndLogoutContract(t *testing.T) {
	ctx := context.Background()
	a := fixtureAuth()
	f := fixtureFarm()
	called := map[string]int{}
	h := mock(t, func(r *http.Request) (*http.Response, error) {
		called[r.URL.Path]++
		var b []byte
		if r.Body != nil {
			b, _ = io.ReadAll(r.Body)
		}
		switch r.URL.Path {
		case "/api/v1/auth/register", "/api/v1/auth/login":
			if r.Method != "POST" || r.Header.Get("Authorization") != "" || string(b) != `{"username":"pink_qa","password":"qa-mock-pass-123!"}` {
				t.Errorf("credential contract mismatch")
			}
			return reply(200, a), nil
		case "/api/v1/me":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+a.AccessToken {
				t.Error("me contract")
			}
			return reply(200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}), nil
		case "/api/v1/farm":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+a.AccessToken {
				t.Error("farm contract")
			}
			return reply(200, f), nil
		case "/api/v1/auth/logout":
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+a.AccessToken || len(b) != 0 {
				t.Error("logout contract")
			}
			return reply(204, nil), nil
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Path)
			return nil, nil
		}
	})
	for _, fn := range []func(context.Context, string, string) (Auth, error){h.Register, h.Login} {
		got, e := fn(ctx, "pink_qa", "qa-mock-pass-123!")
		if e != nil || got != a {
			t.Fatalf("auth %v", e)
		}
	}
	got, v, e := Fetch(ctx, h, a)
	if e != nil || got != a || v.Farm.FarmID != f.FarmID || v.Profile.AppearanceID != "default" {
		t.Fatalf("fetch %v", e)
	}
	if e := h.Logout(ctx, a); e != nil {
		t.Fatal(e)
	}
	if len(called) != 5 {
		t.Fatal(called)
	}
}
func TestFetchRefreshOnceAndIdentity(t *testing.T) {
	for _, scenario := range []string{"success", "wrong-profile", "wrong-farm", "wrong-refresh", "refresh-error", "second-401", "transport"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixtureAuth()
			b := a
			b.AccessToken = qaToken(3)
			b.RefreshToken = qaToken(4)
			n := 0
			h := mock(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v1/auth/refresh":
					n++
					if scenario == "refresh-error" {
						return reply(401, map[string]any{"error": map[string]string{"code": "UNAUTHENTICATED", "message": "unauthenticated"}}), nil
					}
					if scenario == "wrong-refresh" {
						b.Account.ID = "attacker"
					}
					return reply(200, b), nil
				case "/api/v1/me":
					if scenario == "transport" {
						return nil, errors.New("must never display secret")
					}
					if scenario == "wrong-profile" {
						return reply(200, Profile{Account: Account{ID: "wrong", Username: "wrong"}, FarmID: "farm", AppearanceID: "default"}), nil
					}
					if scenario == "wrong-farm" {
						return reply(200, Profile{Account: a.Account, FarmID: "farm", AppearanceID: "default"}), nil
					}
					if r.Header.Get("Authorization") == "Bearer "+a.AccessToken || scenario == "second-401" {
						return reply(401, nil), nil
					}
					return reply(200, Profile{Account: a.Account, FarmID: "farm", AppearanceID: "default"}), nil
				case "/api/v1/farm":
					f := fixtureFarm()
					if scenario == "wrong-farm" {
						f.FarmID = "other"
					}
					return reply(200, f), nil
				default:
					t.Fatal("unexpected endpoint")
					return nil, nil
				}
			})
			auth, loaded, e := Fetch(context.Background(), h, a)
			switch scenario {
			case "success":
				if e != nil || n != 1 || auth != b || loaded.Farm.FarmID != "farm" {
					t.Fatalf("success %v %d", e, n)
				}
			case "transport":
				if !errors.Is(e, ErrTransport) || auth != a || n != 0 {
					t.Fatalf("transport %v %d", e, n)
				}
			default:
				if e == nil || auth.AccessToken != "" || len(loaded.Farm.Snapshot) != 0 || n > 1 {
					t.Fatalf("unsafe %v %d", e, n)
				}
			}
		})
	}
}
func TestResponseLimitsAndSecretErrors(t *testing.T) {
	a := fixtureAuth()
	h := mock(t, func(r *http.Request) (*http.Response, error) {
		return reply(403, map[string]any{"error": map[string]string{"code": "FORBIDDEN", "message": "token secret"}}), nil
	})
	_, e := h.Me(context.Background(), a.AccessToken)
	if e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatalf("error unsafe %v", e)
	}
	h.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return reply(200, map[string]any{"farm_id": "farm", "snapshot": "not json object"}), nil
	})
	if _, e = h.Farm(context.Background(), a.AccessToken); !errors.Is(e, ErrResponse) {
		t.Fatalf("invalid response %v", e)
	}
	h.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxResponse+1)))}, nil
	})
	if _, e = h.Farm(context.Background(), a.AccessToken); !errors.Is(e, ErrResponse) {
		t.Fatalf("oversize %v", e)
	}
	h.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://untrusted.example"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if _, e = h.Login(context.Background(), "pink_qa", "secret"); e == nil {
		t.Fatal("redirect accepted")
	}
}

func TestLogoutRefreshOnce(t *testing.T) {
	a := fixtureAuth()
	b := a
	b.AccessToken = qaToken(5)
	b.RefreshToken = qaToken(6)
	logout, refresh := 0, 0
	h := mock(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/auth/logout":
			logout++
			if r.Body != nil {
				t.Error("logout sends unnecessary secret body")
			}
			if logout == 1 {
				return reply(401, nil), nil
			}
			if r.Header.Get("Authorization") != "Bearer "+b.AccessToken {
				t.Error("logout used stale token")
			}
			return reply(204, nil), nil
		case "/api/v1/auth/refresh":
			refresh++
			return reply(200, b), nil
		default:
			t.Fatal("unexpected endpoint")
			return nil, nil
		}
	})
	if err := h.Logout(context.Background(), a); err != nil || logout != 2 || refresh != 1 {
		t.Fatalf("logout %v; counts %d/%d", err, logout, refresh)
	}
}
