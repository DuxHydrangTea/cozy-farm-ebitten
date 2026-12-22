package qa_test

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/world"
)

// TestM7NativePenWorld exercises the real Windows EXE/context after the
// forest/farm backdrop cache. Only geometric fixtures made here may be given
// to --capture; never run this route with the user's installed art root.
func TestM7NativePenWorld(t *testing.T) {
	raw := os.Getenv("COZY_CLASSIC_QA_EXE")
	if raw == "" {
		t.Skip("set COZY_CLASSIC_QA_EXE to the freshly built Windows executable")
	}
	exe, e := filepath.Abs(raw)
	if e != nil {
		t.Fatal(e)
	}
	hash := fileHash(t, exe)
	tmp := t.TempDir()
	cwd, config := filepath.Join(tmp, "launch"), filepath.Join(tmp, "config")
	for _, p := range []string{cwd, config} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}

	palette := []color.NRGBA{
		{197, 3, 227, 255}, {143, 8, 237, 255}, {82, 56, 228, 255}, {238, 176, 29, 255},
		{19, 177, 229, 255}, {99, 9, 232, 255}, {49, 207, 90, 255}, {224, 26, 127, 255},
	}
	type sheet struct {
		path string
		w, h int
		crop image.Rectangle
	}
	sheets := []sheet{
		{"Buildings/Buildings/Unique_Buildings/Coop/Coop_Base_Red.png", 240, 128, image.Rect(173, 9, 227, 115)},
		{"Buildings/Buildings/Unique_Buildings/Barn/Barn_Base_Blue.png", 128, 144, image.Rect(13, 14, 115, 131)},
		{"Buildings/Buildings/Unique_Buildings/Shed/Shed_Green_Blue.png", 96, 112, image.Rect(13, 6, 83, 99)},
		{"Animals/Bee/Bee_Hive.png", 16, 16, image.Rect(3, 1, 14, 15)},
		{"Tiles/Water/Water_Tile_1.png", 48, 80, image.Rect(0, 0, 48, 80)},
		{"Tiles/Water/Water_Middle_Anim_1.png", 128, 16, image.Rect(0, 0, 128, 16)},
		{"Tiles/Bridge/Bridge_Wood.png", 144, 64, image.Rect(0, 0, 48, 16)},
		{"Outdoor decoration/Water_Troughs.png", 96, 32, image.Rect(64, 0, 96, 16)},
	}
	makeSheets := func(root string, badRipple bool) {
		t.Helper()
		for n, s := range sheets {
			p := filepath.Join(root, filepath.FromSlash(s.path))
			if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
				t.Fatal(e)
			}
			if n == 5 && badRipple {
				s.w--
			}
			im := image.NewNRGBA(image.Rect(0, 0, s.w, s.h))
			draw.Draw(im, s.crop, image.NewUniform(palette[n]), image.Point{}, draw.Src)
			f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			e = png.Encode(f, im)
			closed := f.Close()
			if e != nil || closed != nil {
				t.Fatal(e, closed)
			}
		}
	}
	empty, complete, partial := filepath.Join(tmp, "empty"), filepath.Join(tmp, "generated-full"), filepath.Join(tmp, "generated-ripple-wrong-size")
	if e := os.Mkdir(empty, 0700); e != nil {
		t.Fatal(e)
	}
	makeSheets(complete, false)
	makeSheets(partial, true)

	run := func(name, assets string) image.Image {
		t.Helper()
		dst := filepath.Join(tmp, name+".png")
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, exe, "--smoke", "--smoke-scene", "pens", "--assets", assets, "--capture", dst)
		c.Dir = cwd
		c.Env = append(os.Environ(), "APPDATA="+config, "LOCALAPPDATA="+config, "HOME="+config)
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%s: %v: %s", name, e, out)
		}
		f, e := os.Open(dst)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		im, e := png.Decode(f)
		if e != nil || im.Bounds().Size() != image.Pt(960, 600) {
			t.Fatalf("%s png %v / %v", name, im, e)
		}
		return im
	}

	no := run("no-art", empty)
	full := run("exact-generated", complete)
	broken := run("bad-ripple", partial)
	duck := world.PenPos(2)
	player := duck.Add(world.Vec{X: 0, Y: 36})
	cam := world.FitCamera(player, player, player, 1.0/60, 960, 600, 960, 600, false, true)
	sample := func(im image.Image, p world.Vec) color.NRGBA {
		s := cam.Screen(p)
		xy := image.Pt(int(s.X), int(s.Y))
		if !xy.In(im.Bounds()) {
			t.Fatal("test marker no longer on screen", p, xy)
		}
		return color.NRGBAModel.Convert(im.At(xy.X, xy.Y)).(color.NRGBA)
	}
	cases := []struct {
		name  string
		where world.Vec
		which int
	}{
		{"coop foot", world.PenPos(1).Add(world.Vec{Y: -17}), 0},
		{"barn foot", world.PenPos(3).Add(world.Vec{Y: -17}), 1},
		{"duck shore rim", duck.Add(world.Vec{X: -55, Y: -28}), 4},
		{"duck animated interior", duck.Add(world.Vec{X: -40, Y: -13}), 5},
		{"duck boardwalk", duck.Add(world.Vec{X: -20, Y: 50}), 6},
		{"hungry cow's trough", world.PenPos(3).Add(world.Vec{X: -68, Y: 20}), 7},
	}
	for _, v := range cases {
		if got := sample(full, v.where); got != palette[v.which] {
			t.Fatalf("%s missing at its real pen position: %v", v.name, got)
		}
		if got := sample(no, v.where); got == palette[v.which] {
			t.Fatalf("%s unconditionally drew synthetic marker", v.name)
		}
		fallback := v.which
		if fallback == 5 {
			fallback = 4
		}
		if got := sample(broken, v.where); got != palette[fallback] {
			t.Fatalf("%s must keep independent art or authored shore fallback: %v", v.name, got)
		}
	}
	if entries, e := os.ReadDir(config); e != nil || len(entries) != 0 {
		t.Fatal("native synthetic captures wrote a Go profile", entries, e)
	}
	if hash != fileHash(t, exe) {
		t.Fatal("binary changed during validation")
	}
	t.Logf("%d source-marked visible pen layers, missing-ripple shore fallback, no profile writes; EXE %s", len(cases), hash)
}
