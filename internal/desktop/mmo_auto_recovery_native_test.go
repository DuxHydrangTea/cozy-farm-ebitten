//go:build !js

package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestMMOAutoRecoveryFourClientsStaggeredOutage(t *testing.T) {
	f := mmoTestSnapshot(t)
	f.ModeCommandsBound = true
	state, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal(err)
	}
	type actor struct {
		a         client.Auth
		f         client.Farm
		profile   client.Profile
		reads, ws atomic.Int32
		g         *mmoShell
	}
	actors := make([]*actor, 4)
	byToken := map[string]*actor{}
	for i := range actors {
		token, e := auth.GenerateToken()
		if e != nil {
			t.Fatal(e)
		}
		refresh, e := auth.GenerateToken()
		if e != nil {
			t.Fatal(e)
		}
		a := client.Auth{Account: client.Account{ID: fmt.Sprintf("account-%d", i), Username: fmt.Sprintf("qa_%d", i)}, FarmID: fmt.Sprintf("farm-%d", i), AccessToken: token, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
		af := f
		af.FarmID = a.FarmID
		actors[i] = &actor{a: a, f: af, profile: client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}}
		byToken["Bearer "+token] = actors[i]
	}
	var posts, refreshes atomic.Int32
	var outage atomic.Bool
	firstDisconnect := make(chan struct{})
	secondDisconnect := make(chan struct{})
	var orderMu sync.Mutex
	var readsOrder []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == protocol.RouteRefresh {
			refreshes.Add(1)
			w.WriteHeader(401)
			return
		}
		x := byToken[req.Header.Get("Authorization")]
		if x == nil {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case protocol.RouteMe:
			if outage.Load() {
				w.WriteHeader(503)
				return
			}
			json.NewEncoder(w).Encode(x.profile)
		case protocol.RouteFarm:
			x.reads.Add(1)
			orderMu.Lock()
			readsOrder = append(readsOrder, x.a.Account.ID)
			orderMu.Unlock()
			json.NewEncoder(w).Encode(x.f)
		case protocol.RouteFarmWS:
			n := x.ws.Add(1)
			d := firstDisconnect
			if n > 1 {
				d = secondDisconnect
			}
			serveMovementWitness(w, req, state, x.f.Revision, d)
		default:
			posts.Add(1)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	for _, x := range actors {
		api, e := client.New(srv.URL)
		if e != nil {
			t.Fatal(e)
		}
		private, e := decodeMMOFarm(x.f)
		if e != nil {
			t.Fatal(e)
		}
		p := &riverGame{s: private}
		g := &mmoShell{
			mmoSession:          mmoSession{auth: x.a},
			mmoWorldView:        mmoWorldView{preview: p, cachedPreview: p},
			mmoNetwork:          mmoNetwork{api: api},
			mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		}
		x.g = g
		defer g.closeFarmMovement()
		if !g.installMMOSnapshot(client.Loaded{Profile: x.profile, Farm: x.f}, private) {
			t.Fatal(g.notice)
		}
		g.openFarmMovement()
		pollStorageV2QA(t, g)
		if g.movement.socket == nil {
			t.Fatal("initial actual WS")
		}
	}
	outage.Store(true)
	close(firstDisconnect)
	for _, x := range actors {
		select {
		case <-x.g.movement.socket.Done():
		case <-time.After(time.Second):
			t.Fatal("idle WS did not drop")
		}
	}
	now := time.Now()
	due := map[time.Time]bool{}
	for _, x := range actors {
		g := x.g
		if !g.tickMMORecovery(now) || g.preview != nil || g.movement.socket != nil || g.pending != nil || !g.recovery.active {
			t.Fatal("idle drop not quarantined")
		}
		d := g.recovery.next
		if !d.After(now) || d.Sub(now) > 500*time.Millisecond || due[d] {
			t.Fatal("initial retries not staggered/bounded", d.Sub(now))
		}
		due[d] = true
	}
	// Each due time produces exactly one blocked network attempt. Ticks before
	// deadline and while the single worker is active cannot spawn another.
	for _, x := range actors {
		g := x.g
		d := g.recovery.next
		g.tickMMORecovery(d.Add(-time.Millisecond))
		if g.pending != nil {
			t.Fatal("early retry")
		}
		g.tickMMORecovery(d)
		pending := g.pending
		if pending == nil {
			t.Fatal("no scheduled recovery")
		}
		g.tickMMORecovery(d.Add(time.Millisecond))
		if g.pending != pending {
			t.Fatal("overlapping worker")
		}
		pollStorageV2QA(t, g)
		g.tickMMORecovery(d.Add(5 * time.Millisecond))
		if !g.recovery.next.After(d) || g.preview != nil || g.movement.socket != nil {
			t.Fatal("outage exposed stale state")
		}
	}
	outage.Store(false)
	for step := 0; step < 30; step++ {
		now = now.Add(time.Second)
		for _, x := range actors {
			g := x.g
			g.tickMMORecovery(now)
			pollStorageV2QA(t, g)
		}
	}
	for _, x := range actors {
		g := x.g
		if g.recovery.active || g.auth != x.a || g.preview == nil || g.loaded.Farm.FarmID != x.a.FarmID || g.movement.socket == nil || !g.farmNeutral || x.ws.Load() != 2 || x.reads.Load() != 1 {
			t.Fatal("failed exact owner reconnect", x.a.Account.ID, g.notice, x.ws.Load(), x.reads.Load())
		}
	}
	if posts.Load() != 0 || refreshes.Load() != 0 || len(readsOrder) != 4 {
		t.Fatal("unexpected mutation/refresh/read burst", posts.Load(), refreshes.Load(), readsOrder)
	}
}

