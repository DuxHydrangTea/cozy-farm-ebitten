//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/world"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Real native Update/Draw and a disposable loopback server. XTest drives
// physical key edges; the camera is enabled exactly as the production shell.
func TestMMOFarmCameraNativeLiveMovement(t *testing.T) {
	if os.Getenv("COZY_MMO_CAMERA_LIVE") != "1" {
		t.Skip("opt-in real TCP/WS native input witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local pack and private output required")
	}
	api, _ := feelMovementLoopback(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	auth, err := api.Register(ctx, "qa_camera_live", "qa-camera-native-123!")
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadMMO(ctx, api, auth)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	sprites, _ := actors.Load(root)
	g := &mmoShell{api: api, auth: auth, root: root, sprites: sprites, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, movement: mmoMovementUI{enabled: true}, farmCameraEnabled: true}
	g.configureMMOMovementRollout()
	if !g.installMMOSnapshot(loaded.loaded, loaded.state) {
		t.Fatal(g.notice)
	}
	t.Cleanup(func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement() })
	g.openFarmMovement()
	awaitNativeBoundPending(t, g)
	if g.movement.socket == nil {
		t.Fatal("farm socket absent")
	}
	g.commands.kind = ""
	start := g.preview.s.Player
	var direction world.Vec
	var forward, back byte
	for _, c := range []struct {
		step world.Vec
		f, b byte
	}{
		{world.Vec{X: 1}, 'd', 'a'}, {world.Vec{X: -1}, 'a', 'd'}, {world.Vec{Y: 1}, 's', 'w'}, {world.Vec{Y: -1}, 'w', 's'},
	} {
		if g.preview.s.FarmSweepClear(start, start.Add(c.step.Scale(64))) {
			direction, forward, back = c.step, c.f, c.b
			break
		}
	}
	if forward == 0 {
		t.Fatal("no controlled safe direction")
	}
	w := &liveFarmCameraWitness{g: g, out: out, started: time.Now(), dir: direction, forward: forward, back: back}
	e.SetWindowTitle("Cozy Farm Live Camera QA")
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if w.phase != 5 || w.draws < 8 || w.movingDraws == 0 || w.lagDraws == 0 || !w.focusReturned {
		t.Fatalf("incomplete phase=%d draws=%d moving=%d lag=%d", w.phase, w.draws, w.movingDraws, w.lagDraws)
	}
	if g.farmPredictionEnabled && w.privateDraws == 0 {
		t.Fatal("no actual approved V2 prediction drawn")
	}
	if !g.farmPredictionEnabled && w.privateDraws != 0 {
		t.Fatal("V1 unexpectedly predicted")
	}
	t.Logf("native %dx%d V2=%t focus loss/refocus: forward %.2fpx reverse %.2fpx, %d Draws, %d moving, %d private prediction, %d filtered lag; camera max step %.1f display px, exact last draw hit/hover/feet and unchanged snapshot per Draw", width, height, g.farmPredictionEnabled, w.forwardDistance, w.reverseDistance, w.draws, w.movingDraws, w.privateDraws, w.lagDraws, w.maxCameraStep)
}

type liveFarmCameraWitness struct {
	g                                                      *mmoShell
	out                                                    string
	started                                                time.Time
	dir, start, turn                                       world.Vec
	forward, back                                          byte
	phase, draws, movingDraws, privateDraws, lagDraws      int
	forwardDistance, reverseDistance, maxCameraStep        float64
	prev                                                   riverCamera
	havePrev                                               bool
	focusLost, focusReanchored, focusReturned, prevFocused bool
	err                                                    error
}

