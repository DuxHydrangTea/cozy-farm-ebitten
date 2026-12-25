package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

type originalFXRenderCase struct {
	name string
	g    *riverGame
	draw func(*riverGame, *e.Image, bool)
	roi  image.Rectangle
}
type originalFXRenderQA struct {
	cases         []originalFXRenderCase
	i             int
	out           string
	width, height int
	err           error
}

func (q *originalFXRenderQA) Layout(_, _ int) (int, int) { return 1280, 720 }
func (q *originalFXRenderQA) Update() error {
	if q.err != nil || q.i >= len(q.cases) {
		return e.Termination
	}
	return nil
}
func (q *originalFXRenderQA) Draw(dst *e.Image) {
	if q.err != nil || q.i >= len(q.cases) {
		return
	}
	c := q.cases[q.i]
	bg := color.RGBA{95, 125, 87, 255}
	a := e.NewImage(1280, 720)
	defer a.Deallocate()
	a.Fill(bg)
	dst.Fill(bg)
	c.draw(c.g, a, false)
	c.draw(c.g, dst, true)
	before, after := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
	a.ReadPixels(before)
	dst.ReadPixels(after)
	diff := 0
	for y := 0; y < 720; y++ {
		for x := 0; x < 1280; x++ {
			i := 4 * (y*1280 + x)
			if !bytes.Equal(before[i:i+4], after[i:i+4]) {
				diff++
				if !(image.Pt(x, y).In(c.roi)) {
					q.err = fmt.Errorf("%s unexpected diff outside reserved region (%d,%d)", c.name, x, y)
					return
				}
			}
		}
	}
	if diff == 0 {
		q.err = fmt.Errorf("%s missing approved rendered art", c.name)
	}
}

// SetWindowSize takes device-independent pixels. The final framebuffer uses
// physical pixels; at 125%, 1280x720 DIP is 1600x900. Validate both the
// requested size and the engine-provided aspect-preserving transform rather
// than accepting any framebuffer or changing system DPI.
func originalFXViewport(physical, logical image.Rectangle, w, h int, dpi float64, geo e.GeoM, roi image.Rectangle) (image.Rectangle, error) {
	if w <= 0 || h <= 0 || dpi <= 0 || math.IsNaN(dpi) || math.IsInf(dpi, 0) {
		return image.Rectangle{}, fmt.Errorf("invalid requested viewport %dx%d at DPI factor %g", w, h, dpi)
	}
	if logical != image.Rect(0, 0, 1280, 720) || roi.Empty() || !roi.In(logical) {
		return image.Rectangle{}, fmt.Errorf("invalid logical canvas %v or FX ROI %v", logical, roi)
	}
	pixelW, pixelH := float64(w)*dpi, float64(h)*dpi
	// A fractional physical pixel may be rounded up or down by the OS.
	within := func(actual int, target float64) bool {
		return float64(actual) >= math.Floor(target) && float64(actual) <= math.Ceil(target)
	}
	if physical.Min != (image.Point{}) || physical.Empty() || !within(physical.Dx(), pixelW) || !within(physical.Dy(), pixelH) {
		return image.Rectangle{}, fmt.Errorf("physical viewport %v; requested %dx%d DIP at %.2fx = %.2fx%.2f physical pixels", physical, w, h, dpi, pixelW, pixelH)
	}
	scale := math.Min(float64(physical.Dx())/float64(logical.Dx()), float64(physical.Dy())/float64(logical.Dy()))
	offsetX := (float64(physical.Dx()) - float64(logical.Dx())*scale) / 2
	offsetY := (float64(physical.Dy()) - float64(logical.Dy())*scale) / 2
	near := func(actual, expected float64) bool { return math.Abs(actual-expected) <= 1e-6 }
	if !near(geo.Element(0, 0), scale) || !near(geo.Element(1, 1), scale) || !near(geo.Element(0, 1), 0) || !near(geo.Element(1, 0), 0) ||
		!near(geo.Element(0, 2), offsetX) || !near(geo.Element(1, 2), offsetY) {
		return image.Rectangle{}, fmt.Errorf("invalid final-screen transform for physical viewport %v: %v (scale %.6f, offset %.6f/%.6f)", physical, geo, scale, offsetX, offsetY)
	}
	x0, y0 := geo.Apply(float64(roi.Min.X), float64(roi.Min.Y))
	x1, y1 := geo.Apply(float64(roi.Max.X), float64(roi.Max.Y))
	mapped := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
	if mapped.Empty() || !mapped.In(physical) {
		return image.Rectangle{}, fmt.Errorf("FX ROI %v clips after mapping to physical viewport %v", mapped, physical)
	}
	return mapped, nil
}

