//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Native visual witness of the real bound HTTP adapter against disposable
// mock transport + real domain lock/impact. Actual backend cadence/PG is
// separately gated; no physical keyboard click or real account is claimed.
func TestMMOCadenceNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_CADENCE_GPU") != "1" {
		t.Skip("opt-in cadence native witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local assets/private output required")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	now := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)
	farm, e1 := domain.NewFarm(context.Background(), now)
	if e1 != nil {
		t.Fatal(e1)
	}
	state, e1 := domain.Decode(farm)
	if e1 != nil {
		t.Fatal(e1)
	}
	access, e1 := auth.GenerateToken()
	if e1 != nil {
		t.Fatal(e1)
	}
	refresh, e1 := auth.GenerateToken()
	if e1 != nil {
		t.Fatal(e1)
	}
	a := client.Auth{Account: client.Account{ID: "qa-account", Username: "pink_qa"}, FarmID: "qa-farm", AccessToken: access, RefreshToken: refresh, AccessExpiresAt: now.Add(24 * time.Hour), RefreshExpiresAt: now.Add(48 * time.Hour)}
	f := &cadenceNativeFixture{auth: a, farm: farm, epoch: now, started: time.Now(), state: state, disconnect: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	defer srv.Close()
	api, e1 := client.New(srv.URL)
	if e1 != nil {
		t.Fatal(e1)
	}
	face, e1 := riverSessionFace(nil)
	if e1 != nil {
		t.Fatal(e1)
	}
	sprites, _ := actors.Load(root)
	g := &mmoShell{
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		mmoPresentation:     mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
	}
	q := &cadenceNativeWitness{mmoNativeWitness: mmoNativeWitness{shell: g, out: out, width: width, height: height, started: time.Now()}, fixture: f, tile: r.At(59, 94)}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if e1 = e.RunGame(q); e1 != nil {
		t.Fatal(e1)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if q.err != nil || q.phase != 4 || f.commits != 1 || f.direct != 0 || !f.logout {
		t.Fatalf("cadence visual phase=%d commits=%d direct=%d err=%v", q.phase, f.commits, f.direct, q.err)
	}
}

type cadenceNativeFixture struct {
	mu                         sync.Mutex
	auth                       client.Auth
	farm                       domain.Farm
	state                      *r.State
	epoch, started, armed, due time.Time
	intent                     domain.ToolIntent
	lock                       domain.ToolLock
	req                        protocol.ToolActionRequest
	receipt                    *protocol.CommandResponse
	revision                   int64
	commits, direct            int
	logout                     bool
	disconnect                 chan struct{}
}

func (f *cadenceNativeFixture) now() time.Time { return f.epoch.Add(time.Since(f.started)) }
func (f *cadenceNativeFixture) serve(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if req.URL.Path == protocol.RouteLogin {
		var p protocol.LoginRequest
		if json.NewDecoder(req.Body).Decode(&p) != nil || p.Username != "pink_qa" || p.Password != "qa-mock-pass-123!" {
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(f.auth)
		return
	}
	if req.Header.Get("Authorization") != "Bearer "+f.auth.AccessToken {
		w.WriteHeader(401)
		return
	}
	if req.URL.Path == protocol.RouteFarmWS {
		f.mu.Lock()
		rev := f.revision
		f.mu.Unlock()
		serveMovementWitness(w, req, f.state, rev, f.disconnect)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func() {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(protocol.CodeInvalidAction))
	}
	switch req.URL.Path {
	case protocol.RouteMe:
		_ = json.NewEncoder(w).Encode(client.Profile{Account: f.auth.Account, FarmID: f.auth.FarmID, AppearanceID: "default"})
		return
	case protocol.RouteFarm:
		_ = json.NewEncoder(w).Encode(client.Farm{FarmID: f.auth.FarmID, SchemaVersion: f.farm.SchemaVersion, Revision: f.revision, ServerTime: f.now(), LastSimulatedAt: f.farm.LastSimulatedAt, Snapshot: f.farm.Data})
		return
	case protocol.RouteFarmCommands:
		f.direct++
		fail()
		return
	case protocol.RouteLogout:
		f.logout = true
		w.WriteHeader(204)
		return
	}
	if req.Header.Get("X-Cozy-Farm-Generation") != "7" {
		fail()
		return
	}
	q, err := protocol.DecodeToolAction(req.Body)
	if err != nil {
		fail()
		return
	}
	if f.receipt != nil && q.RequestID == f.req.RequestID {
		_ = json.NewEncoder(w).Encode(f.receipt)
		return
	}
	now := f.now()
	ack := protocol.FarmActionAck{Type: "farm_action_ack", RequestID: q.RequestID, Generation: 7, Revision: q.ExpectedRevision, ServerTime: now}
	switch req.URL.Path {
	case "/api/v1/farm/action/arm":
		if q.ExpectedRevision != f.revision || f.req.RequestID != "" {
			fail()
			return
		}
		intent, e := domain.PrepareToolIntent(q)
		if e != nil {
			fail()
			return
		}
		lock, e := domain.LockTool(f.state, f.state.Player, intent)
		if e != nil {
			fail()
			return
		}
		f.req = q
		f.intent = intent
		f.lock = lock
		f.armed = now
		ack.Phase = protocol.ActionArmed
		v := now.Add(10 * time.Second)
		ack.ExpiresAt = &v
	case "/api/v1/farm/action/release", "/api/v1/farm/action/status":
		if q.RequestID != f.req.RequestID || q.ExpectedRevision != f.req.ExpectedRevision || q.Type != f.req.Type || !bytes.Equal(q.Payload, f.req.Payload) {
			fail()
			return
		}
		if req.URL.Path == "/api/v1/farm/action/release" && f.due.IsZero() {
			f.due = now.Add(f.intent.ImpactDelay())
		}
		if f.due.IsZero() {
			fail()
			return
		}
		if now.Before(f.due) {
			ack.Phase = protocol.ActionScheduled
			v := f.due
			ex := v.Add(5 * time.Second)
			ack.ImpactAt = &v
			ack.ExpiresAt = &ex
		} else {
			next, res, e := domain.ExecuteToolImpact(req.Context(), f.farm, now, f.lock, f.due.Sub(f.armed))
			if e != nil {
				fail()
				return
			}
			f.farm = next
			f.revision++
			f.commits++
			raw, _ := json.Marshal(res)
			f.receipt = &protocol.CommandResponse{Revision: f.revision, ServerTime: now, Result: raw}
			_ = json.NewEncoder(w).Encode(f.receipt)
			return
		}
	default:
		fail()
		return
	}
	_ = json.NewEncoder(w).Encode(ack)
}

type cadenceNativeWitness struct {
	mmoNativeWitness
	fixture *cadenceNativeFixture
	tile    r.Cell
}

func (q *cadenceNativeWitness) Update() error {
	if q.err != nil || q.phase == 4 {
		return e.Termination
	}
	if time.Since(q.started) > 60*time.Second {
		return fmt.Errorf("cadence witness timeout %d", q.phase)
	}
	g := q.shell
	g.frame++
	g.poll()
	if q.phase == 0 && g.auth.AccessToken == "" && g.pending == nil {
		g.username = "pink_qa"
		g.password = "qa-mock-pass-123!"
		g.submit()
		return nil
	}
	g.advanceFarmMovement()
	g.advanceCadence(false, false)
	if !q.captured || g.pending != nil {
		return nil
	}
	switch q.phase {
	case 0:
		g.commands.kind = protocol.CommandSow
		g.newFarmCommand(q.tile)
		if g.pending == nil {
			return fmt.Errorf("arm not started: %s", g.notice)
		}
		g.advanceCadence(true, false)
	case 1:
		if g.preview.s.Fields[q.tile.ID()].Planted {
			return fmt.Errorf("optimistic sow")
		}
	case 2:
		if !g.preview.s.Fields[q.tile.ID()].Planted || g.preview.s.BagQty(r.SeedItem(r.CropWheat)) != 11 {
			return fmt.Errorf("committed snapshot wrong")
		}
		if v := g.cadence.feel.impact; v.witness.id == "" || v.fx.cell != q.tile || !v.fx.gesture {
			return fmt.Errorf("committed sow had no exact visual witness: %+v", v)
		}
		g.logout()
	case 3:
		if g.preview != nil {
			return fmt.Errorf("logout retained")
		}
	}
	q.phase++
	q.captured = false
	return nil
}
func (q *cadenceNativeWitness) Draw(dst *e.Image) {
	g := q.shell
	var before []byte
	if g.preview != nil {
		before, _ = json.Marshal(g.preview.s)
	}
	g.Draw(dst)
	if g.preview != nil {
		after, _ := json.Marshal(g.preview.s)
		if !bytes.Equal(before, after) {
			q.err = fmt.Errorf("visual mutated snapshot")
			return
		}
	}
	if q.captured || g.pending != nil {
		return
	}
	switch q.phase {
	case 0:
		if !g.farmMovementReady() {
			return
		}
	case 1:
		if !g.cadenceVisualActive() || g.preview == nil || g.preview.s.Fields[q.tile.ID()].Planted {
			return
		}
	case 2:
		if g.cadencePending() || g.preview == nil || !g.preview.s.Fields[q.tile.ID()].Planted {
			return
		}
	case 3:
		if g.preview != nil || g.auth.AccessToken != "" {
			return
		}
	}
	names := []string{"cadence-before", "cadence-swing-pending", "cadence-committed", "cadence-logout"}
	q.err = q.write(dst, names[q.phase])
	q.captured = q.err == nil
}
