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

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Controlled native GPU replay of the production scene and overlay helpers.
// It uses owner-authorized local assets and a disposable mock ARM/QA state,
// not a live backend or real OS input. The fixture is never exported.
func TestMMOCropHoverNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_HOVER_GPU") != "1" {
		t.Skip("opt-in native replay")
	}
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Fatal("local asset directory required")
	}
	g, m := mmoHoverQA(t)
	p := g.preview
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
	p.ui = g.ui
	p.view = e.NewImage(641, 361)
	p.foreground = e.NewImage(641, 361)
	p.playerLayer = e.NewImage(64, 64)
	if err = p.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	// Keep the decoded V12 realtime fixture; do not use legacy growth rules.
	p.frame = 83
	p.dir = r.At(0, 1)
	p.aim = r.At(-1, -1)
	p.moving = -1
	q := r.At(59, 94)
	p.s.Player = q.Add(1, 0).Center()
	p.s.Fields[q.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .5, Moist: 28}
	p.s.Level = 2
	p.s.Can = 2
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	w := &mmoHoverGPUWitness{t: t, g: g, m: m, target: q}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if w.phase != 4 {
		t.Fatalf("only %d phases", w.phase)
	}
}

type mmoHoverGPUWitness struct {
	t      *testing.T
	g      *mmoShell
	m      *cadenceDesktopMock
	target r.Cell
	base   *e.Image
	phase  int
	err    error
}

func (w *mmoHoverGPUWitness) Layout(_, _ int) (int, int) { return 1280, 720 }
func (w *mmoHoverGPUWitness) Update() error {
	if w.err != nil {
		return w.err
	}
	if w.phase == 4 {
		return e.Termination
	}
	if w.base == nil {
		w.base = e.NewImage(1280, 720)
	}
	p := w.g.preview
	switch w.phase {
	case 1:
		f := p.s.Fields[w.target.ID()]
		f.Growth = 1
		p.s.Fields[w.target.ID()] = f
	case 2:
		delete(p.s.Fields, w.target.ID())
		for _, c := range []r.Cell{w.target.Add(0, 1), w.target.Add(0, -1), w.target.Add(-1, 0)} {
			p.s.Fields[c.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Moist: 15}
		}
		if w.g.cadence.feel.water.id == "" {
			mmoArmWaterQA(w.t, w.g, w.m, w.target)
		}
	}
	return nil
}
func (w *mmoHoverGPUWitness) Draw(dst *e.Image) {
	if w.err != nil || w.base == nil || w.phase >= 4 {
		return
	}
	g, p := w.g, w.g.preview
	p.wind.begin(p.frame, p.s.Rain())
	cam := p.cameraPixels()
	before, _ := json.Marshal(p.s)
	p.drawFarmScene(w.base, cam, 640, 360, 2, false)
	p.drawFarmScene(dst, cam, 640, 360, 2, false)
	if w.phase < 2 {
		v := w.target.Center()
		x, y := int(v.X*2)-cam.x, int(v.Y*2)-cam.y
		q, f, ok := g.mmoCropHoverPlot(cam, x, y)
		if !ok || q != w.target {
			w.err = fmt.Errorf("hover absent phase %d", w.phase)
			return
		}
		g.drawMMOCropHover(dst, cam, q, f)
	} else {
		level, targets, ok := g.mmoWaterPreview(g.cadence.feel.water.start.Add(time.Duration(w.phase-1)*400*time.Millisecond), true)
		if !ok || level != w.phase-1 {
			w.err = fmt.Errorf("charge absent phase %d", w.phase)
			return
		}
		g.drawMMOWaterPreview(dst, cam, targets)
	}
	after, _ := json.Marshal(p.s)
	if !bytes.Equal(before, after) {
		w.err = fmt.Errorf("state changed")
		return
	}
	bounds := image.Rect(0, 0, 1280, 720)
	a, b := make([]byte, bounds.Dx()*bounds.Dy()*4), make([]byte, bounds.Dx()*bounds.Dy()*4)
	w.base.ReadPixels(a)
	dst.ReadPixels(b)
	changes := 0
	for i := 0; i < len(a); i += 4 {
		if !bytes.Equal(a[i:i+4], b[i:i+4]) {
			changes++
			y := i / 4 / 1280
			if y < mmoFarmHUDHeight || y >= 626 {
				w.err = fmt.Errorf("overlay escaped viewport y%d", y)
				return
			}
		}
	}
	if changes == 0 {
		w.err = fmt.Errorf("overlay invisible phase %d", w.phase)
		return
	}
	w.t.Logf("phase=%d pixels=%d snapshot unchanged", w.phase, changes)
	if out := os.Getenv("COZY_QA_PRIVATE_OUTPUT"); out != "" {
		f, err := os.Create(filepath.Join(out, fmt.Sprintf("p4-hover-%s-%d.png", os.Getenv("COZY_MMO_WIDTH"), w.phase)))
		if err == nil {
			img := &image.RGBA{Pix: b, Stride: 1280 * 4, Rect: bounds}
			err = png.Encode(f, img)
			f.Close()
		}
		if err != nil {
			w.err = err
			return
		}
	}
	w.phase++
}