func TestOriginalFXViewportDPI(t *testing.T) {
	// Synthetic geometry only. Native renderer tests still exercise the
	// actual framebuffer separately; no attempt to simulate Windows DPI.
	for _, tc := range []struct {
		name           string
		w, h, pw, ph   int
		dpi, scale, ty float64
		want           image.Rectangle
	}{
		{"large-100", 1280, 720, 1280, 720, 1, 1, 0, image.Rect(914, 12, 946, 44)},
		{"large-125", 1280, 720, 1600, 900, 1.25, 1.25, 0, image.Rect(1142, 15, 1183, 55)},
		{"small-100", 960, 600, 960, 600, 1, .75, 30, image.Rect(685, 39, 710, 63)},
		{"small-125", 960, 600, 1200, 750, 1.25, .9375, 37.5, image.Rect(856, 48, 887, 79)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var geo e.GeoM
			geo.Scale(tc.scale, tc.scale)
			geo.Translate(0, tc.ty)
			physical := image.Rect(0, 0, tc.pw, tc.ph)
			logical := image.Rect(0, 0, 1280, 720)
			roi := image.Rect(914, 12, 946, 44)
			got, err := originalFXViewport(physical, logical, tc.w, tc.h, tc.dpi, geo, roi)
			if err != nil || got != tc.want {
				t.Fatalf("ROI %v want %v; %v", got, tc.want, err)
			}
			// Reject prior false assumption and wrong matrix/layout even if
			// the ROI alone happens to be within viewport.
			if _, err := originalFXViewport(image.Rect(0, 0, tc.pw-2, tc.ph), logical, tc.w, tc.h, tc.dpi, geo, roi); err == nil {
				t.Fatal("accepted incorrect physical size")
			}
			wrong := geo
			wrong.Translate(1, 0)
			if _, err := originalFXViewport(physical, logical, tc.w, tc.h, tc.dpi, wrong, roi); err == nil {
				t.Fatal("accepted incorrect transform")
			}
			if _, err := originalFXViewport(physical, logical, tc.w, tc.h, tc.dpi, geo, image.Rect(1270, 710, 1290, 730)); err == nil {
				t.Fatal("accepted out-of-canvas ROI")
			}
			if tc.dpi == 1.25 {
				if _, err := originalFXViewport(image.Rect(0, 0, tc.w, tc.h), logical, tc.w, tc.h, tc.dpi, geo, roi); err == nil {
					t.Fatal("accepted logical size as physical at 125%")
				}
			}
		})
	}
}

