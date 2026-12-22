package qa_test

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/world"
)

func TestNativeTownAndItemArt(t *testing.T) {
	raw := os.Getenv("COZY_CLASSIC_QA_EXE")
	if raw == "" || runtime.GOOS != "windows" {
		t.Skip("set COZY_CLASSIC_QA_EXE to the Windows candidate")
	}
	exe, err := filepath.Abs(raw)
	if err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	assets := filepath.Join(wd, "synthetic-assets")
	profile := filepath.Join(wd, "never-used-config")
	if err = os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	ink := [4]color.NRGBA{{237, 21, 89, 255}, {247, 27, 210, 255}, {36, 205, 231, 255}, {237, 149, 18, 255}}
	fountain := color.NRGBA{36, 64, 231, 255}
	sign := color.NRGBA{241, 38, 37, 255}
	plan := color.NRGBA{21, 239, 174, 255}
	hud := color.NRGBA{198, 27, 235, 255}
	fill := func(im *image.NRGBA, r image.Rectangle, c color.NRGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				im.SetNRGBA(x, y, c)
			}
		}
	}
	write := func(name string, w, h int, makeContent func(*image.NRGBA)) {
		t.Helper()
		dst := filepath.Join(assets, name)
		if e := os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
			t.Fatal(e)
		}
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		makeContent(im)
		f, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if e = png.Encode(f, im); e != nil {
			f.Close()
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
	write("Buildings/Buildings/Unique_Buildings/Stalls/Market_Stalls.png", 192, 48, func(im *image.NRGBA) {
		for i, c := range ink {
			fill(im, image.Rect(48*i+1, 10, 48*i+47, 48), c)
		}
	})
	write("Outdoor decoration/Signs.png", 96, 528, func(im *image.NRGBA) {
		fill(im, image.Rect(2, 152, 29, 192), sign)
	})
	write("Buildings/House_Decor/Planters.png", 160, 96, func(im *image.NRGBA) {
		for _, y := range []int{12, 44} {
			fill(im, image.Rect(88, y, 121, y+19), plan)
		}
	})
	write("Tiles/Water/Water_Stone_Tile_1.png", 48, 80, func(im *image.NRGBA) {
		fill(im, image.Rect(0, 0, 48, 48), color.NRGBA{62, 137, 72, 255})
		fill(im, image.Rect(20, 19, 29, 30), fountain)
	})
	write("Icons/Outline/Food_Icons_Outline.png", 128, 192, func(im *image.NRGBA) {
		fill(im, image.Rect(16, 48, 32, 64), hud) // Only Wheat seed, displayed in starting hotbar slot 2.
	})
	render := func(label, scene string, generated bool) image.Image {
		t.Helper()
		out := filepath.Join(wd, label+".png")
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		args := []string{"--smoke", "--smoke-scene", scene, "--width", "1280", "--height", "720", "--capture", out}
		if generated {
			args = append(args, "--assets", assets)
		}
		c := exec.CommandContext(ctx, exe, args...)
		c.Dir = wd
		c.Env = append(os.Environ(), "APPDATA="+profile, "LOCALAPPDATA="+profile, "HOME="+profile)
		b, e := c.CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %v %s", args, e, b)
		}
		f, e := os.Open(out)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		im, e := png.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		return im
	}
	active := render("town-generated", "town-art", true)
	gone := render("town-empty", "town-art", false)
	count := func(im image.Image, r image.Rectangle, want color.NRGBA) int {
		r = r.Intersect(im.Bounds())
		n := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA) == want {
					n++
				}
			}
		}
		return n
	}
	bounds := active.Bounds()
	if bounds != gone.Bounds() {
		t.Fatal("logical size changed")
	}
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	center := world.FountainPos
	camera := world.FitCamera(center, center, center, 1.0/60, w, h, w, h, true, true)
	around := func(pos world.Vec, r int) image.Rectangle {
		p := camera.Screen(pos)
		x, y := int(p.X), int(p.Y)
		return image.Rect(x-r, y-r, x+r, y+r)
	}
	variants := []int{1, 3, 2, 0, 1}
	for i, p := range world.Stalls {
		reg := around(p.Add(world.Vec{Y: -30}), 19)
		m := ink[variants[i]]
		if got := count(active, reg, m); got < 110 {
			t.Fatalf("Stall %d variant %d: only %d expected marker pixels near source foot %v", i, variants[i], got, p)
		}
		for j, c := range ink {
			if j != variants[i] && count(active, reg, c) > 0 {
				t.Fatalf("wrong variant %d for stall %d", j, i)
			}
		}
		if count(gone, reg, m) != 0 {
			t.Fatal("missing art fallback leaked marker")
		}
	}
	for _, q := range []struct {
		name string
		r    image.Rectangle
		c    color.NRGBA
		n    int
	}{
		{"fountain", around(world.FountainPos, 14), fountain, 14},
		{"bulletin", around(world.FestivalPos.Add(world.Vec{Y: -20}), 17), sign, 24},
		{"left planter", around(world.Vec{X: 742, Y: 413}, 12), plan, 20},
		{"right planter", around(world.Vec{X: 876, Y: 413}, 12), plan, 20},
		{"Wheat seed HUD", image.Rect(bounds.Dx()/2-200, bounds.Dy()-64, bounds.Dx()/2-130, bounds.Dy()-12), hud, 90},
	} {
		if a, b := count(active, q.r, q.c), count(gone, q.r, q.c); a < q.n || b != 0 {
			t.Fatalf("%s: synthetic=%d no-art=%d region=%v", q.name, a, b, q.r)
		}
	}
	// Adjacent to the basin's marker, keyed pixels expose identical background.
	if r := around(world.FountainPos.Add(world.Vec{X: -18, Y: 10}), 5); count(active, r, color.NRGBA{62, 137, 72, 255}) != 0 {
		t.Fatal("fountain chroma leaked")
	}
	hc := render("town-hc-generated", "town-art-hc", true)
	empty := render("town-hc-empty", "town-art-hc", false)
	if hc.Bounds() != empty.Bounds() {
		t.Fatal("contrast size changed")
	}
	for y := hc.Bounds().Min.Y; y < hc.Bounds().Max.Y; y++ {
		for x := hc.Bounds().Min.X; x < hc.Bounds().Max.X; x++ {
			if hc.At(x, y) != empty.At(x, y) {
				t.Fatalf("contrast fallback differs from no-art at %d,%d", x, y)
			}
		}
	}
	if got, e := os.ReadDir(profile); e != nil || len(got) != 0 {
		t.Fatalf("Demo renderer used profile storage: %v %v", got, e)
	}
}
