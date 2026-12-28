package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFarmViewTCP(t *testing.T) {
	ctx := context.Background()
	a, f := fixtureAuth(), fixtureFarm()
	f.NatureReady = true
	f.ModeCommandsBound = true
	scope := FarmViewScope{FarmViewFarm, 7, 11, f.Revision}
	key := qaToken(7)
	calls := 0
	var observed []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != protocol.RouteFarm || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+a.AccessToken {
			t.Error("request")
		}
		observed = append(observed, r.Header.Get(protocol.FarmViewHeader))
		if calls == 1 {
			w.Header().Set(protocol.FarmViewHeader, key)
			json.NewEncoder(w).Encode(f)
		} else if calls == 2 {
			m := viewMetadata(f)
			m.NatureReady = false
			m.ModeCommandsBound = false
			m.ServerTime = m.ServerTime.Add(time.Second)
			w.Header().Set(protocol.FarmViewHeader, key)
			json.NewEncoder(w).Encode(m)
		} else {
			// Indoor or eviction/unsupported fallback: full with no token.
			json.NewEncoder(w).Encode(f)
		}
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	v, e := h.FarmView(ctx, a, scope, nil)
	if e != nil {
		t.Fatal(e)
	}
	copy, ok := v.Full()
	if !ok || !copy.NatureReady || !copy.ModeCommandsBound {
		t.Fatal("full readiness")
	}
	copy.Snapshot[0] = 'X'
	if _, ok := v.Unchanged(); ok {
		t.Fatal("union")
	}
	if p, e := v.AcceptFull(h, a, scope, func(Farm) error { return errors.New("domain failed") }); e == nil || p != nil {
		t.Fatal("proof after invalid domain")
	}
	proof, e := v.AcceptFull(h, a, scope, func(got Farm) error {
		if string(got.Snapshot) != string(f.Snapshot) {
			t.Fatal("aliased raw")
		}
		return nil
	})
	if e != nil || proof == nil {
		t.Fatalf("proof %v", e)
	}
	v, e = h.FarmView(ctx, a, scope, proof)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := v.Full(); ok {
		t.Fatal("synthesized full")
	}
	m, ok := v.Unchanged()
	if !ok || m.NatureReady || m.ModeCommandsBound || !m.ServerTime.Equal(f.ServerTime.Add(time.Second)) {
		t.Fatal("current metadata")
	}
	if next, e := v.AcceptUnchanged(h, a, scope, nil, func(protocol.FarmUnchangedResponse) error { return nil }); e == nil || next != nil {
		t.Fatal("wrong prior")
	}
	next, e := v.AcceptUnchanged(h, a, scope, proof, func(protocol.FarmUnchangedResponse) error { return nil })
	if e != nil || next == nil || next == proof || !proof.metadata.NatureReady || !proof.metadata.ModeCommandsBound || next.metadata.ModeCommandsBound {
		t.Fatal("immutable proof")
	}
	if p, e := v.AcceptUnchanged(h, a, scope, next, func(protocol.FarmUnchangedResponse) error { t.Fatal("stale capability result applied"); return nil }); e == nil || p != nil {
		t.Fatal("old proof accepted after downgrade")
	}
	// Mode changed; no old token or capability proof in indoor.
	scope.Mode = FarmViewIndoor
	v, e = h.FarmView(ctx, a, scope, next)
	if e != nil {
		t.Fatal(e)
	}
	if p, e := v.AcceptFull(h, a, scope, func(Farm) error { return nil }); e != nil || p != nil {
		t.Fatal("indoor proof")
	}
	if strings.Join(observed, ",") != "init,"+key+"," || calls != 3 {
		t.Fatal(observed, calls)
	}
}

