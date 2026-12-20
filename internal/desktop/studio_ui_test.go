package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

func studioKey(g *Game, k studioKeys) { _ = g.step(input{slot: -1, studio: k}) }
func TestStudioIsReadOnlyUntilFreshPresentedAction(t *testing.T) {
	g := testDesktop()
	before := g.state
	cam := g.camera
	// O takes the entire opening frame (simultaneous F2 cannot switch locale or save).
	_ = g.step(input{slot: -1, studio: studioKeys{open: true, shot: true}, lang: true})
	if g.menu != studioPanel || g.photo.pending || g.vi {
		t.Fatal("opening", g.menu, g.photo.pending, g.vi)
	}
	g.photo.painted = true
	studioKey(g, studioKeys{shot: true})
	if g.photo.pending || g.photo.receiptTicks == 0 {
		t.Fatal("Demo armed a write or failed to explain")
	}
	g.opt.Demo = false
	g.opt.SavePhoto = func(int, int, bool, image.Image) (string, error) {
		t.Fatal("step did disk work before Draw")
		return "", nil
	}
	g.photo.painted = true
	studioKey(g, studioKeys{shot: true})
	if !g.photo.pending {
		t.Fatal("deliberate edge should stage")
	}
	studioKey(g, studioKeys{anchor: true, sky: true, light: true})
	if g.photo.pending || g.photo.view.Anchor != 0 || g.photo.view.Sky != 1 || g.photo.view.Light != 1 {
		t.Fatal("composition should cancel old unpainted request")
	}
	_ = g.step(input{slot: -1, dx: 1, dy: 1, studio: studioKeys{zoomIn: true}})
	studioKey(g, studioKeys{home: true})
	if g.photo.view.Camera != g.photo.view.Entry || g.photo.view.Anchor != -1 {
		t.Fatal("camera reset")
	}
	if g.state.Clock != before.Clock || !reflect.DeepEqual(before, g.state) {
		t.Fatal("sim advanced in studio")
	}
	g.photo.painted = true
	studioKey(g, studioKeys{shot: true})
	g.Layout(840, 600)
	if g.photo.pending || g.photo.painted {
		t.Fatal("stale viewport")
	}
	_ = g.step(input{slot: -1, back: true, studio: studioKeys{shot: true}})
	if g.menu != playing || g.camera != cam || g.photo.pending {
		t.Fatal("exit consumed and gameplay camera restored")
	}
}
func TestStudioPauseEntryAndFreshPointer(t *testing.T) {
	g := testDesktop()
	g.opt.Demo = false
	g.opt.SavePhoto = func(int, int, bool, image.Image) (string, error) {
		t.Fatal("input work must not capture")
		return "", nil
	}
	_ = g.step(input{slot: -1, back: true})
	for range 7 {
		_ = g.step(input{slot: -1, down: true})
	}
	_ = g.step(input{slot: -1, ok: true})
	if g.menu != studioPanel || g.photo.pending {
		t.Fatal("Pause→Studio must never write")
	}
	g.photo.painted = true
	p := g.photoButton(3)
	i := input{slot: -1, mx: p.x + 7, my: p.y + 7, click: true, mouseHold: true}
	_ = g.step(i)
	i.mx += p.w + 12
	i.click = false
	i.mouseHold = false
	i.release = true
	_ = g.step(i)
	if g.photo.pending {
		t.Fatal("cross-target mouse armed photo")
	}
	i.mx = p.x + 7
	i.click = true
	i.mouseHold = true
	i.release = false
	_ = g.step(i)
	i.click = false
	i.mouseHold = false
	i.release = true
	_ = g.step(i)
	if !g.photo.pending {
		t.Fatal("matched press/release didn't stage capture")
	}
	g.studioCancel()
	g.opt.Smoke = true
	g.photo.painted = true
	studioKey(g, studioKeys{shot: true})
	if g.photo.pending {
		t.Fatal("smoke must never call a supplied callback")
	}
}
func TestStudioWeatherSourceReference(t *testing.T) {
	for _, q := range [][2]int{{1, 1}, {2, 2}, {3, 3}, {12, 1}, {24, 4}, {31, 3}} {
		if got := studioSky(q[0], 0); got != q[1] {
			t.Fatal(q, got)
		}
	}
	for i := 1; i <= 4; i++ {
		if studioSky(3, i) != i {
			t.Fatal("override", i)
		}
	}
}

// Native Ebitengine draw and framebuffer readback, with an in-memory-only fake writer.
// No local asset loader, live profile, screenshot directory or file writer is opened.
type studioProof struct {
	g            *Game
	stage        *ebiten.Image
	frame        *image.RGBA
	phase, calls int
	err          error
	actual       image.Rectangle
}