func (q *originalFXRenderQA) DrawFinalScreen(screen e.FinalScreen, offscreen *e.Image, geo e.GeoM) {
	e.DefaultDrawFinalScreen(screen, offscreen, geo)
	if q.err != nil || q.i >= len(q.cases) {
		return
	}
	b := screen.Bounds()
	monitor := e.Monitor()
	if monitor == nil {
		q.err = fmt.Errorf("native FX render has no monitor for physical framebuffer validation")
		return
	}
	if _, err := originalFXViewport(b, offscreen.Bounds(), q.width, q.height, monitor.DeviceScaleFactor(), geo, q.cases[q.i].roi); err != nil {
		q.err = fmt.Errorf("%s: %w", q.cases[q.i].name, err)
		return
	}
	frame := e.NewImage(b.Dx(), b.Dy())
	defer frame.Deallocate()
	frame.Fill(color.Black)
	op := &e.DrawImageOptions{GeoM: geo}
	if geo.Element(0, 0) < 1 {
		op.Filter = e.FilterLinear
	} else if geo.Element(0, 0) != float64(int(geo.Element(0, 0))) {
		op.Filter = e.FilterPixelated
	}
	frame.DrawImage(offscreen, op)
	im := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	frame.ReadPixels(im.Pix)
	path := filepath.Join(q.out, q.cases[q.i].name+"-"+strconv.Itoa(q.width)+".png")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		err = png.Encode(f, im)
		f.Close()
	}
	q.err = err
	q.i++
}
func TestOriginalFXNativeRender(t *testing.T) {
	dir := os.Getenv("COZY_ORIGINAL_FX_QA_DIR")
	if dir == "" {
		t.Skip("opt-in native Ebitengine render QA, no licensed art")
	}
	if rel, err := filepath.Rel(os.TempDir(), dir); err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || len(rel) >= 3 && rel[:3] == "../" {
		t.Fatal("must use separate temp directory")
	}
	w, h := 1280, 720
	if os.Getenv("COZY_ORIGINAL_FX_QA_WIDTH") == "960" {
		w, h = 960, 600
	}
	q := &originalFXRenderQA{out: dir, width: w, height: h}
	fontBytes, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	font, err := text.NewGoTextFaceSource(bytes.NewReader(fontBytes))
	if err != nil {
		t.Fatal(err)
	}
	for _, reduced := range []bool{false, true} {
		suffix := "-normal"
		if reduced {
			suffix = "-reduced"
		}
		makeGame := func(scene string) *riverGame {
			g := farmCheckGame()
			g.ui = &Game{font: font, riverMetrics: &riverTextMetrics{}, reduced: reduced}
			g.art = map[string]*e.Image{}
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			return g
		}
		hoe := makeGame("feel-hoe-hit")
		hoe.effects[0].age = 7
		q.cases = append(q.cases, originalFXRenderCase{"hoe" + suffix, hoe, func(g *riverGame, dst *e.Image, on bool) {
			// Actual contact draw on a neutral soil plate, no licensed terrain.
			g.view = dst
			fill(dst, 600, 334, 80, 52, rgb{164, 110, 76, 255})
			if on {
				g.drawSoilContact(g.effects[0], 640, 360)
			}
		}, image.Rect(632, 352, 648, 368)})
		forge := makeGame("forge-bought")
		forge.forge.receipts[0].age = 9
		q.cases = append(q.cases, originalFXRenderCase{"forge" + suffix, forge, func(g *riverGame, dst *e.Image, on bool) {
			g.forge.receipts[0].spark = on
			g.drawTownOverlay(dst)
		}, image.Rect(571, 241, 603, 273)})
		steam := makeGame("kitchen-working")
		steam.originalFX.steamAge = 18
		q.cases = append(q.cases, originalFXRenderCase{"steam" + suffix, steam, func(g *riverGame, dst *e.Image, on bool) {
			if on {
				g.drawTownOverlay(dst)
			} else {
				g.drawKitchen(dst)
			}
		}, image.Rect(580, 105, 612, 137)})
		discovery := makeGame("kitchen-ready")
		discovery.kitchenActivate(kitchenCollect)
		b := discovery.beginOriginalFX(true)
		discovery.kitchenActivate(kitchenConfirm)
		discovery.endOriginalFX(b, true)
		if discovery.originalFX.discoveryLife != 30 {
			t.Fatal("actual new discovery absent")
		}
		discovery.originalFX.discoveryLife = 18
		q.cases = append(q.cases, originalFXRenderCase{"discovery" + suffix, discovery, func(g *riverGame, dst *e.Image, on bool) {
			g.drawTownOverlay(dst)
			if on {
				g.drawOriginalDiscoveryFX(dst)
			}
		}, image.Rect(914, 12, 946, 44)})
	}
	e.SetWindowSize(w, h)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.i != len(q.cases) {
		t.Fatalf("native render: %d/%d %v", q.i, len(q.cases), q.err)
	}
}
