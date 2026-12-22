package qa_test

import (
	"context"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Geometric swatches authored here; never read or export commercially licensed source art.
// The real window/GPU must choose and compose the correct seasons, *and* the right
// atlas neighbor in each exposed world location, as well as real accessible fallback.
func TestM11NativeSeasonalGround(t *testing.T) {
	raw := os.Getenv("COZY_CLASSIC_QA_EXE")
	if raw == "" || os.Getenv("COZY_GO_QA_GROUND") != "1" {
		t.Skip("requires actual native candidate and COZY_GO_QA_GROUND=1")
	}
	exe, e := filepath.Abs(raw)
	if e != nil {
		t.Fatal(e)
	}
	sum := fileHash(t, exe)
	dir := t.TempDir()
	if os.Getenv("COZY_GO_QA_KEEP") == "1" {
		dir, e = os.MkdirTemp("", "cozy-go-ground-kept-")
		if e != nil {
			t.Fatal(e)
		}
	}
	art, cwd, config, empty := filepath.Join(dir, "our-test-swatches"), filepath.Join(dir, "cwd"), filepath.Join(dir, "config"), filepath.Join(dir, "empty")
	for _, p := range []string{art, cwd, config, empty} {
		if e = os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	swatch := func(s, r int) color.NRGBA {
		return color.NRGBA{uint8(109 + 44*s), uint8(3 + 22*r), uint8(249 - 11*r), 255}
	}
	path := color.NRGBA{186, 83, 37, 255}
	grass := func(s int) color.NRGBA { return color.NRGBA{42, uint8(111 + 14*s), 54, 255} }
	saveAt := func(rel string, im *image.NRGBA) {
		p := filepath.Join(art, filepath.FromSlash(rel))
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, im)
		c := f.Close()
		if e != nil || c != nil {
			t.Fatal(e, c)
		}
	}
	save := func(name string, im *image.NRGBA) { saveAt("Tiles/Grass/"+name, im) }
	fill := func(im *image.NRGBA, r image.Rectangle, c color.NRGBA) {
		draw.Draw(im, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	solid := func(w, h int, c color.NRGBA) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		fill(im, im.Bounds(), c)
		return im
	}
	save("Path_Middle.png", solid(16, 16, path))
	for s := 0; s < 4; s++ {
		gr := grass(s)
		save(fmt.Sprintf("Grass_%d_Middle.png", s+1), solid(16, 16, gr))
		atlas := solid(256, 160, gr)
		// Full-size N/S/W/E and the two separate upper inward corners.
		for r, pt := range []image.Point{{16, 80}, {16, 112}, {0, 96}, {32, 96}, {16, 144}, {0, 144}} {
			fill(atlas, image.Rectangle{Min: pt, Max: pt.Add(image.Pt(16, 16))}, swatch(s, r))
		}
		fill(atlas, image.Rect(16, 96, 32, 112), path)
		for _, pt := range []image.Point{{24, 95}, {24, 112}, {0, 128}, {31, 144}} {
			atlas.SetNRGBA(pt.X, pt.Y, path)
		}
		// Three small, different tuft signatures with transparent-seasonal-background extraction.
		for v := 0; v < 3; v++ {
			x := (5+v)*16 + 4
			fill(atlas, image.Rect(x, 148, x+3+v, 151), swatch(s, 6+v))
		}
		save(fmt.Sprintf("Grass_Tiles_%d.png", s+1), atlas)
	}
	// Independent generated blade and flower pose markers. An unused source frame
	// is bright red; it should never leak from a sliced strip onto the floor.
	blade := func(k int) color.NRGBA { return color.NRGBA{uint8(11 + 11*k), uint8(239 - 9*k), uint8(158 + 9*k), 255} }
	unused := color.NRGBA{251, 3, 17, 255}
	for k, n := range []string{"Grass_1_Anim.png", "Grass_2_Anim.png", "Grass_3_Anim.png", "Flower_Grass_1_Anim.png", "Flower_Grass_4_Anim.png", "Flower_Grass_9_Anim.png"} {
		strip := image.NewNRGBA(image.Rect(0, 0, 128, 16))
		for pose := 0; pose < 8; pose++ {
			m := unused
			if pose == 0 || pose == 2 || pose == 5 {
				m = blade(k)
			}
			x := pose*16 + 5
			fill(strip, image.Rect(x, 5, x+3, 10), m)
		}
		saveAt("Outdoor decoration/Outdoor_Decor_Animations/Grass_Animations/"+n, strip)
	}
	render := func(label, scene, assets string) image.Image {
		t.Helper()
		dst := filepath.Join(dir, label+".png")
		cx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
		defer cancel()
		c := exec.CommandContext(cx, exe, "--smoke", "--smoke-scene", scene, "--assets", assets, "--capture", dst)
		c.Dir = cwd
		c.Env = append(os.Environ(), "APPDATA="+config, "LOCALAPPDATA="+config, "HOME="+config)
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%s: %v %s", scene, e, b)
		}
		in, e := os.Open(dst)
		if e != nil {
			t.Fatal(e)
		}
		defer in.Close()
		im, e := png.Decode(in)
		if e != nil {
			t.Fatal(e)
		}
		if im.Bounds() != image.Rect(0, 0, 960, 600) {
			t.Fatal(scene, im.Bounds())
		}
		return im
	}
	pt := w.BedPos.Add(w.Vec{X: 65, Y: 35})
	cam := w.FitCamera(pt, pt, pt, 0, 960, 600, 960, 600, false, true)
	px := func(x, y int) image.Point {
		p := cam.Screen(w.Vec{X: float64(x), Y: float64(y)})
		return image.Pt(int(p.X), int(p.Y))
	}
	at := func(im image.Image, x, y int) color.NRGBA { return color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA) }
	count := func(im image.Image, r image.Rectangle, want color.NRGBA) int {
		n := 0
		q := r.Intersect(im.Bounds())
		for y := q.Min.Y; y < q.Max.Y; y++ {
			for x := q.Min.X; x < q.Max.X; x++ {
				if at(im, x, y) == want {
					n++
				}
			}
		}
		return n
	}
	whole := image.Rect(15, 95, 945, 475)
	lawn := image.Rectangle{Min: px(324, 225), Max: px(400, 301)}
	// Fixed samples from the visible East-West Farmhouse route, its spur, and
	// both concave quadrants at the actual T junction. The visual shoulder reserves
	// the outer eight source pixels outside the walk footprint, independently of physics.
	// At 960x600 this scene renders at 2x world scale.
	probes := []struct {
		name string
		p    image.Point
	}{{"north", px(372, 353)}, {"south", px(372, 414)}, {"west", px(209, 335)}, {"east", px(302, 335)}, {"inward-west", px(211, 355)}, {"inward-east", px(300, 355)}}
	names := []string{"spring", "summer", "autumn", "winter"}
	for s, name := range names {
		im := render("calibration-"+name, "terrain-"+name, art)
		for k, h := range probes {
			roi := image.Rectangle{Min: h.p.Sub(image.Pt(2, 2)), Max: h.p.Add(image.Pt(3, 3))}
			if n := count(im, roi, swatch(s, k)); n < 10 {
				t.Fatalf("%s %s marker absent at %v: %v, count=%d", name, h.name, h.p, at(im, h.p.X, h.p.Y), n)
			}
		}
		p := px(372, 392)
		if at(im, p.X, p.Y) != path {
			t.Fatal(name, "road core wrong", p, at(im, p.X, p.Y))
		}
		grassPixels := count(im, lawn, grass(s))
		tufts := 0
		for v := 0; v < 3; v++ {
			if n := count(im, whole, swatch(s, 6+v)); n < 12 {
				t.Fatal(name, "missing meadow variant", v, n)
			}
			tufts += count(im, lawn, swatch(s, 6+v))
		}
		blooms := 0
		for variant := 0; variant < 6; variant++ {
			n := count(im, whole, blade(variant))
			if variant < 3 && n < 12 {
				t.Fatal(name, "missing distinct blade strip", variant, n)
			}
			if variant >= 3 {
				blooms += n
			}
			tufts += count(im, lawn, blade(variant))
		}
		if (s < 2 && blooms < 12) || (s >= 2 && blooms != 0) || count(im, whole, unused) != 0 {
			t.Fatal(name, "wrong flower season or unused pose draw", blooms)
		}
		t.Logf("%s actual allowed floral pixels: %d", name, blooms)
		if grassPixels < 100 || tufts < 12 || tufts*3 > grassPixels {
			t.Fatal(name, "lawn not unobtrusively detailed", grassPixels, tufts)
		}
		for other := 0; other < 4; other++ {
			if s != other && count(im, whole, swatch(other, 0)) != 0 {
				t.Fatal(name, "wrong season atlas visible", other)
			}
		}
		t.Logf("%s: four shoulders, two inside corners, path core, three meadow accents; bounded lawn turf/tuft pixels %d/%d", name, grassPixels, tufts)
	}
	blank := render("normal-no-assets", "terrain-spring", empty)
	hc := render("high-contrast-calibration", "terrain-hc", art)
	hcBlank := render("high-contrast-no-assets", "terrain-hc", empty)
	for s := 0; s < 4; s++ {
		for r := 0; r < 9; r++ {
			if count(blank, whole, swatch(s, r)) != 0 {
				t.Fatal("fallback leaked atlas", s, r)
			}
		}
	}
	for variant := 0; variant < 6; variant++ {
		if count(blank, whole, blade(variant)) != 0 || count(hc, whole, blade(variant)) != 0 {
			t.Fatal("no-art/HC leaked plant strip", variant)
		}
	}
	n := 0
	for y := 0; y < 600; y++ {
		for x := 0; x < 960; x++ {
			if at(hc, x, y) != at(hcBlank, x, y) {
				t.Fatalf("HC should omit this optional art, difference at %d,%d", x, y)
			}
			if at(hcBlank, x, y) != at(blank, x, y) {
				n++
			}
		}
	}
	if n < 100 {
		t.Fatal("HC mode did not differ from ordinary no-art", n)
	}
	for _, p := range []string{cwd, config} {
		ents, e := os.ReadDir(p)
		if e != nil || len(ents) != 0 {
			t.Fatal("smoke modified profile", p, e, len(ents))
		}
	}
	if fileHash(t, exe) != sum {
		t.Fatal("candidate changed during QA")
	}
	t.Logf("actual native SHA %s; four normal seasons plus separate normal/HC absent-art controls; %d accessibility-changed pixels; %s", sum, n, dir)
}