func TestFarmViewScopeAndStrictUnion(t *testing.T) {
	a, f := fixtureAuth(), fixtureFarm()
	ctx := context.Background()
	scope := FarmViewScope{FarmViewFarm, 7, 11, f.Revision}
	key := qaToken(7)
	raw, _ := json.Marshal(f)
	body := string(raw)
	headers := []string{key}
	var observed string
	h := mock(t, func(r *http.Request) (*http.Response, error) {
		observed = r.Header.Get(protocol.FarmViewHeader)
		return &http.Response{StatusCode: 200, Header: http.Header{http.CanonicalHeaderKey(protocol.FarmViewHeader): headers}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	// Header key is automatically canonicalized by HTTP transport; fixture
	// must use the canonical spelling too.
	v, e := h.FarmView(ctx, a, scope, nil)
	if e != nil {
		t.Fatal(e)
	}
	p, e := v.AcceptFull(h, a, scope, func(Farm) error { return nil })
	if e != nil || p == nil {
		t.Fatalf("proof %v", e)
	}
	for _, tc := range []struct {
		name       string
		s          FarmViewScope
		changeAuth bool
	}{
		{"connection", FarmViewScope{FarmViewFarm, 8, 11, 1}, false},
		{"generation", FarmViewScope{FarmViewFarm, 7, 12, 1}, false},
		{"mode", FarmViewScope{FarmViewTown, 7, 11, 1}, false},
		{"auth", scope, true},
		{"floor", FarmViewScope{FarmViewFarm, 7, 11, 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := a
			if tc.changeAuth {
				b.AccessToken = qaToken(9)
			}
			_, err := h.FarmView(ctx, b, tc.s, p)
			if observed != "init" || (tc.name == "floor") != (err != nil) {
				t.Fatalf("token/floor %q %v", observed, err)
			}
		})
	}
	// A different origin never receives this proof's token.
	other := *h
	u := *h.base
	u.Host = "127.0.0.1:8081"
	other.base = &u
	if _, e := other.FarmView(ctx, a, scope, p); e != nil || observed != "init" {
		t.Fatal("cross-origin")
	}
	m := viewMetadata(f)
	m.ServerTime = m.ServerTime.Add(time.Second)
	ub, _ := json.Marshal(m)
	plain := string(ub)
	for _, bad := range []string{
		strings.Replace(plain, `"nature_ready":false,`, "", 1),
		strings.Replace(plain, `"mode_commands_bound":false,`, "", 1),
		strings.Replace(plain, `"mode_commands_bound":false`, `"mode_commands_bound":null`, 1),
		strings.Replace(plain, `"mode_commands_bound":false`, `"mode_commands_bound":"false"`, 1),
		strings.Replace(plain, `"mode_commands_bound":false`, `"Mode_commands_bound":false`, 1),
		strings.Replace(plain, `"mode_commands_bound":false`, `"mode_commands_bound":false,"mode_commands_bound":true`, 1),
		strings.Replace(plain, `"nature_ready":false`, `"nature_ready":null`, 1),
		strings.Replace(plain, `"nature_ready":false`, `"Nature_Ready":false`, 1),
		strings.Replace(plain, `"nature_ready":false`, `"nature_ready":false,"nature_ready":true`, 1),
		strings.Replace(plain, `"unchanged":true`, `"unchanged":false`, 1),
		strings.Replace(plain, `"revision":1`, `"revision":0`, 1),
		strings.Replace(plain, `"farm_id":"farm"`, `"farm_id":"other"`, 1),
		strings.Replace(plain, `"schema_version":12`, `"schema_version":13`, 1),
		strings.Replace(plain, `"last_simulated_at":"2026-12-27T12:00:00Z"`, `"last_simulated_at":"2026-12-27T11:59:59Z"`, 1),
		strings.Replace(plain, `"server_time":"2026-12-27T12:00:01Z"`, `"server_time":"2026-12-27T11:59:59Z"`, 1),
		strings.TrimSuffix(plain, "}") + `,"snapshot":{}}`,
		plain + "{}",
	} {
		body = bad
		if _, e := h.FarmView(ctx, a, scope, p); e == nil {
			t.Fatalf("accepted malformed %s", bad)
		}
	}
	body = plain
	for _, bad := range [][]string{nil, {"invalid"}, {qaToken(8)}, {key, key}} {
		headers = bad
		if _, e := h.FarmView(ctx, a, scope, p); e == nil {
			t.Fatal("bad unchanged token", bad)
		}
	}
	body = string(raw)
	for _, bad := range [][]string{nil, {"invalid"}, {key, key}} {
		headers = bad
		v, e := h.FarmView(ctx, a, scope, p)
		if e != nil {
			t.Fatal(e)
		}
		if got, e := v.AcceptFull(h, a, scope, func(Farm) error { return nil }); e != nil || got != nil {
			t.Fatal("invalid full token yielded proof")
		}
	}
	// Full optional capability is strict, not a replacement for required fields.
	for _, bad := range []string{
		strings.TrimSuffix(body, "}") + `,"nature_ready":null}`,
		strings.TrimSuffix(body, "}") + `,"nature_ready":"true"}`,
		strings.TrimSuffix(body, "}") + `,"Nature_Ready":true}`,
		strings.TrimSuffix(body, "}") + `,"nature_ready":true,"nature_ready":false}`,
		strings.Replace(body, `"revision":1,`, `"nature_ready":true,`, 1),
	} {
		if decodeResponse([]byte(bad), new(Farm)) == nil {
			t.Fatal("bad full capability", bad)
		}
	}
}

func TestFarmViewApplyBindingAndNoRetry(t *testing.T) {
	a, f := fixtureAuth(), fixtureFarm()
	scope := FarmViewScope{FarmViewFarm, 7, 11, 1}
	calls := 0
	wantStatus := http.StatusOK
	h := mock(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if wantStatus != http.StatusOK {
			return reply(wantStatus, map[string]any{"error": map[string]string{"code": "UNAUTHENTICATED", "message": "secret"}}), nil
		}
		res := reply(http.StatusOK, f)
		res.Header.Set(protocol.FarmViewHeader, qaToken(7))
		return res, nil
	})
	v, e := h.FarmView(context.Background(), a, scope, nil)
	if e != nil {
		t.Fatal(e)
	}
	changed := a
	changed.AccessToken = qaToken(9)
	forbiddenApply := func(Farm) error { t.Fatal("applied stale result"); return nil }
	if _, e := v.AcceptFull(h, changed, scope, forbiddenApply); e != ErrIdentity {
		t.Fatal(e)
	}
	newScope := scope
	newScope.Generation++
	if _, e := v.AcceptFull(h, a, newScope, forbiddenApply); e != ErrIdentity {
		t.Fatal(e)
	}
	newScope = scope
	newScope.RevisionFloor++
	if _, e := v.AcceptFull(h, a, newScope, forbiddenApply); e != ErrResponse {
		t.Fatal(e)
	}
	proof, e := v.AcceptFull(h, a, scope, func(Farm) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	wantStatus = http.StatusUnauthorized
	if _, e := h.FarmView(context.Background(), a, scope, proof); !IsUnauthenticated(e) || calls != 2 {
		t.Fatal("401 retry", calls, e)
	}
	wantStatus = http.StatusOK
	f.FarmID = "other"
	if _, e := h.FarmView(context.Background(), a, scope, proof); e != ErrIdentity {
		t.Fatal("wrong farm", e)
	}
	f.FarmID = a.FarmID
	f.Revision = 0
	newScope = scope
	newScope.RevisionFloor = 0
	if _, e := h.FarmView(context.Background(), a, newScope, proof); e != ErrResponse {
		t.Fatal("regression despite lower floor", e)
	}
}
