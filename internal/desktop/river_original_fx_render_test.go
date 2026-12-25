package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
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
func (q *originalFXRenderQA) DrawFinalScreen(screen e.FinalScreen, offscreen *e.Image, geo e.GeoM) {
	e.DefaultDrawFinalScreen(screen, offscreen, geo)
	if q.err != nil || q.i >= len(q.cases) {
		return
	}
	b := screen.Bounds()
	if b.Dx() != q.width || b.Dy() != q.height {
		q.err = fmt.Errorf("viewport %v expected %dx%d", b, q.width, q.height)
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
