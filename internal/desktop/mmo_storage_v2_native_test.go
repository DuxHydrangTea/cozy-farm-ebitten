//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// The storage generation is exclusively server-side. The client only
// installs complete, owned, validated V12 views regardless of backend layout.
func TestMMOStorageV2InstallOwnerAndEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*client.Loaded)
	}{
		{"foreign-account", func(v *client.Loaded) { v.Profile.Account.ID = "other" }},
		{"foreign-profile-farm", func(v *client.Loaded) { v.Profile.FarmID = "other" }},
		{"foreign-farm", func(v *client.Loaded) { v.Farm.FarmID = "other" }},
		{"foreign-appearance", func(v *client.Loaded) { v.Profile.AppearanceID = "other" }},
		{"wire-v13", func(v *client.Loaded) { v.Farm.SchemaVersion = 13 }},
		{"wire-v11", func(v *client.Loaded) { v.Farm.SchemaVersion = 11 }},
		{"missing-snapshot", func(v *client.Loaded) { v.Farm.Snapshot = nil }},
		{"wrong-cursor", func(v *client.Loaded) { v.Farm.LastSimulatedAt = v.Farm.LastSimulatedAt.Add(time.Second) }},
		{"clock-before-cursor", func(v *client.Loaded) { v.Farm.ServerTime = v.Farm.LastSimulatedAt.Add(-time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m, original := makeMMOCommandQA(t)
			p := g.preview
			loaded := client.Loaded{Profile: client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: m.farm}
			s, err := decodeMMOFarm(loaded.Farm)
			if err != nil {
				t.Fatal(err)
			}
			tc.mutate(&loaded)
			if g.installMMOSnapshot(loaded, s) || g.preview != nil || g.loaded.Farm.FarmID != "" || g.lastRevision != 1 {
				t.Fatal("invalid view became active")
			}
			still, _ := json.Marshal(p.s)
			if !bytes.Equal(original, still) || len(g.observedFloor) != 0 || len(m.requests) != 0 {
				t.Fatal("invalid view changed previous projection or floor")
			}
		})
	}
}
func TestMMOStorageV2RevisionFloorAcrossRelogin(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	owned := client.Loaded{Profile: client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: m.farm}
	owned.Farm.Revision = 10
	s, err := decodeMMOFarm(owned.Farm)
	if err != nil {
		t.Fatal(err)
	}
	if !g.installMMOSnapshot(owned, s) || g.observedFloor[owner] != 10 {
		t.Fatal("read floor not retained")
	}
	g.resetSession()
	if g.preview != nil || g.cachedPreview != nil || g.lastRevision != 0 || g.observedFloor[owner] != 10 {
		t.Fatal("session isolation or lost per-owner floor")
	}
	g.auth = m.a
	old := owned
	old.Farm.Revision = 9
	if g.installMMOSnapshot(old, s) || g.preview != nil || g.lastRevision != 10 {
		t.Fatal("re-login rolled back an observed revision")
	}
	// The receipt floor may be higher than any installed snapshot.
	if g.acknowledgedFloor == nil {
		g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
	}
	g.acknowledgedFloor[owner] = 12
	if g.installMMOSnapshot(owned, s) || g.lastRevision != 12 {
		t.Fatal("receipt floor lost")
	}
	// Other accounts must not inherit either of the original owner's floors.
	g.resetSession()
	g.auth = m.a
	g.auth.Account.ID = "other-account"
	g.auth.FarmID = "other-farm"
	other := owned
	other.Profile.Account = g.auth.Account
	other.Profile.FarmID = g.auth.FarmID
	other.Farm.FarmID = g.auth.FarmID
	other.Farm.Revision = 1
	g.cachedPreview = &riverGame{s: s} // disposable renderer fixture only
	if !g.installMMOSnapshot(other, s) || g.lastRevision != 1 || g.observedFloor[owner] != 10 || g.observedFloor[g.commandOwner()] != 1 {
		t.Fatal("owner floors mixed")
	}
}

