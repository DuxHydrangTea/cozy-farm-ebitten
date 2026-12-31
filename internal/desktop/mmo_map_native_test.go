//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func mapWitnessPose(t *testing.T, s *r.State) world.Vec {
	t.Helper()
	for _, d := range []r.Cell{r.At(0, 1), r.At(0, -1), r.At(1, 0), r.At(-1, 0)} {
		p := world.Vec{X: s.Player.X + float64(d.Col*r.Tile), Y: s.Player.Y + float64(d.Row*r.Tile)}
		if s.FarmSweepClear(s.Player, p) {
			return p
		}
	}
	t.Fatal("no legal distinct pose")
	return s.Player
}
func TestMMOFarmMapActualWireOwnedRefreshAndNeutral(t *testing.T) {
	f := mmoTestSnapshot(t)
	state, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal(err)
	}
	wireState := *state
	wireState.Player = mapWitnessPose(t, state)
	access, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := auth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	a := client.Auth{Account: client.Account{ID: "qa", Username: "tester"}, FarmID: f.FarmID, AccessToken: access, RefreshToken: refresh, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
	profile := client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
	var reads, commands atomic.Int32
	disconnect := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("Authorization") != "Bearer "+a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch q.URL.Path {
		case protocol.RouteMe:
			json.NewEncoder(w).Encode(profile)
		case protocol.RouteFarm:
			reads.Add(1)
			if q.Header.Get(protocol.FarmViewHeader) != "" {
				t.Error("idle read inside F4")
			}
			json.NewEncoder(w).Encode(f)
		case protocol.RouteFarmWS:
			serveMovementWitness(w, q, &wireState, f.Revision, disconnect)
		default:
			commands.Add(1)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	api, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := api.OpenFarmSocket(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	p := &riverGame{s: state}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoWorldView:        mmoWorldView{loaded: client.Loaded{Profile: profile, Farm: f}, preview: p, cachedPreview: p, lastRevision: f.Revision, hasRevision: true},
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true, socket: socket}},
	}
	waitViewTestStopped(g)
	if !g.beginMMOFarmMap(time.Now()) {
		t.Fatal("F4 failed")
	}
	pose, ok := g.currentFarmMapLease()
	if !ok {
		waitViewTestStopped(g)
		pose, ok = g.currentFarmMapLease()
	}
	if !ok {
		t.Fatal("no fresh atomic stop")
	}
	g.startFarmMapRead(pose, time.Now())
	limit := time.Now().Add(3 * time.Second)
	for g.pending != nil && time.Now().Before(limit) {
		g.poll()
		time.Sleep(time.Millisecond)
	}
	if g.pending != nil || g.farmMap.phase != "matching" || reads.Load() != 1 || commands.Load() != 0 {
		t.Fatal("not one owned full GET", g.notice, reads.Load())
	}
	for time.Now().Before(limit) && !g.openMatchedFarmMap(time.Now()) {
		time.Sleep(time.Millisecond)
	}
	if g.farmMap.phase != "open" || !g.currentMapPresentation() || !g.preview.mapOpen || g.farmMap.pose.X != wireState.Player.X || g.farmMap.pose.Y != wireState.Player.Y || g.preview.s.Player != state.Player {
		t.Fatal("bad authoritative pose", g.notice)
	}
	canonical, _ := json.Marshal(g.preview.s)
	frame, follow, cam, ptr := p.frame, p.follow, p.cameraPixels(), p.s
	g.withMMOMapPose(p, g.farmMap.pose, g.farmMap.observed, func() {
		if p.s != ptr || p.renderState().Player != wireState.Player || p.frame == frame && g.farmMap.observed.Unix()%86400 != 0 {
			t.Fatal("not exact live feet/UTC cosmetic frame")
		}
		p.stepRiverMapPin(riverMapPinInput{jpeg: true})
	})
	raw, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(canonical, raw) || p.s != ptr || p.frame != frame || p.follow != follow || p.cameraPixels() != cam || p.farmJPEG.phase != farmJPEGQueued {
		t.Fatal("read-only map presentation or request mutated canonical state")
	}
	// Explicit map denies periodic GET, no cadence/local mutation and
	// closing consumes queued export before any GPU draw can write a file.
	waitViewTestStopped(g)
	idleNow := time.Now()
	g.movement.at = idleNow
	g.farmView.next = idleNow.Add(-time.Second)
	g.tickMMOFarmView(idleNow, true)
	if g.pending != nil || reads.Load() != 1 {
		t.Fatal("periodic GET in modal")
	}
	if !g.updateMMOFarmMap(false, time.Now()) || g.farmMap.phase != "" || p.mapOpen || p.farmJPEG.phase != farmJPEGIdle || !g.farmNeutral {
		t.Fatal("focus loss did not disarm map/JPEG/neutral")
	}
	if commands.Load() != 0 {
		t.Fatal("unexpected mutation")
	}
}

