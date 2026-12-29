//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Controlled native replay: use real local sprites and the production B
// capture/commit/compositor helpers. Scope/receipt are a QA fixture, not
// a live online transaction or physical input.
type feelBNativeWitness struct {
	t               *testing.T
	g               *mmoShell
	m               *cadenceDesktopMock
	root, out       string
	baseline        *e.Image
	phase           int
	ready, captured bool
	now             time.Time
	camera          riverCamera
	target          r.Cell
	err             error
}

func (q *feelBNativeWitness) Layout(_, _ int) (int, int) { return 1280, 720 }
func (q *feelBNativeWitness) Update() error {
	if q.err != nil {
		return q.err
	}
	if q.captured {
		q.phase++
		q.captured = false
		q.ready = false
	}
	if q.phase == 5 {
		return e.Termination
	}
	if q.g == nil {
		q.g, q.m, _ = makeCadenceDesktopQA(q.t)
		p := q.g.preview
		face, err := riverSessionFace(nil)
		if err != nil {
			return err
		}
		p.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
		p.view = e.NewImage(641, 361)
		p.foreground = e.NewImage(641, 361)
		p.playerLayer = e.NewImage(64, 64)
		p.s = r.New()
		if err = p.loadRiver(q.root); err != nil {
			return err
		}
		q.baseline = e.NewImage(1280, 720)
	}
	if q.ready {
		return nil
	}
	g, p := q.g, q.g.preview
	p.s = r.New()
	p.frame = 83
	p.dir = r.At(0, 1)
	p.aim = r.At(-1, -1)
	p.moving = -1
	p.walk = false
	p.wind.begin(p.frame, p.s.Rain())
	g.clearCadenceFeel()
	g.loaded.Farm.Revision = 1
	center := r.At(int(p.s.Player.Y)/16, int(p.s.Player.X)/16)
	target := center.Add(0, 1)
	if p.s.Index(target) >= 0 {
		for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, -1)} {
			v := center.Add(d.Row, d.Col)
			if p.s.Index(v) < 0 {
				target = v
				break
			}
		}
	}
	kind := []protocol.CommandType{protocol.CommandSow, protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandClear, protocol.CommandClear}[q.phase]
	before, after := r.Plot{}, r.Plot{}
	var tr int = -1
	result := `{"affected":1}`
	switch q.phase {
	case 0:
		after = r.Plot{Planted: true, Crop: r.CropWheat}
	case 1:
		before = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1}
		result = `{"affected":1,"item_id":32,"quantity":100}`
	case 2:
		before = r.Plot{Bare: true}
	case 3:
		before = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .3}
	case 4:
		for i, o := range p.s.Objects {
			if o.IsTree() && p.treeFXSnapshot(o).valid {
				tr = i
				target = o.Foot
				break
			}
		}
		if tr < 0 {
			return fmt.Errorf("no tree art")
		}
		p.s.Player = target.Add(1, 0).Center()
	}
	if tr < 0 {
		p.s.Fields[target.ID()] = before
	}
	g.movement.hasPose = true
	g.movement.pose = client.FarmPose{Revision: 1, Generation: q.m.lease.Generation, X: p.s.Player.X, Y: p.s.Player.Y}
	intent, err := client.NewToolIntent(1, kind, target.Row, target.Col, uint8(r.CropWheat))
	if err != nil {
		return err
	}
	g.captureCadenceFeel(intent, q.m.lease)
	// Mutate only the disposable fixture's post-action snapshot.
	if tr >= 0 {
		p.s.Objects[tr].ChopDamage++
	} else {
		p.s.Fields[target.ID()] = after
	}
	g.loaded.Farm.Revision = 2
	q.now = time.Now()
	g.commitCadenceFeel(intent, &protocol.CommandResponse{Revision: 2, Result: json.RawMessage(result)}, 2, q.now)
	if g.cadence.feel.impact.witness.id != intent.RequestID {
		return fmt.Errorf("phase %d missing receipt visual", q.phase)
	}
	p.aim = target.Add(0, 4)
	q.target = target
	q.camera = p.cameraPixels()
	q.ready = true
	return nil
}
func (q *feelBNativeWitness) Draw(dst *e.Image) {
	if !q.ready || q.captured || q.err != nil {
		return
	}
	p := q.g.preview
	before, _ := json.Marshal(p.s)
	p.drawFarmScene(q.baseline, q.camera, 640, 360, 2, false)
	q.g.withCadenceFeel(q.now.Add(80*time.Millisecond), func() { p.drawFarmScene(dst, q.camera, 640, 360, 2, false) })
	after, _ := json.Marshal(p.s)
	if !bytes.Equal(before, after) {
		q.err = fmt.Errorf("render changed domain snapshot")
		return
	}
	// Actual native pixels near the exact original target; an empty visual
	// cannot pass by merely changing metadata or an unrelated HUD label.
	v := q.target.Center()
	x, y := int(v.X*2)-q.camera.x, int(v.Y*2)-q.camera.y
	region := image.Rect(x-72, y-112, x+72, y+48).Intersect(dst.Bounds())
	if region.Empty() {
		q.err = fmt.Errorf("target outside viewport")
		return
	}
	n := region.Dx() * region.Dy() * 4
	a, b := make([]byte, n), make([]byte, n)
	q.baseline.SubImage(region).(*e.Image).ReadPixels(a)
	dst.SubImage(region).(*e.Image).ReadPixels(b)
	changes := 0
	for i := 0; i < n; i += 4 {
		if !bytes.Equal(a[i:i+4], b[i:i+4]) {
			changes++
		}
	}
	q.t.Logf("phase %d target=%v pixel changes=%d", q.phase, q.target, changes)
	if changes == 0 {
		q.err = fmt.Errorf("phase %d invisible effect", q.phase)
		return
	}
	rgba := image.NewRGBA(dst.Bounds())
	dst.ReadPixels(rgba.Pix)
	f, err := os.Create(filepath.Join(q.out, fmt.Sprintf("feel-b-%d.png", q.phase)))
	if err == nil {
		err = png.Encode(f, rgba)
		f.Close()
	}
	if err != nil {
		q.err = err
		return
	}
	q.captured = true
}
func TestFeelBNativeGPU(t *testing.T) {
	if os.Getenv("COZY_FEEL_B_GPU") != "1" {
		t.Skip("opt-in native visual replay")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("need local art, private output")
	}
	q := &feelBNativeWitness{t: t, root: root, out: out}
	e.SetWindowSize(960, 600)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 5 {
		t.Fatalf("phase %d: %v", q.phase, q.err)
	}
}
