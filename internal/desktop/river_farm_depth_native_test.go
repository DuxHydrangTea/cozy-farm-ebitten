//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func farmDepthNativeFixture(t *testing.T) (*r.State, []r.Cell) {
	t.Helper()
	s := r.New()
	s.Minutes, s.Phase, s.Remaining = 720, 0, 100
	var plots []r.Cell
	for radius := 1; len(s.Fields) < 8500 && radius < 200; radius++ {
		for row := 0; row < r.Rows && len(s.Fields) < 8500; row++ {
			for col := 0; col < r.Cols && len(s.Fields) < 8500; col++ {
				p := r.At(row, col)
				if absRiver(row-59)+absRiver(col-94) != radius || !s.CanCultivate(p) {
					continue
				}
				kind := r.CropWheat
				// Mature orchard, annual and sprout/growing/ready snapshots.
				if (row+col)%29 == 0 {
					kind = r.CropApple
				}
				s.Fields[p.ID()] = r.Plot{Moist: 60 + float64((row+col)%40), Growth: float64((row+col)%5) / 4, Planted: true, Crop: kind}
				plots = append(plots, p)
			}
		}
	}
	if len(s.Fields) != 8500 {
		t.Fatalf("fixture plots %d", len(s.Fields))
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("invalid synthetic fixture: %v", err)
	}
	return s, plots
}

func TestRiverFarmDepthNativeFixture(t *testing.T) {
	s, _ := farmDepthNativeFixture(t)
	t.Logf("%d validated legal planted fields", len(s.Fields))
}

// Real desktop scene witness. No files or save are written; use an explicitly
// authorized local pack only. The same target/source textures and same frozen
// state render the old all-callback queue and the candidate stable crop merge.
func TestRiverFarmDepthNativeParity(t *testing.T) {
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("opt-in real native scene with authorized local pack")
	}
	s, plots := farmDepthNativeFixture(t)
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, dir: r.At(1, 0), moving: -1, frame: 137, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	g.follow.reset(s.Player)
	g.debugTileGrid = true
	if len(plots) > 2 {
		g.aim = plots[0]
		g.effects = []fieldEffect{{cell: plots[0], tool: r.Sow, kind: r.Count, age: 1, life: 24}, {cell: plots[1], tool: r.Sow, kind: r.Count, age: 8, life: 24}, {cell: plots[2], tool: r.Reap, kind: r.Count, age: 8, life: 25}}
	}
	q := &farmJPEGNativeWitness{g: g}
	q.check = func() error {
		canvas := e.NewImage(1280, 720)
		defer canvas.Deallocate()
		a, b := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
		cameras := [][2]int{{0, 0}, {0, 3376}, {5120, 0}, {5120, 3376}, {2624, 1536}, {2625, 1537}, {2943, 1827}, {2880, 1696}}
		// Compare one cold/warm replacement case per camera and time, on
		// the same images to avoid screen resampling/allocation differences.
		var comparisons int
		for _, weather := range []bool{false, true} {
			s.Minutes, s.Phase, s.Remaining = 720, 0, 100
			if weather {
				s.Minutes, s.Phase = 22*60, 3
			}
			before, err := json.Marshal(s)
			if err != nil {
				return err
			}
			oldView, oldFore, oldPlayer := g.view, g.foreground, g.playerLayer
			for i, c := range cameras {
				cam := riverCamera{x: c[0], y: c[1], px: framePlayer(s.Player.X), py: framePlayer(s.Player.Y)}
				g.frame = 137 + i*8
				// Snapshot render-local wind and pen-facing caches; frame and
				// world remain frozen while comparing the two queue paths.
				wind := cloneFarmJPEGWind(g.wind)
				render := func(legacy bool, dst []byte) (riverTileSourceTrace, error) {
					g.wind = cloneFarmJPEGWind(wind)
					g.wind.begin(g.frame, s.Rain())
					canvas.Clear()
					g.view.Clear()
					g.foreground.Clear()
					g.playerLayer.Clear()
					trace := g.drawFarmSceneCropQueue(canvas, cam, 640, 360, 2, false, legacy)
					canvas.ReadPixels(dst)
					if g.view != oldView || g.foreground != oldFore || g.playerLayer != oldPlayer {
						return trace, fmt.Errorf("render targets not restored")
					}
					after, _ := json.Marshal(s)
					if !bytes.Equal(before, after) {
						return trace, fmt.Errorf("world state changed during draw")
					}
					return trace, nil
				}
				x, err := render(true, a)
				if err != nil {
					return err
				}
				y, err := render(false, b)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(x, y) {
					return fmt.Errorf("weather %v camera %v changed debug trace", weather, c)
				}
				if !bytes.Equal(a, b) {
					for n := range a {
						if a[n] != b[n] {
							return fmt.Errorf("weather %v camera %v pixel (%d,%d) channel %d changed %d -> %d", weather, c, n/4%1280, n/4/1280, n%4, a[n], b[n])
						}
					}
				}
				if len(g.farmCropScratch) != 0 || cap(g.farmCropScratch) != riverFarmCropScratchMax {
					return fmt.Errorf("scratch len/cap %d/%d", len(g.farmCropScratch), cap(g.farmCropScratch))
				}
				for _, c := range g.farmCropScratch[:cap(g.farmCropScratch)] {
					if c != (riverFarmCropLayer{}) {
						return fmt.Errorf("scratch not retired")
					}
				}
				comparisons++
			}
		}
		// Full-map capture uses legacy depth and must not resize or retain
		// visible scratch; existing TestFarmJPEGNativeRenderer independently
		// compares full output, UI, cache and save invariants.
		g.showRiverMap()
		before, _ := json.Marshal(s)
		ptr := &g.farmCropScratch[:cap(g.farmCropScratch)][0]
		full, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		after, _ := json.Marshal(s)
		if full.Bounds().Dx() != farmJPEGWidth || full.Bounds().Dy() != farmJPEGHeight || !bytes.Equal(before, after) || len(g.farmCropScratch) != 0 || ptr != &g.farmCropScratch[:cap(g.farmCropScratch)][0] {
			return fmt.Errorf("full JPEG changed state or crop scratch")
		}
		t.Logf("%d whole-scene exact RGBA comparisons, day/night/rain, camera borders, odd camera, stages/trees/FX; full JPEG kept legacy and unchanged scratch", comparisons)
		return nil
	}
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
	if !q.done {
		t.Fatal("native scene witness not run")
	}
}
