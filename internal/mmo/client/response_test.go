package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestStrictAuthResponseEnvelope(t *testing.T) {
	a := fixtureAuth()
	raw, _ := json.Marshal(a)
	good := string(raw)
	var got Auth
	if e := decodeResponse(raw, &got); e != nil || got != a {
		t.Fatal("valid response rejected", e)
	}
	cases := map[string]string{
		"unknown envelope":    strings.Replace(good, "{", `{"extra":0,`, 1),
		"wrong-case envelope": strings.Replace(good, `"access_token"`, `"Access_Token"`, 1),
		"duplicate envelope":  strings.Replace(good, "{", `{"farm_id":"fake",`, 1),
		"unknown account":     strings.Replace(good, `"account":{`, `"account":{"extra":0,`, 1),
		"wrong-case account":  strings.Replace(good, `"username"`, `"Username"`, 1),
		"duplicate account":   strings.Replace(good, `"account":{`, `"account":{"id":"fake",`, 1),
		"malformed unicode":   strings.Replace(good, `"pink_qa"`, `"pink\uD800qa"`, 1),
		"padded token":        strings.Replace(good, a.AccessToken, a.AccessToken+"=", 1),
		"short token":         strings.Replace(good, a.AccessToken, "short", 1),
		"same token":          strings.Replace(good, a.RefreshToken, a.AccessToken, 1),
		"invalid username":    strings.Replace(good, "pink_qa", "Pink_Qa.", 1),
		"trailing JSON":       good + `{}`,
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			var v Auth
			if e := decodeResponse([]byte(value), &v); !errors.Is(e, ErrResponse) || v.AccessToken != "" {
				t.Fatal("invalid response adopted")
			}
		})
	}
}
func TestStrictFarmEnvelopeAndRawSnapshotCap(t *testing.T) {
	f := fixtureFarm()
	f.Revision = 0 // zero is a legitimate starter revision, missing is not.
	raw, _ := json.Marshal(f)
	var out Farm
	if e := decodeResponse(raw, &out); e != nil || out.Revision != 0 {
		t.Fatal("valid starter farm", e)
	}
	good := string(raw)
	for name, value := range map[string]string{
		"unknown":     strings.Replace(good, "{", `{"extra":1,`, 1),
		"duplicate":   strings.Replace(good, "{", `{"revision":9,`, 1),
		"wrong-case":  strings.Replace(good, `"revision"`, `"Revision"`, 1),
		"missing":     strings.Replace(good, `"revision":0,`, "", 1),
		"null":        strings.Replace(good, `"revision":0`, `"revision":null`, 1),
		"wrong clock": strings.Replace(good, f.ServerTime.Format(time.RFC3339), f.ServerTime.Add(-time.Second).Format(time.RFC3339), 1),
		"trailing":    good + "{}",
	} {
		t.Run(name, func(t *testing.T) {
			var got Farm
			if e := decodeResponse([]byte(value), &got); !errors.Is(e, ErrResponse) || got.FarmID != "" {
				t.Fatal("invalid farm envelope adopted")
			}
		})
	}
	for _, n := range []int{protocol.MaxSnapshotBytes, protocol.MaxSnapshotBytes + 1} {
		f.Snapshot = json.RawMessage(`{"x":"` + strings.Repeat("x", n-8) + `"}`)
		if len(f.Snapshot) != n {
			t.Fatal("bad test fixture")
		}
		b, e := json.Marshal(f)
		if e != nil {
			t.Fatal(e)
		}
		var got Farm
		e = decodeResponse(b, &got)
		if n == protocol.MaxSnapshotBytes {
			if e != nil || len(got.Snapshot) != n {
				t.Fatal("full 16MiB snapshot rejected", e)
			}
		} else if !errors.Is(e, ErrResponse) || got.FarmID != "" {
			t.Fatal("oversized raw snapshot adopted")
		}
	}
}
func TestStrictErrorCodeSanitization(t *testing.T) {
	if got := responseErrorCode([]byte(`{"error":{"code":"FORBIDDEN","message":"secret"}}`)); got != "FORBIDDEN" {
		t.Fatal(got)
	}
	for _, s := range []string{
		`{"error":{"code":"FORBIDDEN","message":"secret","extra":0}}`,
		`{"error":{"Code":"FORBIDDEN","message":"secret"}}`,
		`{"error":{"code":"FORBIDDEN","code":"STALE_REVISION","message":"secret"}}`,
		`{"error":{"code":"secret-token","message":"secret"}}`,
	} {
		if got := responseErrorCode([]byte(s)); got != "HTTP_ERROR" {
			t.Fatal("untrusted code exposed")
		}
	}
}

