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

// The native capture uses the real desktop renderer and real HTTP transport,
// with a disposable in-memory domain farm. PostgreSQL is separately covered
// by TestPostgresClientVerticalSlice. No user account or save is opened.
func TestMMOCommandNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_COMMAND_GPU") != "1" {
		t.Skip("opt-in native GPU witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("need local authorized assets and private output")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	epoch := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)
	initial, err := domain.NewFarm(context.Background(), epoch)
	if err != nil {
		t.Fatal(err)
	}
	access, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	fixture := &commandGPUFixture{farm: initial, now: epoch, receipts: map[string]gpuReceipt{}, auth: client.Auth{
		Account: client.Account{ID: "qa-account", Username: "pink_qa"}, FarmID: "qa-farm",
		AccessToken: access, AccessExpiresAt: epoch.Add(time.Hour * 24),
		RefreshToken: refresh, RefreshExpiresAt: epoch.Add(time.Hour * 48),
	}}
	server := httptest.NewServer(http.HandlerFunc(fixture.serve))
	defer server.Close()
	api, err := client.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	sprites, _ := actors.Load(root)
	q := &commandGPUWitness{
		mmoNativeWitness: mmoNativeWitness{shell: &mmoShell{
			mmoNetwork:      mmoNetwork{api: api},
			mmoPresentation: mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
		}, out: out, width: width, height: height, started: time.Now()},
		fixture: fixture, tile: r.At(59, 94),
	}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 10 {
		t.Fatalf("native command witness phase=%d err=%v", q.phase, q.err)
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.revision != 5 || len(fixture.receipts) != 5 || fixture.replayed != 1 || !fixture.logout {
		t.Fatalf("expected 5 mutations, 1 replay, logout; revision=%d receipts=%d replay=%d logout=%v", fixture.revision, len(fixture.receipts), fixture.replayed, fixture.logout)
	}
}

type gpuReceipt struct {
	request  protocol.CommandRequest
	response protocol.CommandResponse
}
type commandGPUFixture struct {
	mu           sync.Mutex
	farm         domain.Farm
	now          time.Time
	auth         client.Auth
	revision     int64
	receipts     map[string]gpuReceipt
	drop, logout bool
	replayed     int
}

func (f *commandGPUFixture) advance(now time.Time, drop bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.drop = now, drop
}
func (f *commandGPUFixture) serve(w http.ResponseWriter, req *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fail := func(status int, code protocol.ErrorCode) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(code))
	}
	if req.URL.Path == protocol.RouteLogin {
		var p protocol.LoginRequest
		if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&p) != nil || p.Username != "pink_qa" || p.Password != "qa-mock-pass-123!" {
			fail(401, protocol.CodeInvalidCredentials)
			return
		}
		_ = json.NewEncoder(w).Encode(f.auth)
		return
	}
	if req.Header.Get("Authorization") != "Bearer "+f.auth.AccessToken || f.logout {
		fail(401, protocol.CodeUnauthenticated)
		return
	}
	switch req.URL.Path {
	case protocol.RouteMe:
		_ = json.NewEncoder(w).Encode(client.Profile{Account: f.auth.Account, FarmID: f.auth.FarmID, AppearanceID: "default"})
	case protocol.RouteFarm:
		_ = json.NewEncoder(w).Encode(client.Farm{FarmID: f.auth.FarmID, SchemaVersion: f.farm.SchemaVersion, Revision: f.revision, ServerTime: f.now, LastSimulatedAt: f.farm.LastSimulatedAt, Snapshot: f.farm.Data})
	case protocol.RouteFarmCommands:
		q, err := protocol.DecodeCommand(req.Body)
		if err != nil {
			fail(400, protocol.CodeInvalidRequest)
			return
		}
		if old, ok := f.receipts[q.RequestID]; ok {
			if old.request.ExpectedRevision != q.ExpectedRevision || old.request.Type != q.Type || !bytes.Equal(old.request.Payload, q.Payload) {
				fail(409, protocol.CodeRequestConflict)
				return
			}
			f.replayed++
			_ = json.NewEncoder(w).Encode(old.response)
			return
		}
		if q.ExpectedRevision != f.revision {
			fail(409, protocol.CodeStaleRevision)
			return
		}
		next, result, err := domain.Execute(req.Context(), f.farm, f.now, domain.Command{Type: string(q.Type), Payload: q.Payload})
		if err != nil {
			fail(400, protocol.CodeInvalidAction)
			return
		}
		raw, _ := json.Marshal(result)
		f.farm = next
		f.revision++
		response := protocol.CommandResponse{Revision: f.revision, ServerTime: f.now, Result: raw}
		f.receipts[q.RequestID] = gpuReceipt{q, response}
		if f.drop {
			f.drop = false
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		_ = json.NewEncoder(w).Encode(response)
	case protocol.RouteLogout:
		f.logout = true
		w.WriteHeader(204)
	default:
		fail(404, protocol.CodeNotFound)
	}
}

type commandGPUWitness struct {
	mmoNativeWitness
	fixture    *commandGPUFixture
	tile       r.Cell
	epoch      time.Time
	initialQty int
}

