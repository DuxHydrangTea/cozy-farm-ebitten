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
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Opt-in native desktop witness: real Ebitengine Update/Draw and real server
// over TCP/WS. An external QA driver sends OS mouse/key events at the
// published screen coordinates (logical and physical both 1280x720).
// It is not a manually played session and uses an isolated memory repository.
func TestMMOToolPrecheckNativeInput(t *testing.T) {
	if os.Getenv("COZY_MMO_PRECHECK_GPU") != "1" {
		t.Skip("opt-in native input witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local assets and private output required")
	}
	api, _ := feelMovementLoopback(t)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	a, err := api.Register(ctx, "qa_precheck_gpu", "qa-feel-movement-only-123!")
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadMMO(ctx, api, a)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	sprites, _ := actors.Load(root)
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
		mmoPresentation:     mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
	}
	t.Setenv("COZY_MMO_MOVEMENT_V1", "")
	g.configureMMOMovementRollout()
	if !g.installMMOSnapshot(loaded.loaded, loaded.state) {
		t.Fatal(g.notice)
	}
	t.Cleanup(func() { g.cancel(); g.resetMMOTown(); g.closeFarmMovement() })
	g.openFarmMovement()
	awaitNativeBoundPending(t, g)
	if g.movement.actions == nil {
		t.Fatal("no cadence transport")
	}
	count := &precheckCountedCadence{CadenceTransport: g.movement.actions}
	g.movement.actions = count
	g.commands.kind = protocol.CommandHoe
	initial, _ := json.Marshal(g.preview.s)
	q := &precheckNativeInput{g: g, count: count, out: out, started: time.Now()}
	e.SetWindowTitle("Cozy Farm Precheck QA")
	e.SetWindowSize(1280, 720)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.phase != 3 || count.arms.Load() != 0 || q.clicks != 1 {
		t.Fatalf("phase %d, clicks %d, arms %d", q.phase, q.clicks, count.arms.Load())
	}
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(initial, after) {
		t.Fatal("native click/movement mutated snapshot")
	}
	t.Logf("actual Update/Draw: invalid click=%d ARM=%d; movement %.2fpx, state unchanged", q.clicks, count.arms.Load(), q.distance)
}

type precheckNativeInput struct {
	g             *mmoShell
	count         *precheckCountedCadence
	out           string
	started       time.Time
	phase, clicks int
	pos           world.Vec
	distance      float64
	draws         int
}

func (q *precheckNativeInput) Layout(w, h int) (int, int) { return q.g.Layout(w, h) }
func (q *precheckNativeInput) Draw(dst *e.Image)          { q.g.Draw(dst); q.draws++ }
func (q *precheckNativeInput) Update() error {
	if time.Since(q.started) > 15*time.Second {
		return fmt.Errorf("native input timeout phase=%d, focused=%v, notice=%q", q.phase, e.IsFocused(), q.g.notice)
	}
	click := inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft)
	if err := q.g.Update(); err != nil {
		return err
	}
	g := q.g
	if q.count.arms.Load() != 0 || g.pending != nil || g.cadencePending() || g.commands.busy {
		return fmt.Errorf("invalid click entered network or movement lock")
	}
	switch q.phase {
	case 0:
		if q.draws == 0 || !e.IsFocused() || g.inputFocusBlocked || g.farmNeutral {
			return nil
		}
		p, _, stopped := g.movement.socket.StoppedWitness()
		if !stopped {
			return nil
		}
		q.pos = world.Vec{X: p.X, Y: p.Y}
		for _, xy := range [][2]int{{100, 410}, {900, 420}, {640, 110}} {
			c, ok := g.targetMMOCell(xy[0], xy[1])
			if !ok || g.farmToolPrecheck(protocol.CommandHoe, c) == "" {
				continue
			}
			for _, d := range []struct {
				key string
				v   world.Vec
			}{{"d", world.Vec{X: 24}}, {"a", world.Vec{X: -24}}, {"w", world.Vec{Y: -24}}, {"s", world.Vec{Y: 24}}} {
				if !g.preview.s.FarmSweepClear(q.pos, q.pos.Add(d.v)) {
					continue
				}
				b, _ := json.Marshal(struct {
					X, Y int
					Key  string
				}{xy[0], xy[1], d.key})
				if err := os.WriteFile(filepath.Join(q.out, "ready.json"), b, 0600); err != nil {
					return err
				}
				q.phase = 1
				return nil
			}
		}
	case 1:
		if click {
			q.clicks++
			if g.notice != "Ô này quá xa. Hãy đến gần hơn." {
				return fmt.Errorf("native click missing local HUD notice: %q", g.notice)
			}
			if err := os.WriteFile(filepath.Join(q.out, "clicked"), []byte("ok"), 0600); err != nil {
				return err
			}
			q.phase = 2
		}
	case 2:
		q.distance = world.Dist2(q.pos, world.Vec{X: g.movement.pose.X, Y: g.movement.pose.Y})
		if q.distance >= 16 {
			q.distance = math.Sqrt(q.distance)
			q.phase = 3
			return e.Termination
		}
	}
	return nil
}