func TestRejectMalformedOutgoingTokensBeforeTransport(t *testing.T) {
	h := mock(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid token reached transport")
		return nil, nil
	})
	if _, err := h.Me(context.Background(), "bad-token"); !errors.Is(err, ErrResponse) {
		t.Fatal("invalid bearer not rejected", err)
	}
	if _, err := h.Refresh(context.Background(), "bad-token"); !errors.Is(err, ErrResponse) {
		t.Fatal("invalid refresh not rejected", err)
	}
}

func TestLoginBindsRequestedUsername(t *testing.T) {
	a := fixtureAuth()
	a.Account.Username = "unrelated"
	h := mock(t, func(*http.Request) (*http.Response, error) { return reply(200, a), nil })
	for _, fn := range []func(context.Context, string, string) (Auth, error){h.Login, h.Register} {
		got, e := fn(context.Background(), "Pink_qa", "qa-mock-pass-123!")
		if !errors.Is(e, ErrIdentity) || got.AccessToken != "" {
			t.Fatal("different account accepted")
		}
	}
}

func TestLegacyMixedCaseUsernameIdentity(t *testing.T) {
	a := fixtureAuth()
	a.Account.Username = "Pink_QA"
	f := fixtureFarm()
	h := mock(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case protocol.RouteLogin, protocol.RouteRegister:
			return reply(200, a), nil
		case protocol.RouteMe:
			return reply(200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}), nil
		case protocol.RouteFarm:
			return reply(200, f), nil
		default:
			t.Fatal("unexpected request")
			return nil, nil
		}
	})
	got, e := h.Login(context.Background(), "pink_qa", "qa-mock-pass-123!")
	if e != nil || got.Account.Username != "Pink_QA" {
		t.Fatal("legacy mixed-case login rejected", e)
	}
	_, loaded, e := Fetch(context.Background(), h, got)
	if e != nil || loaded.Profile.Account.Username != "Pink_QA" {
		t.Fatal("raw legacy identity not preserved", e)
	}
	h.http.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		p := Profile{Account: Account{ID: a.Account.ID, Username: "pink_qa"}, FarmID: a.FarmID, AppearanceID: "default"}
		return reply(200, p), nil
	})
	kept, _, e := Fetch(context.Background(), h, got)
	if !errors.Is(e, ErrIdentity) || kept.AccessToken != "" {
		t.Fatal("profile silently changed display identity")
	}
}

func TestStrictRawSnapshotAndCommandResponse(t *testing.T) {
	f := fixtureFarm()
	for _, raw := range []string{
		`{"nested":{"value":0,"value":1}}`,
		`{"nested":"\uD800"}`,
		`[]`,
		`null`,
	} {
		f.Snapshot = json.RawMessage(raw)
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var got Farm
		if err = decodeResponse(b, &got); !errors.Is(err, ErrResponse) || got.FarmID != "" {
			t.Fatalf("invalid snapshot adopted: %s", raw)
		}
	}
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"revision":0,"server_time":"2026-12-27T14:00:00Z","result":{}}`, true},
		{`{"server_time":"2026-12-27T14:00:00Z","result":{}}`, false},
		{`{"revision":null,"server_time":"2026-12-27T14:00:00Z","result":{}}`, false},
		{`{"revision":0,"server_time":"2026-12-27T14:00:00+01:00","result":{}}`, false},
		{`{"revision":0,"server_time":"2026-12-27T14:00:00Z","result":{"x":1,"x":2}}`, false},
	} {
		var got protocol.CommandResponse
		if err := decodeResponse([]byte(tc.raw), &got); (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.raw, err)
		}
	}
}

// Use the actual River V12 snapshot encoder rather than a JSON stub to
// ensure the response depth and duplicate checks admit real farm saves.
func TestStrictResponseRealV12Snapshot(t *testing.T) {
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	farm, err := domain.NewFarm(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	wire := Farm{FarmID: "farm", SchemaVersion: farm.SchemaVersion, Revision: 0, ServerTime: now, LastSimulatedAt: farm.LastSimulatedAt, Snapshot: farm.Data}
	b, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	var out Farm
	if err = decodeResponse(b, &out); err != nil {
		t.Fatalf("real V12 snapshot rejected: %v", err)
	}
	if _, err = domain.Decode(domain.Farm{SchemaVersion: out.SchemaVersion, LastSimulatedAt: out.LastSimulatedAt, Data: out.Snapshot}); err != nil {
		t.Fatal(err)
	}
}