func (p *studioProof) Layout(int, int) (int, int) { return 960, 600 }
func (p *studioProof) Update() error {
	if p.err != nil {
		return p.err
	}
	if p.phase >= 3 {
		return ebiten.Termination
	}
	return nil
}
func (p *studioProof) Draw(screen *ebiten.Image) {
	if p.phase >= 3 || p.err != nil {
		return
	}
	if p.stage == nil {
		p.stage = ebiten.NewImageWithOptions(image.Rect(0, 0, 960, 600), &ebiten.NewImageOptions{Unmanaged: true}) // Ebitengine's real offscreen is not a sprite-atlas region
	}
	g := p.g
	switch p.phase {
	case 0:
		if os.Getenv("COZY_GO_SYNTHETIC_STUDIO_PROOF") == "1280" {
			if e := probeAmbientNative(); e != nil {
				p.err = e
				return
			}
		}
		studioKey(g, studioKeys{open: true, shot: true})
		g.drawStudio(p.stage)
		if p.calls != 0 || !g.photo.painted {
			p.err = fmt.Errorf("opening wrote without consent")
		}
	case 1:
		studioKey(g, studioKeys{shot: true})
		if !g.photo.pending || p.calls != 0 {
			p.err = fmt.Errorf("bad deferred request")
			return
		}
		g.drawStudio(p.stage)
		if !g.photo.presented || p.calls != 0 {
			p.err = fmt.Errorf("must wait for real framebuffer bounds")
			return
		}
	case 2:
		g.photo.receiptTicks = 0
		studioKey(g, studioKeys{overlay: true})
		g.drawStudio(p.stage)
	}
	screen.DrawImage(p.stage, nil)
	p.phase++
}
func (p *studioProof) DrawFinalScreen(screen ebiten.FinalScreen, offscreen *ebiten.Image, geo ebiten.GeoM) {
	ebiten.DefaultDrawFinalScreen(screen, offscreen, geo)
	if p.err != nil || p.phase < 2 {
		return
	}
	b := screen.Bounds()
	if p.phase == 2 {
		p.g.finishStudioPresentation(b, geo) // explicitly synthetic, in-memory writer; test window is unfocused
		p.actual = b
		if p.calls != 1 || p.frame == nil || p.frame.Bounds().Dx() != b.Dx() || p.frame.Bounds().Dy() != b.Dy() {
			p.err = fmt.Errorf("expected one physical %v capture; calls=%d", b, p.calls)
			return
		}
	}
	proof := ebiten.NewImage(b.Dx(), b.Dy())
	defer proof.Deallocate()
	proof.Fill(color.Black)
	drawPresentedFrame(proof, p.stage, geo)
	pix := make([]byte, len(p.frame.Pix))
	proof.ReadPixels(pix)
	if p.phase == 2 {
		different := 0
		left, top := geo.Apply(240, 18)
		right, bot := geo.Apply(700, 66)
		for y := int(top); y < int(bot); y++ {
			for x := int(left); x < int(right); x++ {
				n := (y*b.Dx() + x) * 4
				if !bytes.Equal(pix[n:n+4], p.frame.Pix[n:n+4]) {
					different++
				}
			}
		}
		if different < 3000 {
			p.err = fmt.Errorf("baked-in overlay: only %d differences", different)
		}
	} else if !bytes.Equal(pix, p.frame.Pix) || p.calls != 1 {
		n, mx, my, maxDelta := 0, 0, 0, 0
		for j, v := range pix {
			d := int(v) - int(p.frame.Pix[j])
			if d < 0 {
				d = -d
			}
			if d != 0 {
				n++
				if d > maxDelta {
					maxDelta = d
					mx = (j / 4) % b.Dx()
					my = (j / 4) / b.Dx()
				}
			}
		}
		p.err = fmt.Errorf("clean physical mismatch on %v geo=%v: %d channels, peak %d @ %d,%d (calls=%d)", b, geo, n, maxDelta, mx, my, p.calls)
	}
}
func TestStudioNativeCleanCallback(t *testing.T) {
	const worker = "COZY_GO_SYNTHETIC_STUDIO_PROOF"
	if os.Getenv(worker) == "" {
		for _, s := range []string{"1280", "840"} {
			t.Run(s, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStudioNativeCleanCallback$", "-test.v", "-test.count=1")
				cmd.Env = append(os.Environ(), worker+"="+s)
				out, e := cmd.CombinedOutput()
				if e != nil {
					t.Fatalf("native proof: %v: %s", e, strings.TrimSpace(string(out)))
				}
				t.Log(strings.TrimSpace(string(out)))
			})
		}
		return
	}
	g := testDesktop()
	g.state.Clock = 180
	g.opt.Demo = false
	f, e := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if e != nil {
		t.Fatal(e)
	}
	g.font = f
	p := &studioProof{g: g}
	g.opt.SavePhoto = func(day, area int, composed bool, frame image.Image) (string, error) {
		p.calls++
		if day != g.state.Day || area != 0 || !composed {
			return "", fmt.Errorf("bad metadata")
		}
		p.frame = frame.(*image.RGBA)
		return "synthetic-photo.png", nil
	}
	w, h := 1280, 720
	if os.Getenv(worker) == "840" {
		w, h = 840, 600
	}
	ebiten.SetRunnableOnUnfocused(true)
	ebiten.SetWindowSize(w, h)
	ebiten.SetWindowPosition(-18000, -18000)
	if e := ebiten.RunGameWithOptions(p, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil {
		t.Fatal(e)
	}
	if p.calls != 1 || p.phase != 3 {
		t.Fatal("no 3-frame native proof", p.phase, p.calls)
	}
	t.Logf("logical=960x600 window=%dx%d present=%dx%d clean-only writer=1", w, h, p.actual.Dx(), p.actual.Dy())
}
func TestStudioRejectsStaleOrOversizeFinalSurface(t *testing.T) {
	var geo ebiten.GeoM
	geo.Scale(1.2, 1.2)
	geo.Translate(64, 0)
	if !fitsPhotoPresentation(image.Rect(0, 0, 1280, 720), geo, 960, 600) {
		t.Fatal("1280x720 presentation")
	}
	if fitsPhotoPresentation(image.Rect(0, 0, 1080, 720), geo, 960, 600) || fitsPhotoPresentation(image.Rect(0, 0, 8192, 8192), geo, 960, 600) || validPhotoFrame(1<<26, 1<<26) || validPhotoFrame(0, 600) {
		t.Fatal("stale viewport or oversized allocation")
	}
}
