//go:build !js

package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// Both actual J and R3 JustPressed edges feed this same semantic action.
func TestFarmJPEGMapShortcutDoesNotStealPinsOrClose(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	pin := r.At(55, 92)
	g.mapPin.hasPin, g.mapPin.pin = true, pin
	g.mapPin.cursor = r.At(58, 93)
	// J/R3 cancels an armed mouse-on-terrain release, not the old pin.
	x, y := riverMapCellPoint(r.At(56, 92))
	g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), press: true})
	g.stepRiverMapPin(riverMapPinInput{jpeg: true})
	if g.farmJPEG.phase != farmJPEGQueued || g.mapPin.pin != pin || !g.mapPin.hasPin || g.mapPin.pointer != riverMapPointerNone {
		t.Fatal("shortcut stole map pin")
	}
	g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), release: true})
	if g.mapPin.pin != pin {
		t.Fatal("old release changed pin")
	}
	g.cancelQueuedFarmJPEG()
	g.stepRiverMapPin(riverMapPinInput{jpeg: true, clear: true})
	if g.farmJPEG.phase != farmJPEGIdle || g.mapPin.hasPin {
		t.Fatal("clear did not retain priority")
	}
	g.stepRiverMapPin(riverMapPinInput{jpeg: true, set: true})
	if g.farmJPEG.phase != farmJPEGIdle || !g.mapPin.hasPin {
		t.Fatal("pin set conflict")
	}
	g.stepRiverMapPin(riverMapPinInput{jpeg: true, dx: 1})
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("navigation fired export")
	}
	g.stepRiverMapPin(riverMapPinInput{jpeg: true, lostFocus: true})
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("lost focus fired export")
	}
	g.stepRiverMapPin(riverMapPinInput{jpeg: true, close: true})
	if g.farmJPEG.phase != farmJPEGIdle || g.mapOpen {
		t.Fatal("close did not retain priority")
	}
	g.requestFarmJPEG()
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("out of map fired export")
	}
}

