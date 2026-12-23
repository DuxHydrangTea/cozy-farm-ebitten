package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Native film, 12 seconds at real simulation speed, six seconds in each zone.
// A/B use one state, input, weather, camera, native artist animation and foot brush.
func TestRecordRiverWindComparison(t *testing.T) {
	out := os.Getenv("COZY_WIND_REPLAY_DIR")
	if out == "" {
		t.Skip("opt-in native wind recording")
	}
	root, _ := filepath.EvalSymlinks(os.TempDir())
	out, err := filepath.EvalSymlinks(out)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, out)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("expected disposable dir below TEMP")
	}
	fp, err := os.OpenFile(filepath.Join(out, "wind-pair.rgba"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer fp.Close()
	face, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: r.New(), ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, dir: r.At(0, 1), moving: -1, kind: r.Fence, tool: r.Sow, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = g.s.VisitorRoute()
	if err = g.loadRiver(filepath.Join("..", "..", "assets")); err != nil {
		t.Fatal(err)
	}
	if err = g.windView(false); err != nil {
		t.Fatal(err)
	}
	q := &windFilm{g: g, fp: fp, off: e.NewImage(1280, 720), on: e.NewImage(1280, 720)}
	e.SetWindowSize(640, 360)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
	t.Logf("native 360 side-by-side frames; local difference frames stationary/moving by zone %v, visibly falling leaves %v, peak changed screen pixels %v", q.changed, q.leafFrames, q.peak)
	for z := range 2 {
		if q.changed[z][0] == 0 || q.changed[z][1] == 0 || q.leafFrames[z] == 0 {
			t.Fatal("missing native proof for zone", z)
		}
	}
	if q.i != 720 {
		t.Fatal(q.i)
	}
}

type windFilm struct {
	g                *riverGame
	fp               io.Writer
	off, on          *e.Image
	i                int
	err              error
	changed          [2][2]int
	leafFrames, peak [2]int
}

func (q *windFilm) Layout(int, int) (int, int) { return 1280, 720 }
func (q *windFilm) Update() error {
	if q.i >= 720 || q.err != nil {
		return e.Termination
	}
	return nil
}
func (q *windFilm) Draw(dst *e.Image) {
	if q.i >= 720 || q.err != nil {
		return
	}
	if q.i == 0 {
		if err := q.g.checkWindRoots(); err != nil {
			q.err = err
			return
		}
	}
	z := q.i / 360
	g := q.g
	if q.i == 360 {
		if q.err = g.windView(true); q.err != nil {
			return
		}
	}
	for range 2 {
		if q.err = g.windWalkTick(q.i%360, z == 1); q.err != nil {
			return
		}
		q.i++
	}
	q.off.Clear()
	q.on.Clear()
	g.wind.mute = true
	g.Draw(q.off)
	g.wind.mute = false
	g.Draw(q.on)
	if q.i == 2 {
		a, b := e.NewImage(1280, 720), e.NewImage(1280, 720)
		g.debugCollision = true
		g.wind.mute = true
		g.Draw(a)
		g.wind.mute = false
		g.Draw(b)
		g.debugCollision = false
		q.err = assertWindOverlayGeometry(q.off, q.on, a, b)
		a.Deallocate()
		b.Deallocate()
		if q.err != nil {
			return
		}
	}
	dst.DrawImage(q.on, nil)
	const w, h = 384, 240
	cam := g.cameraPixels()
	cx, cy := cam.px-cam.x, cam.py-cam.y
	x, y := min(1280-w, max(0, cx-w/2)), min(720-h, max(0, cy-h+45))
	rect := image.Rect(x, y, x+w, y+h)
	a, b := make([]byte, w*h*4), make([]byte, w*h*4)
	q.off.SubImage(rect).(*e.Image).ReadPixels(a)
	q.on.SubImage(rect).(*e.Image).ReadPixels(b)
	pair := make([]byte, 2*len(a))
	for j := 0; j < h; j++ {
		k := j * w * 4
		copy(pair[k*2:], a[k:k+w*4])
		copy(pair[k*2+w*4:], b[k:k+w*4])
	}
	diff := 0
	for j := 0; j < len(a); j += 4 {
		if a[j] != b[j] || a[j+1] != b[j+1] || a[j+2] != b[j+2] {
			diff++
		}
	}
	m := 0
	if g.walk {
		m = 1
	}
	if diff > 0 {
		q.changed[z][m]++
	}
	q.peak[z] = max(q.peak[z], diff)
	for _, v := range g.wind.leaves[:g.wind.n] {
		p := image.Pt(int(v.x*2)-cam.x, int(v.y*2)-cam.y)
		if v.alpha > .4 && p.In(rect) {
			q.leafFrames[z]++
			break
		}
	}
	n, err := q.fp.Write(pair)
	if err != nil {
		q.err = err
	} else if n != len(pair) {
		q.err = fmt.Errorf("short native frame")
	}
}
