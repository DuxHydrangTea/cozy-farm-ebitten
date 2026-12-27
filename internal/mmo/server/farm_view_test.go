package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

type wireFingerprintRepo struct {
	*farmWireRepo
	meta atomic.Int64
}

func (r *wireFingerprintRepo) GetOwnedFarmFingerprint(_ context.Context, who, id string) (storage.FarmFingerprint, error) {
	r.meta.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.farms[id]
	if !ok || v.OwnerID != who {
		return storage.FarmFingerprint{}, storage.ErrForbidden
	}
	return storage.FarmFingerprint{OwnerID: v.OwnerID, FarmID: v.FarmID, SchemaVersion: v.SchemaVersion, Revision: v.Revision, LastSimulatedAt: v.LastSimulatedAt, Size: len(v.Data), Digest: sha256.Sum256(v.Data)}, nil
}
func conditionalHTTPFixture(t testing.TB) (*Handler, *fakeAuth, *wireFingerprintRepo, *realtime.FakeClock, storage.Snapshot) {
	t.Helper()
	f := projectionFixture(t, true)
	p := Principal{AccountID: "00000000-0000-4000-8000-000000000101", SessionID: "session", Username: "tester", FarmID: "00000000-0000-4000-8000-000000000102"}
	v := storage.Snapshot{OwnerID: p.AccountID, FarmID: p.FarmID, SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}
	r := &wireFingerprintRepo{farmWireRepo: &farmWireRepo{farms: map[string]storage.Snapshot{p.FarmID: v}, receipts: map[string]farmWireReceipt{}}}
	clock := realtime.NewFakeClock(f.LastSimulatedAt)
	svc, e := farmservice.New(r, clock)
	if e != nil {
		t.Fatal(e)
	}
	auth := &fakeAuth{p: p}
	return NewHandler(auth, farmAdapter{svc}), auth, r, clock, v
}
func viewHTTP(h *Handler, bearer, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", protocol.RouteFarm, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if token != "" {
		req.Header.Set(protocol.FarmViewHeader, token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func TestConditionalHTTPProjectedTokenAndLegacyExact(t *testing.T) {
	h, a, r, clock, raw := conditionalHTTPFixture(t)
	legacy := viewHTTP(h, testToken, "")
	first := viewHTTP(h, testToken, protocol.FarmViewInit)
	token := first.Header().Get(protocol.FarmViewHeader)
	if legacy.Code != 200 || first.Code != 200 || legacy.Header().Get(protocol.FarmViewHeader) != "" || !protocol.ValidFarmViewToken(token) || !bytes.Equal(first.Body.Bytes(), legacy.Body.Bytes()) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("legacy/full behavior")
	}
	digest := sha256.Sum256(raw.Data)
	if token == base64.RawURLEncoding.EncodeToString(digest[:]) || strings.Contains(first.Body.String(), hex.EncodeToString(digest[:])) || strings.Contains(first.Body.String(), "18446744073709550001") {
		t.Fatal("secret/digest disclosed")
	}
	clock.Advance(15 * time.Second)
	w := viewHTTP(h, testToken, token)
	var v protocol.FarmUnchangedResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Unchanged || v.ModeCommandsBound || !bytes.Contains(w.Body.Bytes(), []byte(`"mode_commands_bound":false`)) || v.FarmID != a.p.FarmID || v.Revision != 0 || !v.ServerTime.Equal(clock.Now()) || !v.LastSimulatedAt.Equal(raw.LastSimulatedAt) || bytes.Contains(w.Body.Bytes(), []byte(`"snapshot"`)) || w.Header().Get(protocol.FarmViewHeader) != token || r.meta.Load() != 1 || r.reads != 2 {
		t.Fatal("unchanged behavior", w.Code)
	}
	// No cached authorization: same opaque view with missing/expired principal
	// does not touch metadata or disclose any farm response/header.
	if bad := viewHTTP(h, "", token); bad.Code != 401 || bad.Header().Get(protocol.FarmViewHeader) != "" {
		t.Fatal("unauthenticated token use")
	}
	a.logout = true
	if bad := viewHTTP(h, testToken, token); bad.Code != 401 || bad.Header().Get(protocol.FarmViewHeader) != "" || r.meta.Load() != 1 {
		t.Fatal("revoked token use")
	}
}
func TestConditionalHTTPSameRevisionSecretChangeAndAmbiguousProjection(t *testing.T) {
	h, _, r, _, raw := conditionalHTTPFixture(t)
	first := viewHTTP(h, testToken, protocol.FarmViewInit)
	token := first.Header().Get(protocol.FarmViewHeader)
	changed := farmWireCloneSnapshot(raw)
	changed.Data = bytes.Replace(changed.Data, []byte("18446744073709550001"), []byte("18446744073709550002"), 1)
	r.mu.Lock()
	r.farms[raw.FarmID] = changed
	r.mu.Unlock()
	second := viewHTTP(h, testToken, token)
	token2 := second.Header().Get(protocol.FarmViewHeader)
	if second.Code != 200 || !protocol.ValidFarmViewToken(token2) || token2 == token || !bytes.Equal(second.Body.Bytes(), first.Body.Bytes()) || strings.Contains(second.Body.String(), "18446744073709550002") {
		t.Fatal("secret-only change not validated/projected")
	}
	changed.Data = bytes.Replace(changed.Data, []byte(`"fishing":`), []byte(`"fishing":null,"fishing":`), 1)
	// The private decoder may accept duplicate JSON. Public projection cannot.
	_, e := domain.Decode(domain.Farm{SchemaVersion: changed.SchemaVersion, LastSimulatedAt: changed.LastSimulatedAt, Data: changed.Data})
	if e != nil {
		t.Fatal("invalid ambiguity fixture", e)
	}
	r.mu.Lock()
	r.farms[raw.FarmID] = changed
	r.mu.Unlock()
	bad := viewHTTP(h, testToken, token2)
	if bad.Code != 500 || bad.Header().Get(protocol.FarmViewHeader) != "" || strings.Contains(bad.Body.String(), "18446744073709550002") {
		t.Fatal("unsafe projection issued view")
	}
}
func TestConditionalHTTPHeaderValidation(t *testing.T) {
	h, _, r, _, _ := conditionalHTTPFixture(t)
	for _, header := range []string{"garbage", strings.Repeat("x", 44), strings.Repeat("A", 42) + "B"} {
		w := viewHTTP(h, testToken, header)
		if w.Code != 400 || w.Header().Get(protocol.FarmViewHeader) != "" {
			t.Fatal("malformed accepted", header, w.Code)
		}
	}
	req := httptest.NewRequest("GET", protocol.RouteFarm, nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Add(protocol.FarmViewHeader, "init")
	req.Header.Add(protocol.FarmViewHeader, "init")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 400 || r.reads != 0 || r.meta.Load() != 0 {
		t.Fatal("duplicate header accepted")
	}
}
func BenchmarkConditionalFarmHTTP(b *testing.B) {
	h, _, _, _, _ := conditionalHTTPFixture(b)
	first := viewHTTP(h, testToken, protocol.FarmViewInit)
	token := first.Header().Get(protocol.FarmViewHeader)
	if !protocol.ValidFarmViewToken(token) {
		b.Fatal("no token")
	}
	for name, validator := range map[string]string{"legacy_full": "", "validated_metadata": token} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			n := 0
			for i := 0; i < b.N; i++ {
				w := viewHTTP(h, testToken, validator)
				if w.Code != 200 {
					b.Fatal(w.Code)
				}
				n = w.Body.Len()
			}
			b.ReportMetric(float64(n), "body-B")
		})
	}
}

