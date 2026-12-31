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
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Native visual witness: true HTTP/WS with a disposable server-side sweep
// fixture. The actual PG combined movement is tested separately via
// TestPostgresFarmClientMovement. No physical keyboard claim.
func TestMMOFarmMovementNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_MOVE_GPU") != "1" {
		t.Skip("opt-in native movement witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local assets/private output required")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	farm := mmoTestSnapshot(t)
	state, err := decodeMMOFarm(farm)
	if err != nil {
		t.Fatal(err)
	}
	token, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	a := client.Auth{Account: client.Account{ID: "qa-account", Username: "pink_qa"}, FarmID: farm.FarmID, AccessToken: token, RefreshToken: refresh, AccessExpiresAt: farm.ServerTime.Add(24 * time.Hour), RefreshExpiresAt: farm.ServerTime.Add(48 * time.Hour)}
	disconnect := make(chan struct{})
	var direct atomic.Int32
	var logout atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == protocol.RouteLogin {
			var p protocol.LoginRequest
			if json.NewDecoder(req.Body).Decode(&p) != nil || p.Username != "pink_qa" || p.Password != "qa-mock-pass-123!" {
				w.WriteHeader(400)
				return
			}
			_ = json.NewEncoder(w).Encode(a)
			return
		}
		if req.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteMe:
			_ = json.NewEncoder(w).Encode(client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"})
		case protocol.RouteFarm:
			_ = json.NewEncoder(w).Encode(farm)
		case protocol.RouteFarmWS:
			serveMovementWitness(w, req, state, farm.Revision, disconnect)
		case protocol.RouteFarmCommands:
			direct.Add(1)
			w.WriteHeader(400)
		case protocol.RouteLogout:
			logout.Store(true)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	api, err := client.New(mock.URL)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	sprites, _ := actors.Load(root)
	g := &mmoShell{
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		mmoPresentation:     mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
	}
	q := &movementGPUWitness{mmoNativeWitness: mmoNativeWitness{shell: g, out: out, width: width, height: height, started: time.Now()}, initial: state.Player, disconnect: disconnect, direct: &direct, logout: &logout}
	for _, d := range []struct {
		dir    protocol.Direction
		dx, dy float64
	}{{protocol.DirectionUp, 0, -42}, {protocol.DirectionDown, 0, 42}, {protocol.DirectionLeft, -42, 0}, {protocol.DirectionRight, 42, 0}} {
		if state.FarmSweepClear(state.Player, world.Vec{X: state.Player.X + d.dx, Y: state.Player.Y + d.dy}) {
			q.direction = d.dir
			break
		}
	}
	if q.direction == "" {
		t.Fatal("no safe direction in fixture")
	}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 5 || direct.Load() != 0 || !logout.Load() {
		t.Fatalf("movement witness phase=%d direct=%d logout=%v err=%v", q.phase, direct.Load(), logout.Load(), q.err)
	}
}
func serveMovementWitness(w http.ResponseWriter, req *http.Request, state *r.State, revision int64, disconnect <-chan struct{}) {
	conn, err := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(256)
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	in := make(chan protocol.MoveRequest, 1)
	go func() {
		for {
			kind, raw, e := conn.Read(ctx)
			if e != nil || kind != websocket.MessageText {
				cancel()
				return
			}
			q, e := protocol.DecodeMove(raw)
			if e != nil {
				cancel()
				return
			}
			select {
			case in <- q:
			case <-ctx.Done():
				return
			}
		}
	}()
	p := client.FarmPose{Type: "farm_pose", Generation: 7, Revision: revision, ServerTick: 1, X: state.Player.X, Y: state.Player.Y, Facing: protocol.DirectionDown}
	write := func() bool { b, _ := json.Marshal(p); return conn.Write(ctx, websocket.MessageText, b) == nil }
	if !write() {
		return
	}
	dir := protocol.DirectionStop
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-disconnect:
			return
		case q := <-in:
			if q.Seq > p.AckSeq {
				p.AckSeq = q.Seq
				dir = q.Direction
			}
		case <-tick.C:
			p.ServerTick++
			from := world.Vec{X: p.X, Y: p.Y}
			to := from
			switch dir {
			case protocol.DirectionUp:
				to.Y -= 5.25
			case protocol.DirectionDown:
				to.Y += 5.25
			case protocol.DirectionLeft:
				to.X -= 5.25
			case protocol.DirectionRight:
				to.X += 5.25
			}
			p.Moving = false
			if from != to && state.FarmSweepClear(from, to) {
				p.X, p.Y = to.X, to.Y
				p.Facing = dir
				p.Moving = true
			}
			if p.ServerTick%2 == 0 && !write() {
				return
			}
		}
	}
}