// Real loopback HTTP/WS transports, synthetic server fixtures. Exercise the
// shell login/logout/reconnect path, including credential rotation, rather
// than only assigning reset fields. No local save or asset read.
func TestMMOStorageV2ResyncTransport(t *testing.T) {
	for _, failure := range []string{"refresh-stale", "same-token-stale", "wrong-wire", "foreign-farm"} {
		t.Run(failure, func(t *testing.T) {
			f := mmoTestSnapshot(t)
			f.Revision = 10
			s, err := decodeMMOFarm(f)
			if err != nil {
				t.Fatal(err)
			}
			newAuth := func(account, name, farm string) client.Auth {
				token, e := auth.GenerateToken()
				if e != nil {
					t.Fatal(e)
				}
				refresh, e := auth.GenerateToken()
				if e != nil {
					t.Fatal(e)
				}
				return client.Auth{Account: client.Account{ID: account, Username: name}, FarmID: farm, AccessToken: token, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
			}
			a := newAuth("account-a", "qa_alpha", f.FarmID)
			rotated := newAuth(a.Account.ID, a.Account.Username, a.FarmID)
			other := newAuth("account-b", "qa_beta", "farm-b")
			profile := func(a client.Auth) client.Profile {
				return client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
			}
			fb := f
			fb.FarmID = other.FarmID
			fb.Revision = 1
			var stage, refreshes, logins, logouts, wsOpens atomic.Int32
			disconnect := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.URL.Path == protocol.RouteLogin {
					var q protocol.LoginRequest
					if json.NewDecoder(req.Body).Decode(&q) != nil {
						w.WriteHeader(400)
						return
					}
					logins.Add(1)
					switch q.Username {
					case a.Account.Username:
						json.NewEncoder(w).Encode(rotated)
					case other.Account.Username:
						json.NewEncoder(w).Encode(other)
					default:
						w.WriteHeader(401)
					}
					return
				}
				if req.URL.Path == protocol.RouteRefresh {
					var q protocol.RefreshRequest
					if json.NewDecoder(req.Body).Decode(&q) != nil || q.RefreshToken != a.RefreshToken {
						w.WriteHeader(401)
						return
					}
					refreshes.Add(1)
					json.NewEncoder(w).Encode(rotated)
					return
				}
				var actor client.Auth
				switch req.Header.Get("Authorization") {
				case "Bearer " + a.AccessToken:
					actor = a
				case "Bearer " + rotated.AccessToken:
					actor = rotated
				case "Bearer " + other.AccessToken:
					actor = other
				default:
					w.WriteHeader(401)
					return
				}
				if failure == "refresh-stale" && stage.Load() == 1 && actor == a && req.URL.Path == protocol.RouteMe {
					w.WriteHeader(401)
					return
				}
				switch req.URL.Path {
				case protocol.RouteMe:
					json.NewEncoder(w).Encode(profile(actor))
				case protocol.RouteFarm:
					v := f
					if actor == other {
						v = fb
					} else if stage.Load() == 1 {
						switch failure {
						case "refresh-stale", "same-token-stale":
							v.Revision = 9
						case "wrong-wire":
							v.SchemaVersion = 13
						case "foreign-farm":
							v.FarmID = other.FarmID
						}
					} else if stage.Load() == 2 {
						v.Revision = 9
					} // real re-login of same owner cannot regress
					json.NewEncoder(w).Encode(v)
				case protocol.RouteFarmWS:
					wsOpens.Add(1)
					rev := f.Revision
					if actor == other {
						rev = fb.Revision
					}
					serveMovementWitness(w, req, s, rev, disconnect)
				case protocol.RouteLogout:
					logouts.Add(1)
					w.WriteHeader(204)
				default:
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			h, err := client.New(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			p := &riverGame{s: s}
			g := &mmoShell{
				mmoSession:          mmoSession{auth: a},
				mmoWorldView:        mmoWorldView{preview: p, cachedPreview: p},
				mmoNetwork:          mmoNetwork{api: h},
				mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			}
			defer g.closeFarmMovement()
			if !g.installMMOSnapshot(client.Loaded{Profile: profile(a), Farm: f}, s) {
				t.Fatal(g.notice)
			}
			g.openFarmMovement()
			pollStorageV2QA(t, g)
			old := g.movement.socket
			if old == nil || wsOpens.Load() != 1 {
				t.Fatal("missing actual farm WS")
			}
			stage.Store(1)
			g.reconnect()
			pollStorageV2QA(t, g)
			if g.preview != nil || g.loaded.Farm.FarmID != "" || g.movement.socket != nil || g.observedFloor[mmoCommandOwner{a.Account.ID, a.FarmID}] != 10 || wsOpens.Load() != 1 {
				t.Fatal("failed resync retained old gameplay view or mode", g.notice)
			}
			select {
			case <-old.Done():
			case <-time.After(time.Second):
				t.Fatal("old lease retained")
			}
			if failure == "refresh-stale" && (g.auth.AccessToken != rotated.AccessToken || refreshes.Load() != 1) {
				t.Fatal("refresh did not rotate once")
			}
			if failure != "refresh-stale" && refreshes.Load() != 0 {
				t.Fatal("unexpected refresh")
			}
			if g.auth.AccessToken != "" {
				g.logout()
				pollStorageV2QA(t, g)
			}
			stage.Store(2)
			g.username = a.Account.Username
			g.password = "synthetic-test-pass"
			g.submit()
			// A rendering-only synthetic cache supplied after submit; no
			// prior account atlas/state is reused. Test doesn't load art.
			g.cachedPreview = &riverGame{s: s}
			pollStorageV2QA(t, g)
			if g.preview != nil || g.loaded.Farm.FarmID != "" || g.lastRevision != 10 || g.movement.socket != nil || g.auth.Account != a.Account {
				t.Fatal("same-owner real re-login regressed")
			}
			g.logout()
			pollStorageV2QA(t, g)
			if g.cachedPreview != nil || g.preview != nil || g.auth.AccessToken != "" {
				t.Fatal("logout retained prior owner")
			}
			g.username = other.Account.Username
			g.password = "synthetic-test-pass"
			g.submit()
			fresh, err := decodeMMOFarm(fb)
			if err != nil {
				t.Fatal(err)
			}
			g.cachedPreview = &riverGame{s: fresh}
			pollStorageV2QA(t, g)
			if g.auth.Account != other.Account || g.loaded.Farm.FarmID != other.FarmID || g.lastRevision != 1 || g.preview == nil || g.movement.socket == nil || wsOpens.Load() != 2 || logins.Load() != 2 || logouts.Load() < 1 {
				t.Fatal("other owner inherited floor or missing wire roundtrip", g.notice)
			}
			if g.observedFloor[mmoCommandOwner{a.Account.ID, a.FarmID}] != 10 || g.observedFloor[g.commandOwner()] != 1 {
				t.Fatal("owner floor mixed")
			}
		})
	}
}

func pollStorageV2QA(t *testing.T, g *mmoShell) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for g.pending != nil {
		g.poll()
		if time.Now().After(deadline) {
			t.Fatal("transport witness timed out")
		}
		time.Sleep(time.Millisecond)
	}
}