func TestMMOMapJPEGNativeRenderer(t *testing.T) {
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("opt-in authorized local art; native renderer only")
	}
	f := mmoTestSnapshot(t)
	s, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal(err)
	}
	pos := mapWitnessPose(t, s)
	pose := client.FarmPose{Generation: 7, Revision: f.Revision, X: pos.X, Y: pos.Y, Facing: protocol.DirectionRight}
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	p := &riverGame{s: s, dir: r.At(1, 0), moving: -1, frame: 137, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	p.route = s.VisitorRoute()
	if err = p.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	p.follow.reset(s.Player)
	p.mapOpen = true
	p.mapRain = s.ForecastRain()
	before, _ := json.Marshal(s)
	cam, follow, frame, oldView := p.cameraPixels(), p.follow, p.frame, p.view
	outdir := t.TempDir()
	var views mmoWorldView
	witness := &farmJPEGNativeWitness{g: p}
	witness.check = func() error {
		var pixels *image.RGBA
		var captureErr error
		views.withMMOMapPose(p, pose, f.ServerTime, func() {
			if p.s != s || p.renderState().Player != pos {
				captureErr = fmt.Errorf("wrong presentation pose")
				return
			}
			screen := e.NewImage(1280, 720)
			defer screen.Deallocate()
			p.drawRiverMap(screen)
			pixels, captureErr = p.captureFarmJPEGFrame()
		})
		if captureErr != nil {
			return captureErr
		}
		if pixels.Bounds() != image.Rect(0, 0, 3200, 2048) {
			return fmt.Errorf("bad bounds")
		}
		for i := 3; i < len(pixels.Pix); i += 4 {
			if pixels.Pix[i] != 255 {
				return fmt.Errorf("transparent world pixel %d", i/4)
			}
		}
		after, _ := json.Marshal(s)
		if p.s != s || !bytes.Equal(before, after) || p.cameraPixels() != cam || p.follow != follow || p.frame != frame || p.view != oldView || p.path != "" {
			return fmt.Errorf("capture modified canonical state, camera, view, frame, or created local save")
		}
		data, err := encodeFarmJPEG(pixels)
		if err != nil {
			return err
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width != 3200 || config.Height != 2048 {
			return fmt.Errorf("not actual JPEG 3200x2048 %v", err)
		}
		a, err := writeFarmJPEGExclusive(outdir, data, f.ServerTime)
		if err != nil {
			return err
		}
		b, err := writeFarmJPEGExclusive(outdir, data, f.ServerTime)
		if err != nil || a == b {
			return fmt.Errorf("exclusive names error %v", err)
		}
		stored, err := os.ReadFile(a)
		if err != nil || !bytes.Equal(stored, data) {
			return fmt.Errorf("exclusive file changed")
		}
		return nil
	}
	e.SetWindowSize(1280, 720)
	if err = e.RunGame(witness); err != nil {
		t.Fatal(err)
	}
	if witness.err != nil || !witness.done {
		t.Fatal(witness.err)
	}
}
