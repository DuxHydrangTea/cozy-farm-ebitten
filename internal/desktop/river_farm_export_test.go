//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestFarmJPEGMapFreshPointerOnly(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	b := riverMapJPEGBox
	x, y := b.x+b.w/2, b.y+b.h/2
	if b.contains(riverMapClose.b.x, riverMapClose.b.y) || riverMapArea.contains(x, y) {
		t.Fatal("export must own its own map hitbox")
	}
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, release: true})
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("unarmed release requested export")
	}
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, press: true})
	g.stepRiverMapPin(riverMapPinInput{lostFocus: true})
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, release: true})
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("focus loss kept export armed")
	}
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, press: true})
	g.stepRiverMapPin(riverMapPinInput{x: riverMapArea.x + 1, y: riverMapArea.y + 1, release: true})
	if g.farmJPEG.phase != farmJPEGIdle || g.mapPin.hasPin {
		t.Fatal("drag released into pin/export")
	}
	before, _ := json.Marshal(g.s)
	frame, cam, rev := g.frame, g.cameraPixels(), g.saveRevision
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, press: true})
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, release: true})
	if g.farmJPEG.phase != farmJPEGQueued || !g.mapOpen || g.mapPin.hasPin {
		t.Fatal("F4 actual map button failed")
	}
	old := g.farmJPEG
	g.requestFarmJPEG()
	if g.farmJPEG.phase != old.phase || g.farmJPEG.message != old.message {
		t.Fatal("repeated request replaced in-flight request")
	}
	after, _ := json.Marshal(g.s)
	if !bytes.Equal(before, after) || g.frame != frame || g.cameraPixels() != cam || g.saveRevision != rev {
		t.Fatal("export request changed gameplay")
	}
	g.stepRiverMapPin(riverMapPinInput{close: true})
	if g.farmJPEG.phase != farmJPEGIdle || g.mapOpen {
		t.Fatal("closing before capture did not cancel")
	}
	g.s.Player = r.FarmTownGate().Center()
	if !g.s.TryTravel() {
		t.Fatal("fixture town")
	}
	g.mapOpen = true
	g.requestFarmJPEG()
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("town requested farm export")
	}
}
func TestFarmJPEGQualityDimensionsAndExclusiveFilename(t *testing.T) {
	if farmJPEGWidth != 3200 || farmJPEGHeight != 2048 || farmJPEGQuality != 95 {
		t.Fatal("native export contract")
	}
	im := image.NewRGBA(image.Rect(0, 0, farmJPEGWidth, farmJPEGHeight))
	for y := 0; y < farmJPEGHeight; y++ {
		for x := 0; x < farmJPEGWidth; x++ {
			im.SetRGBA(x, y, color.RGBA{uint8((x/64)%2*200 + 20), uint8((y/64)%2*180 + 30), 70, 255})
		}
	}
	out, err := encodeFarmJPEG(im)
	if err != nil {
		t.Fatal(err)
	}
	ref := bytes.Buffer{}
	if err = jpeg.Encode(&ref, im, &jpeg.Options{Quality: 95}); err != nil || !bytes.Equal(ref.Bytes(), out) {
		t.Fatal("not actual JPEG quality95", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 3200 || cfg.Height != 2048 {
		t.Fatal(cfg, err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{0, 0}, {3199, 0}, {0, 2047}, {3199, 2047}, {640, 360}, {1600, 1024}} {
		// JPEG color differs slightly from source; broad quadrants preserve edge data.
		if decoded.At(p.X, p.Y) == nil {
			t.Fatal("missing corner", p)
		}
	}
	if _, err = encodeFarmJPEG(image.NewRGBA(image.Rect(0, 0, 640, 360))); err == nil {
		t.Fatal("accepted wrong viewport")
	}
	dir := t.TempDir()
	now := time.Date(2026, 12, 26, 21, 0, 0, 1, time.UTC)
	p1, err := writeFarmJPEGExclusive(dir, out, now)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := writeFarmJPEGExclusive(dir, []byte("second"), now)
	if err != nil || p1 == p2 {
		t.Fatal("filename collision", err)
	}
	got, err := os.ReadFile(p1)
	if err != nil || !bytes.Equal(got, out) {
		t.Fatal("existing JPEG overwritten", err)
	}
	file := filepath.Join(dir, "not-directory")
	if err = os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = writeFarmJPEGExclusive(file, out, now); err == nil {
		t.Fatal("failed directory reported success")
	}
}

// Real renderer witness uses the owner's explicitly supplied local pack, not
// any downloaded test art; no pixels or saves enter Git. Run individually
// under native display/Xvfb to permit Ebitengine ReadPixels.
type farmJPEGNativeWitness struct {
	g     *riverGame
	check func() error
	err   error
	done  bool
}

func (q *farmJPEGNativeWitness) Layout(w, h int) (int, int) { return 1280, 720 }
func (q *farmJPEGNativeWitness) Update() error {
	if q.done {
		return e.Termination
	}
	return nil
}
func (q *farmJPEGNativeWitness) Draw(_ *e.Image) {
	if !q.done {
		q.err = q.check()
		q.done = true
	}
}

func TestFarmJPEGNativeRenderer(t *testing.T) {
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("opt-in actual native pack renderer JPEG witness")
	}
	s := r.New()
	// Committed QA fixture plants near four edges and around former camera
	// seams; not a real player save, and no assets written.
	s.Minutes, s.Phase, s.Remaining = 720, 0, 100
	for _, p := range []r.Cell{r.At(0, 0), r.At(0, 199), r.At(127, 0), r.At(127, 199), r.At(22, 39), r.At(22, 40), r.At(23, 39), r.At(23, 40), r.At(60, 95)} {
		if s.CanCultivate(p) {
			s.Fields[p.ID()] = r.Plot{Moist: 100, Growth: 1, Planted: true, Crop: r.CropWheat}
		}
	}
	p := filepath.Join(t.TempDir(), "river.json")
	if err := save.SaveRiver(p, s); err != nil {
		t.Fatal(err)
	}
	s, rev, err := save.OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, path: p, saveRevision: rev, dir: r.At(1, 0), moving: -1, frame: 137, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	g.wind.mute = true
	g.follow.reset(s.Player)
	g.showRiverMap()
	g.mapPin.hasPin = true
	g.mapPin.pin = r.At(55, 92)
	// Deliberately place live rendering at an ordinary camera, with HUD
	// debug toggles and map pin present. The JPEG must omit them.
	g.debugTileGrid = true
	g.debugCollision = true
	q := &farmJPEGNativeWitness{g: g}
	q.check = func() error {
		before, _ := json.Marshal(s)
		frame, follow, cam, pin, selected := g.frame, g.follow, g.cameraPixels(), g.mapPin, s.SelectedCrop
		oldView, oldForeground, oldPlayer, oldWind, oldArtCount, oldShore := g.view, g.foreground, g.playerLayer, g.wind, len(g.art), g.shoreArtGeneration
		full, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		after, _ := json.Marshal(s)
		disk, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(disk, raw) || !bytes.Equal(before, after) || g.frame != frame || g.follow != follow || g.cameraPixels() != cam || g.mapPin != pin || s.SelectedCrop != selected || g.saveRevision != rev || g.view != oldView || g.foreground != oldForeground || g.playerLayer != oldPlayer || !reflect.DeepEqual(g.wind, oldWind) || len(g.art) != oldArtCount || g.shoreArtGeneration != oldShore {
			return errors.New("capture modified live frame/state/cache/save")
		}
		if !g.mapOpen || !g.debugTileGrid || !g.debugCollision {
			return errors.New("capture changed live modal/debug")
		}
		// The entire map is opaque, including right/bottom edges.
		for i := 3; i < len(full.Pix); i += 4 {
			if full.Pix[i] != 255 {
				return fmt.Errorf("transparent world pixel %d", i/4)
			}
		}
		// Compare the actual old-sized 2× renderer (no HUD) at world positions
		// from all corners and at former camera seams. Each crop/terrain patch
		// is inside that reference viewport away from its culling boundary;
		// absolute map edges are included where the viewport begins/ends there.
		g.debugTileGrid = false
		g.debugCollision = false
		check := func(ox, oy int, roi image.Rectangle) error {
			view, fg, player := g.view, g.foreground, g.playerLayer
			g.view, g.foreground, g.playerLayer = e.NewImage(641, 361), e.NewImage(641, 361), e.NewImage(64, 64)
			dst := e.NewImage(1280, 720)
			defer func() {
				dst.Deallocate()
				g.view.Deallocate()
				g.foreground.Deallocate()
				g.playerLayer.Deallocate()
				g.view, g.foreground, g.playerLayer = view, fg, player
			}()
			g.wind.begin(g.frame, g.s.Rain())
			viewport := riverCamera{x: ox * 2, y: oy * 2, px: framePlayer(s.Player.X), py: framePlayer(s.Player.Y)}
			g.drawFarmScene(dst, viewport, 640, 360, 2, false)
			raw := make([]byte, 1280*720*4)
			dst.ReadPixels(raw)
			var total, bad int
			for y := roi.Min.Y; y < roi.Max.Y; y++ {
				for x := roi.Min.X; x < roi.Max.X; x++ {
					fc := full.RGBAAt(x, y)
					i := ((y-oy)*2*1280 + (x-ox)*2) * 4
					if i < 0 || i+3 >= len(raw) {
						return fmt.Errorf("ROI out of range %v", roi)
					}
					total++
					// Compare exact post-tint color except possible 1-channel rounding.
					if absRiver(int(fc.R)-int(raw[i])) > 2 || absRiver(int(fc.G)-int(raw[i+1])) > 2 || absRiver(int(fc.B)-int(raw[i+2])) > 2 || fc.A != raw[i+3] {
						bad++
					}
				}
			}
			if bad > total/100 {
				return fmt.Errorf("world ROI %v mismatch %d/%d", roi, bad, total)
			}
			t.Logf("native 2x reference region %v matched %d/%d", roi, total-bad, total)
			return nil
		}
		tests := []struct {
			ox, oy int
			roi    image.Rectangle
		}{
			{0, 0, image.Rect(0, 0, 64, 64)},
			{2560, 0, image.Rect(3136, 0, 3200, 64)},
			{0, 1688, image.Rect(0, 1984, 64, 2048)},
			{2560, 1688, image.Rect(3136, 1984, 3200, 2048)},
			{400, 160, image.Rect(600, 320, 680, 400)},       // crosses old 640/360 seams
			{2080, 1328, image.Rect(2288, 1488, 2376, 1560)}, // actual dock/boat/water
			{1152, 704, image.Rect(1200, 928, 1360, 1024)},   // barn/rails/livestock
			{1344, 704, image.Rect(1456, 912, 1568, 992)},    // starter prepared crops
		}
		for _, a := range tests {
			if err = check(a.ox, a.oy, a.roi); err != nil {
				return err
			}
		}
		data, err := encodeFarmJPEG(full)
		if err != nil {
			return err
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != 3200 || cfg.Height != 2048 {
			return fmt.Errorf("bad JPEG %v %v", cfg, err)
		}
		return nil
	}
	e.SetWindowSize(1280, 720)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if !q.done || q.err != nil {
		t.Fatal("actual native render", q.err)
	}
}
func framePlayer(v float64) int { return int(math.Round(2 * v)) }
