//go:build !js

package desktop

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverSystemMenuNativeWitness struct {
	g                                   *riverGame
	out                                 string
	stage                               int
	drawn, held, menuImage, reviewImage bool
	old                                 world.Vec
	started                             time.Time
	err                                 error
}

func (q *riverSystemMenuNativeWitness) Layout(w, h int) (int, int) { return q.g.Layout(w, h) }
func (q *riverSystemMenuNativeWitness) set(n int) {
	q.stage = n
	q.err = os.WriteFile(filepath.Join(q.out, "stage"), []byte(strconv.Itoa(n)), 0600)
}
func (q *riverSystemMenuNativeWitness) Update() error {
	if q.err != nil {
		return q.err
	}
	if time.Since(q.started) > 40*time.Second {
		return fmt.Errorf("witness timed out at stage %d", q.stage)
	}
	if q.stage == 0 {
		if q.drawn && e.IsFocused() {
			q.set(1)
		}
		return nil
	}
	g := q.g
	err := g.Update()
	if err != nil {
		if err == e.Termination && q.stage == 9 {
			q.set(10)
			return err
		}
		return fmt.Errorf("unexpected termination/error stage %d: %v", q.stage, err)
	}
	// No pre-confirmation save or economy action can cross a modal or
	// its neutral latch in this legacy fixture (no realtime autosaver).
	if _, statErr := os.Stat(g.path); !os.IsNotExist(statErr) {
		return fmt.Errorf("unexpected pre-confirmation save: %v", statErr)
	}
	if g.s.Coins != 100 || g.s.Economy.TransactionSeq != 0 {
		return fmt.Errorf("world transaction leaked at stage %d", q.stage)
	}
	switch q.stage {
	case 1:
		if g.tool == riverBareHand && !g.systemMenu.open && !g.systemMenu.neutral {
			q.set(2)
		}
	case 2:
		if g.systemMenu.open && !g.systemMenu.neutral {
			q.old = g.s.Player
			q.set(3)
		}
	case 3:
		if g.s.Player != q.old {
			return fmt.Errorf("movement leaked into menu")
		}
		if g.saveExit.open && !g.systemMenu.neutral {
			q.set(4)
		}
	case 4:
		if g.s.Player != q.old {
			return fmt.Errorf("movement leaked into review")
		}
		if !g.saveExit.open && g.systemMenu.open && !g.systemMenu.neutral {
			q.set(5)
		}
	case 5:
		if g.s.Player != q.old {
			return fmt.Errorf("movement leaked on closing")
		}
		if !g.systemMenu.open && g.systemMenu.neutral && e.IsKeyPressed(e.KeyW) {
			q.held = true
		}
		if !g.systemMenu.blocks() && q.held {
			q.set(6)
		}
	case 6:
		if g.s.Player != q.old {
			q.set(7)
		}
	case 7:
		if g.systemMenu.open && !g.systemMenu.neutral {
			q.set(8)
		}
	case 8:
		if g.saveExit.open && !g.systemMenu.neutral {
			q.set(9)
		}
	}
	return nil
}
func (q *riverSystemMenuNativeWitness) Draw(dst *e.Image) {
	q.g.Draw(dst)
	q.drawn = true
	name := ""
	if q.g.systemMenu.open && !q.g.saveExit.open && !q.menuImage {
		q.menuImage = true
		name = "pause.png"
	} else if q.g.systemMenu.open && q.g.saveExit.open && !q.reviewImage {
		q.reviewImage = true
		name = "review.png"
	}
	if name == "" {
		return
	}
	a := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	dst.ReadPixels(a.Pix)
	f, err := os.Create(filepath.Join(q.out, name))
	if err != nil {
		q.err = err
		return
	}
	defer f.Close()
	q.err = png.Encode(f, a)
}

// Opt-in actual native Update/Draw with real assets and externally driven OS
// keyboard/mouse edges. No owner save, server or display is used.
func TestRiverSystemMenuNativeInput(t *testing.T) {
	if os.Getenv("COZY_P4_OFFLINE_GPU") != "1" {
		t.Skip("requires isolated X11/OS input driver and authorized assets")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("missing authorized assets/output")
	}
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, path: path, saveRevision: rev, tool: r.Pour, moving: -1, dir: r.At(1, 0), kind: r.Fence,
		ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	g.follow.reset(s.Player)
	w, h := 1280, 720
	if os.Getenv("COZY_P4_OFFLINE_SMALL") == "1" {
		w, h = 960, 600
	}
	e.SetWindowTitle("Cozy Farm P4 Offline QA")
	e.SetWindowSize(w, h)
	e.SetWindowClosingHandled(true)
	e.SetRunnableOnUnfocused(true)
	q := &riverSystemMenuNativeWitness{g: g, out: out, started: time.Now()}
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.stage != 10 || !q.held || !q.menuImage || !q.reviewImage {
		t.Fatalf("native witness incomplete stage=%d held=%v captures=%v/%v err=%v", q.stage, q.held, q.menuImage, q.reviewImage, q.err)
	}
	disk, err := save.OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(disk)
	b, _ := json.Marshal(g.s)
	if string(a) != string(b) {
		t.Fatal("confirmed save not exact")
	}
	t.Logf("%dx%d native Esc deselect/open, OS mouse review, Esc cancel, held W neutral gate, fresh movement, WM close review, explicit save/reopen exact PASS", w, h)
}