func TestMMOAutoRecoveryForeignOwnerAndSessionReset(t *testing.T) {
	f := mmoTestSnapshot(t)
	token, _ := auth.GenerateToken()
	refresh, _ := auth.GenerateToken()
	a := client.Auth{Account: client.Account{ID: "qa-a", Username: "qa_alpha"}, FarmID: f.FarmID, AccessToken: token, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == protocol.RouteMe {
			json.NewEncoder(w).Encode(client.Profile{Account: client.Account{ID: "foreign", Username: "qa_beta"}, FarmID: "foreign", AppearanceID: protocol.DefaultAppearanceKey})
			return
		}
		t.Error("foreign account reached farm")
		w.WriteHeader(403)
	}))
	defer srv.Close()
	api, e := client.New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	g := &mmoShell{
		mmoSession:      mmoSession{auth: a},
		mmoNetwork:      mmoNetwork{api: api},
		mmoOwnerRecords: mmoOwnerRecords{acknowledgedFloor: map[mmoCommandOwner]int64{{a.Account.ID, a.FarmID}: 9}},
	}
	now := time.Now()
	g.tickMMORecovery(now)
	oldEpoch := g.sessionEpoch
	due := g.recovery.next
	g.tickMMORecovery(due)
	pollStorageV2QA(t, g)
	if g.auth.AccessToken != "" || g.preview != nil || g.recovery.active || g.sessionEpoch == oldEpoch || g.acknowledgedFloor[mmoCommandOwner{a.Account.ID, a.FarmID}] != 9 || calls.Load() != 1 {
		t.Fatal("foreign response not terminal/owner floor lost", g.notice)
	}
	g.tickMMORecovery(due.Add(time.Minute))
	if calls.Load() != 1 {
		t.Fatal("old owner retried after reset")
	}
}

func TestMMOAutoRecoveryLogoutCancelsPendingAndNewEpoch(t *testing.T) {
	f := mmoTestSnapshot(t)
	f.ModeCommandsBound = true
	token, _ := auth.GenerateToken()
	refresh, _ := auth.GenerateToken()
	nextToken, _ := auth.GenerateToken()
	nextRefresh, _ := auth.GenerateToken()
	a := client.Auth{Account: client.Account{ID: "qa-logout", Username: "qa_logout"}, FarmID: f.FarmID, AccessToken: token, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
	next := a
	next.AccessToken, next.RefreshToken = nextToken, nextRefresh
	profile := client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
	entered, canceled := make(chan struct{}), make(chan struct{})
	var oldReads, newReads, logouts, farms atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case protocol.RouteMe:
			if req.Header.Get("Authorization") == "Bearer "+token {
				if oldReads.Add(1) == 1 {
					close(entered)
					<-req.Context().Done()
					close(canceled)
				}
				return
			}
			if req.Header.Get("Authorization") != "Bearer "+nextToken {
				t.Error("wrong new owner token")
				w.WriteHeader(401)
				return
			}
			newReads.Add(1)
			json.NewEncoder(w).Encode(profile)
		case protocol.RouteLogout:
			if req.Header.Get("Authorization") != "Bearer "+token {
				t.Error("wrong logout token")
			}
			logouts.Add(1)
			w.WriteHeader(204)
		case protocol.RouteFarm:
			if req.Header.Get("Authorization") != "Bearer "+nextToken {
				t.Error("old canceled attempt reached farm")
			}
			farms.Add(1)
			json.NewEncoder(w).Encode(f)
		default:
			t.Error("unexpected economic POST or refresh")
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	api, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	g := &mmoShell{
		mmoSession: mmoSession{auth: a},
		mmoNetwork: mmoNetwork{api: api},
	}
	now := time.Now()
	g.tickMMORecovery(now)
	oldEpoch := g.sessionEpoch
	g.tickMMORecovery(g.recovery.next)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not enter read")
	}
	g.logoutMMORecovery()
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("logout did not cancel old GET")
	}
	pollStorageV2QA(t, g)
	if g.auth.AccessToken != "" || g.preview != nil || g.cachedPreview != nil || g.sessionEpoch == oldEpoch || g.recovery.active || logouts.Load() != 1 {
		t.Fatal("logout did not retire old session")
	}
	g.tickMMORecovery(now.Add(time.Minute))
	if oldReads.Load() != 1 || farms.Load() != 0 {
		t.Fatal("old recovery restarted")
	}
	// Install a synthetic same-owner subsequent authenticated session, not a
	// credential replay. The prior canceled result cannot install into it.
	g.auth = next
	// Fresh empty renderer shell for this synthetic no-assets session. The
	// old renderer has already been proven nil above; no old state is reused.
	g.cachedPreview = &riverGame{}
	g.tickMMORecovery(now.Add(2 * time.Minute))
	if g.recovery.epoch != g.sessionEpoch || g.recovery.epoch == oldEpoch {
		t.Fatal("old epoch reused")
	}
	g.tickMMORecovery(g.recovery.next)
	pollStorageV2QA(t, g)
	g.tickMMORecovery(now.Add(3 * time.Minute))
	if g.auth != next || g.preview == nil || g.recovery.active || newReads.Load() != 1 || farms.Load() != 1 || oldReads.Load() != 1 {
		t.Fatal("new session not isolated", g.notice)
	}
}