// A partially integrated mode-aware transport must never let a header
// select the bare farm adapter and bypass the existing read-mode hook.
func TestConditionalHTTPMissingModeHookFallsBackFull(t *testing.T) {
	h, _, r, _, _ := conditionalHTTPFixture(t)
	first := viewHTTP(h, testToken, protocol.FarmViewInit)
	token := first.Header().Get(protocol.FarmViewHeader)
	if first.Code != 200 || !protocol.ValidFarmViewToken(token) {
		t.Fatal("precondition")
	}
	calls := 0
	h.farmReadMode = func(ctx context.Context, p Principal) (protocol.FarmResponse, error) {
		calls++
		return h.farm.Read(ctx, p)
	}
	for _, v := range []string{protocol.FarmViewInit, token} {
		w := viewHTTP(h, testToken, v)
		if w.Code != 200 || w.Header().Get(protocol.FarmViewHeader) != "" || !bytes.Equal(w.Body.Bytes(), first.Body.Bytes()) {
			t.Fatal("mode bypass", w.Code)
		}
	}
	if calls != 2 || r.meta.Load() != 0 {
		t.Fatal("bare conditional path bypassed mode", calls, r.meta.Load())
	}
}

// The opaque validator attests saved bytes, not capability configuration.
// Every full or unchanged response carries the current authoritative flag;
// unchanged explicitly represents false so a client cannot retain stale true.
func TestConditionalNatureCapabilityIsCurrentMetadata(t *testing.T) {
	h, _, _, _, _ := conditionalHTTPFixture(t)
	h.nature = wireNatureReady(t)
	first := viewHTTP(h, testToken, protocol.FarmViewInit)
	var full protocol.FarmResponse
	token := first.Header().Get(protocol.FarmViewHeader)
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &full) != nil || !full.NatureReady || !protocol.ValidFarmViewToken(token) {
		t.Fatal("full capability missing", first.Code)
	}
	var unchanged protocol.FarmUnchangedResponse
	got := viewHTTP(h, testToken, token)
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &unchanged) != nil || !unchanged.Unchanged || !unchanged.NatureReady || bytes.Contains(got.Body.Bytes(), []byte(`"snapshot"`)) {
		t.Fatal("unchanged capability missing", got.Code)
	}
	// Test-only policy replacement; production policy is set at boot.
	h.nature = domain.NatureReadiness{}
	got = viewHTTP(h, testToken, token)
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &unchanged) != nil || !unchanged.Unchanged || unchanged.NatureReady || !bytes.Contains(got.Body.Bytes(), []byte(`"nature_ready":false`)) {
		t.Fatal("stale capability", got.Code)
	}
}
