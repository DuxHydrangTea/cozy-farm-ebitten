package desktop

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

// Opt-in proof: script plays the unmodified control/impact path and samples the
// native scene, with no invented frames or live save. Raw crop is 480x270@30.
func TestRecordWoodHarvest(t *testing.T) {
	dir := os.Getenv("COZY_WOOD_FILM_DIR")
	if dir == "" {
		t.Skip("opt-in native film")
	}
	temp, _ := filepath.EvalSymlinks(os.TempDir())
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(temp, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatal("expected isolated temp directory")
	}
	f, err := os.OpenFile(filepath.Join(dir, "wood.rgba"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	font, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	s := r.New()
	g := &riverGame{s: s, ui: &Game{font: font, riverMetrics: &riverTextMetrics{}}, dir: r.At(0, 1), moving: -1, kind: r.Fence, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(filepath.Join("..", "..", "assets")); err != nil {
		t.Fatal(err)
	}
	q, err := g.prepareWoodWalk()
	if err != nil {
		t.Fatal(err)
	}
	film := &riverWoodFilm{g: g, at: q, out: f, frame: e.NewImage(1280, 720), pix: make([]byte, 480*270*4)}
	e.SetWindowSize(640, 360)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(film); err != nil {
		t.Fatal(err)
	}
	if film.err != nil || film.tick != 570 || s.Wood != 15 {
		t.Fatalf("wood replay tick=%d wood=%d error=%v", film.tick, s.Wood, film.err)
	}
	t.Log("570 world ticks; 285 actual native frames; big hit 1/2/3; 2 loose; wallet 12 -> 14 at feet; young hit 1; 1 loose; wallet 14 -> 15")
}

type riverWoodFilm struct {
	g     *riverGame
	at    r.Cell
	out   io.Writer
	frame *e.Image
	pix   []byte
	tick  int
	err   error
}

func (f *riverWoodFilm) Layout(w, h int) (int, int) { return 1280, 720 }
func (f *riverWoodFilm) Update() error {
	if f.err != nil || f.tick >= 570 {
		return e.Termination
	}
	return nil
}
func (f *riverWoodFilm) Draw(dst *e.Image) {
	if f.err != nil || f.tick >= 570 {
		return
	}
	for range 2 {
		if f.err = f.g.woodWalkTick(f.tick, f.at); f.err != nil {
			return
		}
		f.tick++
	}
	f.frame.Clear()
	f.g.Draw(f.frame)
	dst.DrawImage(f.frame, nil)
	c := f.g.cameraPixels()
	v := f.at.Center()
	x, y := int(v.X)*2-c.x+36, int(v.Y)*2-c.y-25
	region := image.Rect(x-240, y-135, x+240, y+135)
	if !region.In(f.frame.Bounds()) {
		f.err = fmt.Errorf("wood crop outside frame: %v", region)
		return
	}
	f.frame.SubImage(region).(*e.Image).ReadPixels(f.pix)
	_, f.err = f.out.Write(f.pix)
}