func (w *liveFarmCameraWitness) Layout(x, y int) (int, int) { return w.g.Layout(x, y) }
func (w *liveFarmCameraWitness) mark(next int, s string) error {
	w.phase = next
	return os.WriteFile(filepath.Join(w.out, fmt.Sprintf("phase-%d", next)), []byte(s), 0600)
}
func (w *liveFarmCameraWitness) axis(a, b world.Vec) float64 {
	v := a.Sub(b)
	return v.X*w.dir.X + v.Y*w.dir.Y
}
func (w *liveFarmCameraWitness) settle(p client.FarmPose) bool {
	g := w.g
	c, ok := g.farmCameraDrawn()
	v := world.Vec{X: p.X, Y: p.Y}
	ideal := mmoFarmCameraPixels(v, v)
	return ok && world.Dist2(g.movement.lastVisual, v) < .01 && absRiver(c.x-ideal.x) <= 1 && absRiver(c.y-ideal.y) <= 1
}
func (w *liveFarmCameraWitness) Update() error {
	if w.err != nil {
		return w.err
	}
	if time.Since(w.started) > 30*time.Second {
		return fmt.Errorf("live camera timeout phase %d notice %q", w.phase, w.g.notice)
	}
	g := w.g
	if err := g.Update(); err != nil {
		return err
	}
	if g.preview == nil || g.movement.socket == nil || g.recovery.active {
		return fmt.Errorf("unexpected recovery phase %d: %s", w.phase, g.notice)
	}
	m := &g.movement
	stopped, _, stopOK := m.socket.StoppedWitness()
	pos := world.Vec{X: m.pose.X, Y: m.pose.Y}
	switch w.phase {
	case 0:
		if w.draws > 0 && e.IsFocused() && stopOK && w.settle(stopped) && !g.farmNeutral && !g.inputFocusBlocked {
			w.start = pos
			return w.mark(1, fmt.Sprintf("%c %c", w.forward, w.back))
		}
	case 1:
		if d := w.axis(pos, w.start); d >= 17 {
			w.forwardDistance = d
			return w.mark(2, "release")
		}
	case 2:
		if stopOK && w.settle(stopped) {
			w.turn = pos
			return w.mark(3, "reverse")
		}
	case 3:
		if d := -w.axis(pos, w.turn); d >= 12 {
			w.reverseDistance = d
			return w.mark(4, "release")
		}
	case 4:
		if stopOK && w.settle(stopped) {
			w.phase = 5
			return e.Termination
		}
	}
	return nil
}
func (w *liveFarmCameraWitness) Draw(dst *e.Image) {
	g := w.g
	if w.err != nil || g.preview == nil {
		return
	}
	before, _ := json.Marshal(g.preview.s)
	g.Draw(dst)
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(before, after) {
		w.err = fmt.Errorf("Draw mutated snapshot")
		return
	}
	c, ok := g.farmCameraDrawn()
	if !ok {
		return
	}
	m := &g.movement
	v := m.lastVisual
	if c != g.mmoCamera() || c != g.mmoHoverCamera() || c.px != int(math.Round(2*v.X)) || c.py != int(math.Round(2*v.Y)) {
		w.err = fmt.Errorf("camera/hit/feet mismatch %+v visual %+v", c, v)
		return
	}
	if m.hasPose {
		x, y := c.px-c.x, c.py-c.y
		if !mmoFarmViewportContains(x, y) {
			w.err = fmt.Errorf("feet outside playable rectangle %d,%d", x, y)
			return
		}
		if target, ok := g.targetMMOCell(x, y); ok {
			got := c.worldAt(x, y)
			if target.Row != int(math.Floor(got.Y/16)) || target.Col != int(math.Floor(got.X/16)) {
				w.err = fmt.Errorf("hit target not same camera")
				return
			}
		}
	}
	// Focus notifications can arrive between shell.Draw and this
	// wrapper's read. Verify the focus *consumed by the camera*, not a
	// later OS sample; require exact reanchor on the first changed Draw.
	focused := m.camera.focused
	if w.phase == 3 && !w.focusLost && !focused && w.havePrev && w.prevFocused {
		w.focusLost = true
		if ideal := mmoFarmCameraPixels(v, v); c != ideal {
			w.err = fmt.Errorf("focus lost camera did not reanchor: got %+v want %+v", c, ideal)
			return
		}
		if err := os.WriteFile(filepath.Join(w.out, "focus-lost"), []byte("ok"), 0600); err != nil {
			w.err = err
			return
		}
	}
	if w.phase == 3 && w.focusLost && !w.focusReanchored && focused && !w.prevFocused {
		if ideal := mmoFarmCameraPixels(v, v); c != ideal {
			w.err = fmt.Errorf("refocus camera did not reanchor: got %+v want %+v", c, ideal)
			return
		}
		w.focusReanchored = true
	}
	if w.phase == 3 && w.focusReanchored && !w.focusReturned && focused && !g.inputFocusBlocked {
		w.focusReturned = true
		if err := os.WriteFile(filepath.Join(w.out, "focus-returned"), []byte("ok"), 0600); err != nil {
			w.err = err
			return
		}
	}
	w.prevFocused = focused
	if w.havePrev {
		w.maxCameraStep = max(w.maxCameraStep, math.Hypot(float64(c.x-w.prev.x), float64(c.y-w.prev.y)))
	}
	w.prev, w.havePrev = c, true
	w.draws++
	if m.pose.Moving {
		w.movingDraws++
		if c != mmoFarmCameraPixels(v, v) {
			w.lagDraws++
		}
	}
	if m.prediction.rendered {
		w.privateDraws++
	}
}