func (q *commandGPUWitness) click(kind protocol.CommandType) error {
	g := q.shell
	g.commands.kind = kind
	cam := g.preview.cameraPixels()
	x, y := q.tile.Col*r.Tile*2-cam.x+16, q.tile.Row*r.Tile*2-cam.y+16
	target, ok := g.targetMMOCell(x, y)
	if !ok || target != q.tile {
		return fmt.Errorf("target mapping wrong: %v %v", target, ok)
	}
	// Same path the real pointer handler calls after identifying a tile.
	g.newFarmCommand(target)
	if g.pending == nil {
		return fmt.Errorf("command not started: %s", g.notice)
	}
	return nil
}
func (q *commandGPUWitness) Update() error {
	if q.err != nil || q.phase == 10 {
		return e.Termination
	}
	if time.Since(q.started) > 80*time.Second {
		return fmt.Errorf("native command timeout phase %d", q.phase)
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
	if g.pending != nil || !q.captured {
		return nil
	}
	if q.phase < 9 && g.preview == nil {
		return fmt.Errorf("preview missing: %s", g.notice)
	}
	switch q.phase {
	case 0:
		q.epoch = g.loaded.Farm.ServerTime
		q.initialQty = g.preview.s.BagQty(r.ProduceItem(r.CropWheat))
		if err := q.click(protocol.CommandSow); err != nil {
			return err
		}
	case 1:
		if g.loaded.Farm.Revision != 1 || !g.preview.s.Fields[q.tile.ID()].Planted {
			return fmt.Errorf("sow not committed: %s", g.notice)
		}
		if err := q.click(protocol.CommandWater); err != nil {
			return err
		}
	case 2:
		if g.loaded.Farm.Revision != 2 || g.preview.s.Fields[q.tile.ID()].Moist != 100 {
			return fmt.Errorf("water not committed: %s", g.notice)
		}
		q.fixture.advance(q.epoch.Add(299*time.Minute), false)
		if err := q.click(protocol.CommandHarvest); err != nil {
			return err
		}
	case 3:
		if g.loaded.Farm.Revision != 2 || g.commands.retry != nil || !g.preview.s.Fields[q.tile.ID()].Planted {
			return fmt.Errorf("early harvest accepted")
		}
		q.fixture.advance(q.epoch.Add(301*time.Minute), true)
		if err := q.click(protocol.CommandHarvest); err != nil {
			return err
		}
	case 4:
		if g.commands.retry == nil || g.loaded.Farm.Revision != 2 || g.preview.s.BagQty(r.ProduceItem(r.CropWheat)) != q.initialQty {
			return fmt.Errorf("unknown result changed preview")
		}
		g.sendFarmCommand(*g.commands.retry)
	case 5:
		if g.loaded.Farm.Revision != 3 || g.commands.retry != nil || g.preview.s.BagQty(r.ProduceItem(r.CropWheat)) != q.initialQty+100 {
			return fmt.Errorf("harvest duplicate/missing: %s", g.notice)
		}
		g.updateMMOShipping(mmoInventoryBox.x+10, mmoInventoryBox.y+10, true, false)
		if !g.shipping.open {
			return fmt.Errorf("F2 overlay did not open")
		}
		for i, id := range g.shipItems() {
			if id == r.ProduceItem(r.CropWheat) {
				g.shipping.page = i / mmoShipPageSize
				b := mmoShipRow(i % mmoShipPageSize)
				g.updateMMOShipping(b.x+10, b.y+10, true, false)
				break
			}
		}
		if g.shipping.item != r.ProduceItem(r.CropWheat) {
			return fmt.Errorf("wrong shipping selection")
		}
		g.updateMMOShipping(mmoShipPresets[1].x+10, mmoShipPresets[1].y+10, true, false)
		for i := 0; i < 30; i++ {
			g.updateMMOShipping(mmoShipPresets[4].x+10, mmoShipPresets[4].y+10, true, false)
		}
	case 6:
		if g.shipping.count != 40 {
			return fmt.Errorf("quantity preset mapping")
		}
		g.updateMMOShipping(mmoShipConfirm.x+10, mmoShipConfirm.y+10, true, false)
		if g.pending == nil {
			return fmt.Errorf("shipment not sent")
		}
	case 7:
		if g.loaded.Farm.Revision != 4 || g.preview.s.BagQty(r.ProduceItem(r.CropWheat)) != q.initialQty+60 || g.preview.s.ShipQty(r.ProduceItem(r.CropWheat)) != 40 {
			return fmt.Errorf("shipment result")
		}
		g.updateMMOShipping(mmoShipTake.x+10, mmoShipTake.y+10, true, false)
		g.updateMMOShipping(mmoShipPresets[1].x+10, mmoShipPresets[1].y+10, true, false)
		g.updateMMOShipping(mmoShipConfirm.x+10, mmoShipConfirm.y+10, true, false)
		if g.pending == nil {
			return fmt.Errorf("withdraw not sent")
		}
	case 8:
		if g.loaded.Farm.Revision != 5 || g.preview.s.BagQty(r.ProduceItem(r.CropWheat)) != q.initialQty+70 || g.preview.s.ShipQty(r.ProduceItem(r.CropWheat)) != 30 {
			return fmt.Errorf("withdraw result")
		}
		g.logout()
	case 9:
		if g.preview != nil || g.auth.AccessToken != "" {
			return fmt.Errorf("logout retained state")
		}
	}
	q.phase++
	q.captured = false
	return nil
}
func (q *commandGPUWitness) Draw(dst *e.Image) {
	g := q.shell
	var before []byte
	if g.preview != nil {
		before, _ = json.Marshal(g.preview.s)
	}
	g.Draw(dst)
	if g.preview != nil {
		after, _ := json.Marshal(g.preview.s)
		if !bytes.Equal(before, after) {
			q.err = fmt.Errorf("render mutated snapshot")
			return
		}
	}
	if q.captured || g.pending != nil || q.phase < 9 && g.preview == nil {
		return
	}
	names := []string{"m2-start", "m2-sown", "m2-watered", "m2-early", "m2-retry", "m2-harvest", "m2-ship-choice", "m2-ship-queued", "m2-ship-withdraw", "m2-logout"}
	if q.phase < len(names) {
		q.err = q.write(dst, names[q.phase])
		q.captured = q.err == nil
	}
}
