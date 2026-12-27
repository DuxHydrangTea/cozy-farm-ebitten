package server

import (
	"context"
	"encoding/base64"
	"net/http/httptest"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Actual conditional HTTP handler + domain projection over TCP, synthetic
// owned repository/auth only; no PostgreSQL or native gameplay claim.
func TestConditionalClientActualTCP(t *testing.T) {
	h, a, repo, clock, raw := conditionalHTTPFixture(t)
	h.nature = wireNatureReady(t)
	h.modeCommandsBound = true
	tcp := httptest.NewServer(h)
	defer tcp.Close()
	c, err := client.New(tcp.URL)
	if err != nil {
		t.Fatal(err)
	}
	refresh := [32]byte{1}
	now := clock.Now()
	auth := client.Auth{Account: client.Account{ID: a.p.AccountID, Username: a.p.Username}, FarmID: a.p.FarmID, AccessToken: testToken, RefreshToken: base64.RawURLEncoding.EncodeToString(refresh[:]), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
	scope := client.FarmViewScope{Mode: client.FarmViewFarm, Connection: 1, Generation: 1, RevisionFloor: raw.Revision}
	ctx := context.Background()
	got, err := c.FarmView(ctx, auth, scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := got.AcceptFull(c, auth, scope, func(f client.Farm) error {
		if !f.NatureReady || !f.ModeCommandsBound {
			t.Fatal("ready")
		}
		s, e := domain.Decode(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Snapshot})
		if e != nil {
			return e
		}
		return s.ValidateLoaded()
	})
	if err != nil || proof == nil {
		t.Fatal("proof", err)
	}
	// Test-only policy downgrade; capability in unchanged is explicit and current.
	h.modeCommandsBound = false
	clock.Advance(15 * time.Second)
	got, err = c.FarmView(ctx, auth, scope, proof)
	if err != nil {
		t.Fatal(err)
	}
	proof, err = got.AcceptUnchanged(c, auth, scope, proof, func(m protocol.FarmUnchangedResponse) error {
		if !m.NatureReady || m.ModeCommandsBound || !m.ServerTime.Equal(clock.Now()) {
			t.Fatal("metadata")
		}
		return nil
	})
	if err != nil || proof == nil || repo.meta.Load() != 1 || repo.reads != 1 {
		t.Fatal("conditional hit", err, repo.meta.Load(), repo.reads)
	}
	a.logout = true
	if _, err = c.FarmView(ctx, auth, scope, proof); !client.IsUnauthenticated(err) {
		t.Fatal("auth bypass", err)
	}
}
