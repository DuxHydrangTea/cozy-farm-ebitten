package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFarmDeltaTCP(t *testing.T) {
	h, a, repo, clock, raw := conditionalHTTPFixture(t)
	var patches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if w.Header().Get(protocol.FarmDeltaHeader) == protocol.FarmDeltaVersion {
			patches.Add(1)
		}
	}))
	defer srv.Close()
	c, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := clock.Now()
	auth := client.Auth{Account: client.Account{ID: a.p.AccountID, Username: a.p.Username}, FarmID: a.p.FarmID, AccessToken: testToken, RefreshToken: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
	scope := client.FarmViewScope{Mode: client.FarmViewFarm, Connection: 1, Generation: 1, RevisionFloor: raw.Revision}
	ctx := context.Background()
	var base client.Farm
	var proof *client.ValidatedFarmView
	for n := 0; n < 3; n++ {
		if n > 0 {
			raw.Revision++
			// Change a real public field on the first new revision.
			if n == 1 {
				state, err := domain.Decode(domain.Farm{SchemaVersion: raw.SchemaVersion, LastSimulatedAt: raw.LastSimulatedAt, Data: raw.Data})
				if err != nil {
					t.Fatal(err)
				}
				state.Fishing.Progress.CastSerial++
				raw.Data, err = json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
			}
			repo.mu.Lock()
			repo.farms[raw.FarmID] = raw
			repo.mu.Unlock()
		}
		if n == 2 {
			h.deltas.mu.Lock()
			clear(h.deltas.slots[:])
			h.deltas.mu.Unlock()
		}
		result, err := c.FarmViewDelta(ctx, auth, scope, proof, base)
		if err != nil {
			t.Fatal(n, err)
		}
		proof, err = result.AcceptFull(c, auth, scope, func(f client.Farm) error { base = f; return nil })
		if err != nil || proof == nil || base.Revision != raw.Revision {
			t.Fatal(n, err, base.Revision)
		}
		legacy := viewHTTP(h, testToken, "")
		var expected protocol.FarmResponse
		if json.Unmarshal(legacy.Body.Bytes(), &expected) != nil || !bytes.Equal(expected.Snapshot, base.Snapshot) || bytes.Contains(base.Snapshot, []byte("18446744073709550001")) {
			t.Fatal("projection mismatch")
		}
		scope.RevisionFloor = base.Revision
	}
	if patches.Load() != 1 {
		t.Fatal("expected one patch, two full", patches.Load(), len(base.Snapshot))
	}
}