type movementGPUWitness struct {
	mmoNativeWitness
	initial    world.Vec
	direction  protocol.Direction
	disconnect chan struct{}
	direct     *atomic.Int32
	logout     *atomic.Bool
	stoppedAt  time.Time
}

func (q *movementGPUWitness) Update() error {
	if q.err != nil || q.phase == 5 {
		return e.Termination
	}
	if time.Since(q.started) > 60*time.Second {
		return fmt.Errorf("movement witness timeout %d", q.phase)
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
	if g.movement.socket != nil {
		if pose, ok := g.movement.socket.LatestPose(); ok {
			g.acceptFarmPose(pose)
		} else if q.phase == 3 {
			g.advanceFarmMovement()
		}
	}
	if !q.captured || g.pending != nil {
		return nil
	}
	switch q.phase {
	case 0:
		if g.movement.socket == nil || !g.movement.hasPose {
			return fmt.Errorf("socket not ready")
		}
		g.movement.socket.SetDirection(q.direction)
	case 1:
		g.movement.socket.SetDirection(protocol.DirectionStop)
		q.stoppedAt = time.Now()
	case 2:
		if g.preview.s.Player != q.initial {
			return fmt.Errorf("durable pose mutated")
		}
		g.commands.kind = protocol.CommandHarvest
		// This endpoint fixture owns movement only, not cadence. Verify
		// both stale and ahead pose revisions lock *new* targets/actions.
		base := g.movement.pose.Revision
		for _, bad := range []int64{base - 1, base + 1} {
			g.movement.pose.Revision = bad
			if g.farmMovementReady() {
				return fmt.Errorf("mismatched pose revision allowed")
			}
			if _, ok := g.targetMMOCell(640, 360); ok {
				return fmt.Errorf("mismatched pose target available")
			}
			g.newFarmCommand(r.At(59, 94))
			if g.pending != nil || q.direct.Load() != 0 {
				return fmt.Errorf("stale pose input bypass")
			}
		}
		g.movement.pose.Revision = base
		if !g.farmMovementReady() {
			return fmt.Errorf("equal pose revision not ready")
		}
		g.movement.actions = nil // explicit missing-adapter fallback witness
		g.newFarmCommand(r.At(59, 94))
		if g.pending != nil || q.direct.Load() != 0 {
			return fmt.Errorf("tool direct bypass")
		}
		close(q.disconnect)
	case 3:
		if !g.movement.hasPose || g.movement.pose.Moving || g.movement.lastVisual == q.initial {
			return fmt.Errorf("disconnect did not freeze latest verified feet")
		}
		g.logout()
	case 4:
		if g.auth.AccessToken != "" || g.preview != nil {
			return fmt.Errorf("logout retained world")
		}
	}
	q.phase++
	q.captured = false
	return nil
}
func (q *movementGPUWitness) Draw(dst *e.Image) {
	g := q.shell
	var before []byte
	if g.preview != nil {
		before, _ = json.Marshal(g.preview.s)
	}
	g.Draw(dst)
	if g.preview != nil {
		after, _ := json.Marshal(g.preview.s)
		if !bytes.Equal(before, after) {
			q.err = fmt.Errorf("movement renderer mutated projection")
			return
		}
	}
	if q.captured || g.pending != nil {
		return
	}
	switch q.phase {
	case 0:
		if g.preview == nil || !g.movement.hasPose {
			return
		}
	case 1:
		if !g.movement.hasPose || !g.movement.pose.Moving || world.Dist2(q.initial, g.movement.lastVisual) < 100 {
			return
		}
	case 2:
		if g.movement.pose.Moving || time.Since(q.stoppedAt) < 200*time.Millisecond || g.preview.walk {
			return
		}
	case 3:
		if g.movement.socket != nil {
			return
		}
	case 4:
		if g.preview != nil || !q.logout.Load() {
			return
		}
	}
	names := []string{"farm-pose-start", "farm-pose-walking", "farm-pose-stopped", "farm-pose-disconnected", "farm-pose-logout"}
	q.err = q.write(dst, names[q.phase])
	q.captured = q.err == nil
}