func TestFarmJPEGInFlightShortcutAndStatusLayout(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	ch := make(chan farmJPEGResult, 1)
	g.farmJPEG = farmJPEGExport{phase: farmJPEGEncoding, result: ch, message: "Đang mã hóa JPEG…"}
	g.stepRiverMapPin(riverMapPinInput{jpeg: true})
	b := riverMapJPEGBox
	x, y := b.x+b.w/2, b.y+b.h/2
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, press: true})
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, release: true})
	if g.farmJPEG.phase != farmJPEGEncoding || g.farmJPEG.result != ch {
		t.Fatal("busy key/mouse replaced encoding")
	}
	g.pollFarmJPEG()
	if g.farmJPEG.phase != farmJPEGEncoding {
		t.Fatal("poll consumed nonexistent completion")
	}
	ch <- farmJPEGResult{name: "Đã lưu: cozy-farm-20261226-215744.980314256.jpg"}
	now := time.Now()
	g.pollFarmJPEGAt(now)
	if g.farmJPEG.phase != farmJPEGIdle || g.farmJPEG.failed || g.farmJPEG.readyAt.Sub(now) != 500*time.Millisecond {
		t.Fatal("completion did not enter exact monotonic cooldown")
	}
	message := g.farmJPEG.message
	g.stepRiverMapPin(riverMapPinInput{jpeg: true})
	g.requestFarmJPEGAt(now.Add(499 * time.Millisecond))
	if g.farmJPEG.phase != farmJPEGIdle || g.farmJPEG.message != message {
		t.Fatal("queued event fired during cooldown")
	}
	// Press begins during cooldown and release occurs after: must not
	// acquire a valid pointer owner just by waiting.
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, press: true})
	if g.mapPin.pointer != riverMapPointerNone {
		t.Fatal("cooldown pointer armed")
	}
	g.farmJPEG.readyAt = time.Now().Add(-time.Millisecond)
	g.stepRiverMapPin(riverMapPinInput{x: x, y: y, release: true})
	if g.farmJPEG.phase != farmJPEGIdle {
		t.Fatal("deferred input escaped cooldown")
	}
	g.farmJPEG.readyAt = now.Add(500 * time.Millisecond)
	g.requestFarmJPEGAt(now.Add(500 * time.Millisecond))
	if g.farmJPEG.phase != farmJPEGQueued {
		t.Fatal("fresh input at cooldown boundary not accepted")
	}
	// Closing the F4 map is never blocked by cooldown.
	g.cancelQueuedFarmJPEG()
	g.farmJPEG.readyAt = time.Now().Add(time.Second)
	g.stepRiverMapPin(riverMapPinInput{close: true, jpeg: true})
	if g.mapOpen {
		t.Fatal("cooldown swallowed F4 close")
	}

	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	ui := &Game{font: face, riverMetrics: &riverTextMetrics{}}
	status := image.Rect(farmJPEGStatusX, 64, farmJPEGStatusX+farmJPEGStatusWidth, 106)
	rect := func(b box) image.Rectangle { return image.Rect(b.x, b.y, b.x+b.w, b.y+b.h) }
	for _, dims := range [][2]int{{1280, 720}, {960, 600}} {
		scale := math.Min(float64(dims[0])/1280, float64(dims[1])/720)
		// At physical 960×600 letterbox and 1280×720 these logical regions
		// remain independently separated, with a real pixel gutter.
		areas := []image.Rectangle{status, rect(riverMapJPEGBox), rect(riverMapClose.b), rect(riverMapPinNoteBox), rect(riverMapPinGuideBox)}
		for i, a := range areas {
			for j, b := range areas {
				if i != j && a.Overlaps(b) {
					t.Fatal("map header/footer overlap", dims, i, j)
				}
			}
			if float64(a.Dx())*scale < 12 || float64(a.Dy())*scale < 12 || !a.In(rect(riverMapFrame)) {
				t.Fatal("map area clipped", dims, a)
			}
		}
	}
	if farmJPEGStatusX+farmJPEGStatusWidth > riverMapJPEGBox.x-30 {
		t.Fatal("status not separated by gutter")
	}
	for _, in := range []string{"cozy-farm-20261226-215744.980314256-123.jpg", "Không ghi được ảnh: tên tệp vượt quá giới hạn của thư mục tải xuống"} {
		label := farmJPEGStatusText(ui, in, 13)
		if !utf8.ValidString(label) || ui.measure(label, 13) > farmJPEGStatusWidth {
			t.Fatal("header status overflow", label)
		}
		if strings.HasSuffix(in, ".jpg") && !strings.HasSuffix(label, "jpg") {
			t.Fatal("filename lost extension")
		}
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
		oldView, oldForeground, oldPlayer, oldWind, oldArt, oldShore := g.view, g.foreground, g.playerLayer, cloneFarmJPEGWind(g.wind), maps.Clone(g.art), g.shoreArtGeneration
		oldBrush, oldFoot, oldHeads, oldEffects, oldRoute := maps.Clone(g.brushShapes), g.footBrush, maps.Clone(g.animalHeadings.pen), slices.Clone(g.effects), slices.Clone(g.route)
		full, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		after, _ := json.Marshal(s)
		disk, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(disk, raw) || !bytes.Equal(before, after) || g.frame != frame || g.follow != follow || g.cameraPixels() != cam || g.mapPin != pin || s.SelectedCrop != selected || g.saveRevision != rev || g.view != oldView || g.foreground != oldForeground || g.playerLayer != oldPlayer || !reflect.DeepEqual(g.wind, oldWind) || !maps.Equal(g.art, oldArt) || g.shoreArtGeneration != oldShore || !maps.Equal(g.brushShapes, oldBrush) || g.footBrush != oldFoot || !maps.Equal(g.animalHeadings.pen, oldHeads) || !reflect.DeepEqual(g.effects, oldEffects) || !slices.Equal(g.route, oldRoute) {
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
		check := func(full *image.RGBA, ox, oy int, roi image.Rectangle, weather bool) error {
			view, fg, player := g.view, g.foreground, g.playerLayer
			g.view, g.foreground, g.playerLayer = e.NewImage(641, 361), e.NewImage(641, 361), e.NewImage(64, 64)
			scale := 2
			if weather {
				scale = 1
			}
			dst := e.NewImage(640*scale, 360*scale)
			defer func() {
				dst.Deallocate()
				g.view.Deallocate()
				g.foreground.Deallocate()
				g.playerLayer.Deallocate()
				g.view, g.foreground, g.playerLayer = view, fg, player
			}()
			g.wind.begin(g.frame, g.s.Rain())
			viewport := riverCamera{x: ox * 2, y: oy * 2, px: framePlayer(s.Player.X), py: framePlayer(s.Player.Y)}
			if weather {
				viewport.px = 2 * int(math.Round(s.Player.X))
				viewport.py = 2 * int(math.Round(s.Player.Y))
			}
			g.drawFarmScene(dst, viewport, 640, 360, float64(scale), weather)
			raw := make([]byte, 640*360*scale*scale*4)
			dst.ReadPixels(raw)
			var total, bad int
			for y := roi.Min.Y; y < roi.Max.Y; y++ {
				for x := roi.Min.X; x < roi.Max.X; x++ {
					fc := full.RGBAAt(x, y)
					i := ((y-oy)*scale*640*scale + (x-ox)*scale) * 4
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
			t.Logf("native reference scale=%d weather=%v region %v matched %d/%d", scale, weather, roi, total-bad, total)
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
			if err = check(full, a.ox, a.oy, a.roi, false); err != nil {
				return err
			}
		}
		// Real heavy rain/wind and evening tint. The full-state deep snapshot
		// checks the original wind maps/config/slice rather than aliasing
		// changed values. Full and clipped weather share world coordinates.
		s.Minutes, s.Phase, s.Remaining = 22*60, 3, 100
		g.wind.mute = false
		if !g.wind.active() || s.Rain() != 1 {
			return errors.New("actual wind/rain fixture not active")
		}
		wind := cloneFarmJPEGWind(g.wind)
		art := maps.Clone(g.art)
		route, effects, heads, brush, foot := slices.Clone(g.route), slices.Clone(g.effects), maps.Clone(g.animalHeadings.pen), maps.Clone(g.brushShapes), g.footBrush
		wetBefore, _ := json.Marshal(s)
		wetFollow, wetCam, wetPin, wetFrame, wetShore := g.follow, g.cameraPixels(), g.mapPin, g.frame, g.shoreArtGeneration
		rainy, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		rainyAgain, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		if !bytes.Equal(rainy.Pix, rainyAgain.Pix) || bytes.Equal(full.Pix, rainy.Pix) {
			return errors.New("frozen real rain/wind capture not deterministic/distinct")
		}
		// Isolate the existing actual rain atlas, without changing any weather
		// or animation clock. The capture must include visible real drop texels,
		// not a half-scale nearest sprite whose diagonal rasterizes away.
		nativeRain := g.art["rain"]
		blank := e.NewImage(nativeRain.Bounds().Dx(), nativeRain.Bounds().Dy())
		g.art["rain"] = blank
		noDrops, err := g.captureFarmJPEGFrame()
		g.art["rain"] = nativeRain
		blank.Deallocate()
		if err != nil {
			return err
		}
		rainPixels := 0
		for i := 0; i < len(rainy.Pix); i += 4 {
			if !bytes.Equal(rainy.Pix[i:i+3], noDrops.Pix[i:i+3]) {
				rainPixels++
			}
		}
		if rainPixels < 1000 {
			return fmt.Errorf("rain overlay disappeared: %d pixels", rainPixels)
		}
		t.Logf("actual heavy-rain native sprite changes %d world pixels", rainPixels)

		wetAfter, _ := json.Marshal(s)
		disk, err = os.ReadFile(p)
		if err != nil || !bytes.Equal(wetBefore, wetAfter) || !bytes.Equal(disk, raw) || g.frame != wetFrame || g.follow != wetFollow || g.cameraPixels() != wetCam || g.mapPin != wetPin || g.shoreArtGeneration != wetShore || !maps.Equal(g.art, art) || !reflect.DeepEqual(g.wind, wind) || !slices.Equal(g.route, route) || !reflect.DeepEqual(g.effects, effects) || !maps.Equal(g.animalHeadings.pen, heads) || !maps.Equal(g.brushShapes, brush) || g.footBrush != foot || g.saveRevision != rev {
			return errors.New("real rain/wind capture mutated state/cache/saved bytes")
		}
		// Check on a native clipped view across old viewport seams and actual
		// waterfront and pen. The global weather plane must not repeat/tile
		// viewport-local weather or shift when showing a different region.
		for _, a := range tests {
			if err = check(rainy, a.ox, a.oy, a.roi, true); err != nil {
				return err
			}
		}
		for i := 3; i < len(rainy.Pix); i += 4 {
			if rainy.Pix[i] != 255 {
				return fmt.Errorf("rainy map transparent pixel %d", i/4)
			}
		}
		wetJPEG, err := encodeFarmJPEG(rainy)
		if err != nil {
			return err
		}
		wetCfg, err := jpeg.DecodeConfig(bytes.NewReader(wetJPEG))
		if err != nil || wetCfg.Width != 3200 || wetCfg.Height != 2048 {
			return fmt.Errorf("bad rainy JPEG %v %v", wetCfg, err)
		}
		data, err := encodeFarmJPEG(full)
		if err != nil {
			return err
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != 3200 || cfg.Height != 2048 {
			return fmt.Errorf("bad JPEG %v %v", cfg, err)
		}
		// Source-only baseline/candidate parity witness for the synthetic
		// fixture: no save or rendered assets are attached to the report.
		t.Logf("export SHA256 day RGBA=%x JPEG=%x rain RGBA=%x JPEG=%x", sha256.Sum256(full.Pix), sha256.Sum256(data), sha256.Sum256(rainy.Pix), sha256.Sum256(wetJPEG))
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
