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

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Native Ebitengine renderer + OS cursor witness. The four edge positions are
// a controlled disposable geometry fixture, not claimed as legal movement.
func TestMMOFarmCameraNativeEdgeInput(t *testing.T) {
	if os.Getenv("COZY_MMO_CAMERA_GPU") != "1" {
		t.Skip("opt-in native camera witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("local assets and private QA directory required")
	}
	g, _ := mmoHoverQA(t)
	p := g.preview
	g.farmCameraEnabled = true
	g.movement.enabled = false
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
	p.ui = g.ui
	p.view = e.NewImage(641, 361)
	p.foreground = e.NewImage(641, 361)
	p.playerLayer = e.NewImage(64, 64)
	p.dir = r.At(1, 0)
	p.aim = r.At(-1, -1)
	p.moving = -1
	if err = p.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	// A dense block near each visible edge exercises cached and legacy soil/
	// crop queues. Legal fields only; no user save or network.
	for _, start := range []r.Cell{r.At(0, 0), r.At(0, r.Cols-30), r.At(r.Rows-18, 0), r.At(r.Rows-18, r.Cols-30)} {
		for row := start.Row; row < min(start.Row+18, r.Rows); row++ {
			for col := start.Col; col < min(start.Col+30, r.Cols); col++ {
				q := r.At(row, col)
				if p.s.CanCultivate(q) {
					p.s.Fields[q.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Moist: 30, Growth: .6}
				}
			}
		}
	}
	// Keep the actual renderer and HUD; choose exact edge cells for the
	// pointer witness even where no actual planting would be allowed.
	cells := []r.Cell{r.At(0, 4), r.At(0, r.Cols-5), r.At(r.Rows-1, 4), r.At(r.Rows-1, r.Cols-5), r.At(0, 4), r.At(r.Rows-1, r.Cols-5)}
	positions := []world.Vec{cells[0].Center(), cells[1].Center(), cells[2].Center(), cells[3].Center(), {X: 320.5, Y: 135.5}, {X: 2879.5, Y: 1912.5}}
	w := &mmoFarmCameraNativeWitness{g: g, out: out, cells: cells, poses: positions, started: time.Now()}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	e.SetWindowSize(width, height)
	e.SetWindowTitle("Cozy Farm Camera Edge QA")
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if w.phase != len(cells) {
		t.Fatal("missing edge phases", w.phase)
	}
	t.Logf("native %dx%d: four corner + two odd-origin pixel oracles, actual OS cursor hit mapping, HUD coverage, snapshot unchanged", width, height)
}

type mmoFarmCameraNativeWitness struct {
	g            *mmoShell
	out          string
	cells        []r.Cell
	poses        []world.Vec
	started      time.Time
	phase, draws int
	ready        bool
	x, y         int
	err          error
	A, B         *e.Image
}

func (w *mmoFarmCameraNativeWitness) Layout(_, _ int) (int, int) { return 1280, 720 }
func (w *mmoFarmCameraNativeWitness) Update() error {
	if w.err != nil {
		return w.err
	}
	if time.Since(w.started) > 40*time.Second {
		return fmt.Errorf("camera witness timeout phase %d ready=%t", w.phase, w.ready)
	}
	if w.phase == len(w.cells) {
		return e.Termination
	}
	if w.A == nil {
		w.A = e.NewImage(1280, 720)
		w.B = e.NewImage(1280, 720)
	}
	if !w.ready {
		w.g.preview.s.Player = w.poses[w.phase]
		// Position changes are controlled geometry fixtures, not simulated
		// player commands. Pause every phase until its real Draw and pointer.
		w.g.frame = 83 + w.phase
		return nil
	}
	x, y := e.CursorPosition()
	if e.IsFocused() && absRiver(x-w.x) <= 1 && absRiver(y-w.y) <= 1 {
		q, ok := w.g.targetMMOCell(x, y)
		if !ok || q != w.cells[w.phase] {
			return fmt.Errorf("native pointer %d,%d got %+v ok=%t", x, y, q, ok)
		}
		if err := os.WriteFile(filepath.Join(w.out, fmt.Sprintf("hit-%d", w.phase)), []byte("ok"), 0600); err != nil {
			return err
		}
		w.phase++
		w.ready = false
	}
	return nil
}
func (w *mmoFarmCameraNativeWitness) Draw(dst *e.Image) {
	if w.err != nil || w.A == nil || w.phase >= len(w.cells) {
		return
	}
	g, p := w.g, w.g.preview
	w.draws++
	if !w.ready {
		if w.phase == 5 {
			// Reduced Motion keeps authored camera geometry while suppressing
			// nonessential wind/FX according to the actual preference path.
			p.applyRiverMotion(&riverMotionPreference{reduced: true})
		}
		before, _ := json.Marshal(p.s)
		p.frame = g.frame
		p.idle = float64(g.frame%120) / 60
		p.wind.begin(p.frame, p.s.Rain())
		w.A.Fill(mocLaBack)
		w.B.Fill(mocLaBack)
		g.drawMMOFarmScene(w.A)
		cam, ok := g.farmCameraDrawn()
		if !ok {
			w.err = fmt.Errorf("camera missing")
			return
		}
		if w.phase == 4 && (cam.x != 1 || cam.y != -85) || w.phase == 5 && (cam.x != 5119 || cam.y != 3469) {
			w.err = fmt.Errorf("odd origin mismatch phase %d camera %+v", w.phase, cam)
			return
		}
		// Exact same visual geometry rendered with legacy queue and no
		// grass/soil fast paths. All visible world pixels must match.
		oldGrass, oldSoil := p.grassBatch.disabled, p.soilChunks.disabled
		p.grassBatch.disabled, p.soilChunks.disabled = true, true
		p.wind.begin(p.frame, p.s.Rain()) // same deterministic leaf queue as actual Draw
		p.drawFarmSceneCropQueue(w.B, cam, 640, 360, 2, false, true)
		p.grassBatch.disabled, p.soilChunks.disabled = oldGrass, oldSoil
		a, b := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
		w.A.ReadPixels(a)
		w.B.ReadPixels(b)
		lo, hi := mmoFarmHUDHeight*1280*4, mmoFarmWorldBottom*1280*4
		if !bytes.Equal(a[lo:hi], b[lo:hi]) {
			n := 0
			for i := lo; i < hi; i += 4 {
				if !bytes.Equal(a[i:i+4], b[i:i+4]) {
					n++
				}
			}
			// Diagnose independently before failing the gate. This runs only
			// on mismatch, with no production instrumentation or saved state.
			difference := func(label string, raw []byte) string {
				minX, minY, maxX, maxY, count := 1280, 720, -1, -1, 0
				for i := lo; i < hi; i += 4 {
					if !bytes.Equal(a[i:i+4], raw[i:i+4]) {
						x, y := i/4%1280, i/4/1280
						minX = min(minX, x)
						minY = min(minY, y)
						maxX = max(maxX, x)
						maxY = max(maxY, y)
						count++
					}
				}
				return fmt.Sprintf("%s=%d [%d,%d..%d,%d]", label, count, minX, minY, maxX, maxY)
			}
			diag := difference("legacy-all", b)
			for _, v := range []struct {
				label              string
				grass, soil, depth bool
			}{
				{"repeat", false, false, false}, {"grass", true, false, false}, {"soil", false, true, false}, {"depth", false, false, true},
			} {
				w.B.Fill(mocLaBack)
				p.grassBatch.disabled, p.soilChunks.disabled = v.grass, v.soil
				p.wind.begin(p.frame, p.s.Rain())
				p.drawFarmSceneCropQueue(w.B, cam, 640, 360, 2, false, v.depth)
				w.B.ReadPixels(b)
				diag += " " + difference(v.label, b)
			}
			p.grassBatch.disabled, p.soilChunks.disabled = oldGrass, oldSoil
			w.err = fmt.Errorf("visible world differs phase %d pixels %d cam %+v: %s", w.phase, n, cam, diag)
			return
		}
		q := w.cells[w.phase]
		w.x, w.y = q.Col*32+16-cam.x, q.Row*32+16-cam.y
		if !mmoFarmViewportContains(w.x, w.y) || r.Locate(cam.worldAt(w.x, w.y)) != q {
			w.err = fmt.Errorf("edge projected outside visible world: %d,%d %+v", w.x, w.y, cam)
			return
		}
		if w.phase == 4 {
			// Actual build ghost uses exactly the cached odd-origin camera.
			// A newly adopted but not yet drawn view must leave no ghost.
			ghostCell := r.At(4, 13)
			old := g.building
			g.building = mmoBuildUI{open: true, review: &mmoBuildReview{ghost: true, object: r.Object{Kind: r.Lamp, Foot: ghostCell}}}
			g.movement.camera.inputReady = false
			w.B.Clear()
			g.drawMMOBuildGhost(w.B)
			w.B.ReadPixels(b)
			if !bytes.Equal(b, make([]byte, len(b))) {
				w.err = fmt.Errorf("ghost drew before view")
				return
			}
			g.presentMMOFarmCamera(p.s.Player, time.Now(), e.IsFocused(), false)
			g.drawMMOBuildGhost(w.B)
			w.B.ReadPixels(b)
			sx, sy := ghostCell.Col*32-cam.x, ghostCell.Row*32-cam.y
			at := (sy*1280 + sx + 16) * 4
			want := []byte{maize.R, maize.G, maize.B, maize.A}
			if !bytes.Equal(b[at:at+4], want) {
				w.err = fmt.Errorf("ghost outline not at projected cell (%d,%d): %v want %v", sx, sy, b[at:at+4], want)
				return
			}
			g.building = old
		}
		// Actual complete shell Draw overlays both HUDs before the cursor
		// witness. Save local review PNGs only; no export of a real save.
		g.Draw(dst)
		if g.mmoCamera() != cam || g.mmoHoverCamera() != cam {
			w.err = fmt.Errorf("last actual Draw camera differs")
			return
		}
		if after, _ := json.Marshal(p.s); !bytes.Equal(before, after) {
			w.err = fmt.Errorf("render changed durable snapshot")
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		dst.ReadPixels(img.Pix)
		f, err := os.Create(filepath.Join(w.out, fmt.Sprintf("edge-%d.png", w.phase)))
		if err != nil {
			w.err = err
			return
		}
		err = png.Encode(f, img)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			w.err = fmt.Errorf("PNG %v %v", err, closeErr)
			return
		}
		if err := os.WriteFile(filepath.Join(w.out, fmt.Sprintf("phase-%d", w.phase)), []byte(fmt.Sprintf("%d %d", w.x, w.y)), 0600); err != nil {
			w.err = err
			return
		}
		w.ready = true
		return
	}
	g.Draw(dst)
}
