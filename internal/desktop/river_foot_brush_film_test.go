package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/world/river"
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

// Optional, explicit native recording test. The test owns its disposable farm
// and creates one new raw RGBA file (never replaces one or opens a save).
func TestRecordFootBrushComparison(t *testing.T) {
	dir := os.Getenv("COZY_BRUSH_REPLAY_DIR")
	if dir == "" {
		t.Skip("opt-in native QA")
	}
	temp, _ := filepath.EvalSymlinks(os.TempDir())
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(temp, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatal("expected separate temp directory")
	}
	f, err := os.OpenFile(filepath.Join(dir, "brush-pair.rgba"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	font, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	s := river.New()
	g := &riverGame{s: s, ui: &Game{font: font, riverMetrics: &riverTextMetrics{}}, dir: river.At(0, 1), moving: -1, kind: river.Fence, tool: river.Sow, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(filepath.Join("..", "..", "assets")); err != nil {
		t.Fatal(err)
	}
	if err = g.prepareFootWalk(false); err != nil {
		t.Fatal(err)
	}
	q := &brushFilm{g: g, out: f, original: g.s.Player.X, off: e.NewImage(1280, 720), on: e.NewImage(1280, 720)}
	e.SetWindowSize(640, 360)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
	t.Logf("300 pairs at 30fps; changing frames for grass/flowers/crops: %v; last resting frames different: %d; peak changed pixels %d", q.classes, q.rest, q.peak)
	if q.i != 600 || q.classes[0] == 0 || q.classes[1] == 0 || q.classes[2] == 0 || q.rest != 0 || q.peak == 0 {
		t.Fatal("missing contact evidence")
	}
}

type brushFilm struct {
	g          *riverGame
	out        io.Writer
	off, on    *e.Image
	i          int
	err        error
	original   float64
	classes    [3]int
	rest, peak int
}

func (q *brushFilm) Layout(w, h int) (int, int) { return 1280, 720 }
func (q *brushFilm) Update() error {
	if q.err != nil || q.i >= 600 {
		return e.Termination
	}
	return nil
}
func (q *brushFilm) Draw(screen *e.Image) {
	if q.i >= 600 || q.err != nil {
		return
	}
	g := q.g
	for range 2 {
		if err := g.footWalkTick(q.i); err != nil {
			q.err = err
			return
		}
		q.i++
	}
	q.off.Clear()
	q.on.Clear()
	g.footBrush.quiet = true
	g.Draw(q.off)
	g.footBrush.quiet = false
	g.Draw(q.on)
	screen.DrawImage(q.on, nil)
	const w, h = 192, 108
	cam := g.cameraPixels()
	cx, cy := cam.px-cam.x, cam.py-cam.y
	rect := image.Rect(cx-w/2, cy-h/2-14, cx+w/2, cy+h/2-14)
	if !rect.In(q.on.Bounds()) {
		q.err = fmt.Errorf("unexpected camera bounds: %v", rect)
		return
	}
	a, b := make([]byte, w*h*4), make([]byte, w*h*4)
	q.off.SubImage(rect).(*e.Image).ReadPixels(a)
	q.on.SubImage(rect).(*e.Image).ReadPixels(b)
	different := 0
	pair := make([]byte, 2*len(a))
	for y := 0; y < h; y++ {
		k := y * w * 4
		copy(pair[2*k:], a[k:k+w*4])
		copy(pair[2*k+w*4:], b[k:k+w*4])
	}
	for j := 0; j < len(a); j += 4 {
		if a[j] != b[j] || a[j+1] != b[j+1] || a[j+2] != b[j+2] {
			different++
		}
	}
	if _, err := q.out.Write(pair); err != nil {
		q.err = err
		return
	}
	if different > 0 {
		col := (g.s.Player.X-q.original)/16 - 1
		switch {
		case col < 4.5:
			q.classes[0]++
		case col < 7.75:
			q.classes[1]++
		default:
			q.classes[2]++
		}
		if q.i > 585 {
			q.rest++
		}
		q.peak = max(q.peak, different)
	}
}
