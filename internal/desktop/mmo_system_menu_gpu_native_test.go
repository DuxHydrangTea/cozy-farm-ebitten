//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
)

type menuCountedAPI struct {
	*client.HTTP
	logouts atomic.Int32
}

func (a *menuCountedAPI) Logout(ctx context.Context, auth client.Auth) error {
	a.logouts.Add(1)
	return a.HTTP.Logout(ctx, auth)
}

// Opt-in native OS-input witness; real Update/Draw, TCP/WS and auth server.
// Driver uses XTest through the operating system, not direct UI calls.
func TestMMOSystemMenuNativeInput(t *testing.T) {
	if os.Getenv("COZY_MMO_MENU_GPU") != "1" {
		t.Skip("opt-in X11 witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local assets and private output required")
	}
	http, _ := feelMovementLoopback(t)
	api := &menuCountedAPI{HTTP: http}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	auth, err := api.Register(ctx, "qa_system_menu", "qa-menu-movement-123!")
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
	g := &mmoShell{
		mmoSession:          mmoSession{auth: auth},
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		mmoPresentation:     mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
	}
	g.configureMMOMovementRollout()
	if !g.installMMOSnapshot(loaded.loaded, loaded.state) {
		t.Fatal(g.notice)
	}
	t.Cleanup(func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement() })
	g.openFarmMovement()
	awaitNativeBoundPending(t, g)
	if g.movement.actions == nil {
		t.Fatal("cadence transport absent")
	}
	count := &precheckCountedCadence{CadenceTransport: g.movement.actions}
	g.movement.actions = count
	g.commands.kind = protocol.CommandHoe
	original, _ := json.Marshal(g.preview.s)
	sizeW, sizeH := 1280, 720
	if os.Getenv("COZY_MMO_MENU_SIZE") == "960" {
		sizeW, sizeH = 960, 600
	}
	w := &menuNativeInput{g: g, api: api, count: count, out: out, started: time.Now(), original: original}
	e.SetWindowTitle("Cozy Farm System Menu QA")
	e.SetWindowSize(sizeW, sizeH)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if w.phase != 9 || !w.focusReturned || api.logouts.Load() != 1 || count.arms.Load() != 0 {
		t.Fatalf("phase=%d logout=%d arm=%d", w.phase, api.logouts.Load(), count.arms.Load())
	}
	if _, err := api.Me(ctx, auth.AccessToken); err == nil {
		t.Fatal("auth still valid after explicit logout")
	}
	t.Logf("native %dx%d actual Esc/tool/menu/held key/focus loss/refocus/confirm: 0 ARM, 0 logout before deliberate confirm, 1 logout after, snapshot unchanged, no movement", sizeW, sizeH)
}

type menuNativeInput struct {
	g                                       *mmoShell
	api                                     *menuCountedAPI
	count                                   *precheckCountedCadence
	out                                     string
	started                                 time.Time
	original                                []byte
	phase, draws                            int
	focusSelected, focusLost, focusReturned bool
	x, y                                    float64
}

func (w *menuNativeInput) Layout(x, y int) (int, int) { return w.g.Layout(x, y) }
func (w *menuNativeInput) Draw(dst *e.Image)          { w.g.Draw(dst); w.draws++ }
func (w *menuNativeInput) mark(n int) error {
	w.phase = n
	return os.WriteFile(filepath.Join(w.out, fmt.Sprintf("phase-%d", n)), []byte("ok"), 0600)
}
func (w *menuNativeInput) Update() error {
	if time.Since(w.started) > 25*time.Second {
		return fmt.Errorf("phase=%d timeout menu=%+v notice=%q", w.phase, w.g.systemMenu, w.g.notice)
	}
	if err := w.g.Update(); err != nil {
		return err
	}
	g := w.g
	if w.phase < 8 {
		if w.api.logouts.Load() != 0 || g.auth.AccessToken == "" || w.count.arms.Load() != 0 || g.town.mode != "" || g.indoor.mode != "" || g.preview == nil {
			return fmt.Errorf("input leaked before confirmation phase=%d", w.phase)
		}
		actual, _ := json.Marshal(g.preview.s)
		if !bytes.Equal(actual, w.original) {
			return fmt.Errorf("snapshot changed phase=%d", w.phase)
		}
	}
	if w.phase >= 2 && w.phase < 8 && (g.movement.pose.X != w.x || g.movement.pose.Y != w.y) {
		return fmt.Errorf("movement leaked phase=%d (%v,%v)->(%v,%v)", w.phase, w.x, w.y, g.movement.pose.X, g.movement.pose.Y)
	}
	m := g.systemMenu
	switch w.phase {
	case 0:
		if w.draws > 0 && e.IsFocused() && !g.inputFocusBlocked && !g.farmNeutral {
			if p, _, ok := g.movement.socket.StoppedWitness(); ok {
				w.x, w.y = p.X, p.Y
				return w.mark(1)
			}
		}
	case 1:
		if g.commands.kind == "" && !m.blocks() {
			return w.mark(2)
		}
	case 2:
		if m.open && !m.confirm && !m.neutral {
			return w.mark(3)
		}
	case 3:
		// Driver holds D and clicks the world, then Esc while D remains held.
		if !m.open && m.neutral {
			return w.mark(4)
		}
	case 4:
		if !m.blocks() {
			return w.mark(5)
		}
	case 5:
		if m.open && !m.confirm && !m.neutral {
			return w.mark(6)
		}
	case 6:
		if m.open && m.confirm && !m.neutral {
			return w.mark(7)
		}
	case 7:
		if !m.open && !m.blocks() {
			return fmt.Errorf("confirmation closed without explicit logout")
		}
		// Select the destructive option, genuinely lose OS focus, then
		// return to neutral. Enter must activate Stay, not the stale focus.
		if !w.focusSelected && m.open && m.confirm && !m.neutral && m.focus == mmoSystemLeave {
			w.focusSelected = true
			if err := os.WriteFile(filepath.Join(w.out, "focus-selected"), []byte("ok"), 0600); err != nil {
				return err
			}
		}
		if w.focusSelected && !w.focusLost && !e.IsFocused() && m.neutral && m.focus == mmoSystemStay {
			w.focusLost = true
			if err := os.WriteFile(filepath.Join(w.out, "focus-lost"), []byte("ok"), 0600); err != nil {
				return err
			}
		}
		if w.focusLost && !w.focusReturned && e.IsFocused() && !m.neutral && !g.inputFocusBlocked {
			w.focusReturned = true
			if m.focus != mmoSystemStay {
				return fmt.Errorf("destructive selection after refocus")
			}
			if err := os.WriteFile(filepath.Join(w.out, "focus-returned"), []byte("ok"), 0600); err != nil {
				return err
			}
		}
		if w.focusReturned && m.open && !m.confirm && !m.neutral {
			if err := os.WriteFile(filepath.Join(w.out, "safe-back"), []byte("ok"), 0600); err != nil {
				return err
			}
		}
		// Open confirmation again and signal readiness.
		if _, err := os.Stat(filepath.Join(w.out, "confirm-ready")); err == nil && m.open && m.confirm && !m.neutral {
			return w.mark(8)
		}
	case 8:
		if g.auth.AccessToken == "" && g.pending == nil && w.api.logouts.Load() == 1 {
			w.phase = 9
			return e.Termination
		}
	}
	return nil
}
