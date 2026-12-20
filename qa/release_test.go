package qa_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestReleaseBinary(t *testing.T) {
	raw := os.Getenv("COZY_GO_QA_EXE")
	if raw == "" {
		t.Skip("set COZY_GO_QA_EXE to the built Windows executable")
	}
	exe, e := filepath.Abs(raw)
	if e != nil {
		t.Fatal(e)
	}
	before := fileHash(t, exe)
	scratch := t.TempDir()
	if os.Getenv("COZY_GO_QA_KEEP") == "1" {
		scratch, e = os.MkdirTemp("", "cozy-go-qa-kept-")
		if e != nil {
			t.Fatal(e)
		}
	}
	t.Logf("EXE sha256=%s; scratch=%s", before, scratch)
	cwd := filepath.Join(scratch, "launch")
	appdata := filepath.Join(scratch, "config")
	root := filepath.Join(scratch, "go-profile")
	for _, d := range []string{cwd, appdata, root} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(success bool, must string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, exe, args...)
		c.Dir = cwd
		c.Env = append(os.Environ(), "APPDATA="+appdata, "LOCALAPPDATA="+appdata, "HOME="+appdata)
		b, e := c.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("%v timed out: %s", args, b)
		}
		if (e == nil) != success || !strings.Contains(string(b), must) {
			t.Fatalf("%q success=%v err=%v / output missing %q: %s", args, success, e, must, b)
		}
		return string(b)
	}
	run(true, "Go / Ebitengine", "--version")
	run(true, "", "--self-test")
	run(false, "", "--play", "--demo")
	run(false, "", "--lang", "xyz")
	run(false, "", "--smoke", "--capture", filepath.Join(scratch, "no_parent", "no.png"))
	names := []string{"synthetic-odin-v6.json", "synthetic-odin-v7.json"}
	for _, name := range names {
		input, e := filepath.Abs(filepath.Join("testdata", name))
		if e != nil {
			t.Fatal(e)
		}
		has := fileHash(t, input)
		run(true, "day=2 level=0 coins=37", "--check-save", input)
		if got := fileHash(t, input); got != has {
			t.Fatal("read-only validation changed synthetic input")
		}
	}
	bad := filepath.Join(scratch, "unsupported.json")
	if e := os.WriteFile(bad, []byte(`{"version":999,"farm":{}}`), 0600); e != nil {
		t.Fatal(e)
	}
	run(false, "", "--check-save", bad)
	src, e := filepath.Abs(filepath.Join("testdata", names[1]))
	if e != nil {
		t.Fatal(e)
	}
	run(true, "", "--import-save", src, "--data-root", root)
	files := map[string]string{}
	e = filepath.Walk(root, func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if !i.IsDir() {
			files[p] = fileHash(t, p)
		}
		return nil
	})
	if e != nil || len(files) == 0 {
		t.Fatalf("missing profile file: %v", e)
	}
	run(false, "", "--import-save", src, "--data-root", root)
	for p, sum := range files {
		if fileHash(t, p) != sum {
			t.Fatalf("re-import modified existing profile %s", p)
		}
	}
	if got, e := os.ReadDir(cwd); e != nil || len(got) != 0 {
		t.Fatalf("fixture writes to initial launch CWD: %v %v", got, e)
	}
	if got, e := os.ReadDir(appdata); e != nil || len(got) != 0 {
		t.Fatalf("fixture wrote to default user config despite private --data-root: %v %v", got, e)
	}
	frames := map[string]image.Image{}
	hashes := map[string]string{}
	for _, lang := range []string{"en", "vi"} {
		dest := filepath.Join(scratch, "game-"+lang+".png")
		run(true, "", "--smoke", "--lang", lang, "--capture", dest)
		data, e := os.ReadFile(dest)
		if e != nil {
			t.Fatal(e)
		}
		im, e := png.Decode(bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		sizes := im.Bounds().Size()
		if sizes.X < 800 || sizes.Y < 450 {
			t.Fatalf("implausible dimensions %v", sizes)
		}
		opaque := 0
		colors := map[uint32]bool{}
		for y := 12; y < sizes.Y; y += 13 {
			for x := 12; x < sizes.X; x += 13 {
				r, g, b, a := im.At(x, y).RGBA()
				if a > 0 {
					opaque++
				}
				colors[(r>>8)<<16|(g>>8)<<8|(b>>8)] = true
			}
		}
		if opaque < 100 || len(colors) < 10 {
			t.Fatalf("blank/sparse frame: %d colors, %d opaque samples", len(colors), opaque)
		}
		frames[lang] = im
		hashes[lang] = fileHash(t, dest)
		t.Logf("%s render %dx%d %d sampled colors", lang, sizes.X, sizes.Y, len(colors))
		run(false, "already exists", "--smoke", "--lang", lang, "--capture", dest)
		if fileHash(t, dest) != hashes[lang] {
			t.Fatal("pre-existing capture truncated")
		}
	}
	if frames["en"].Bounds() != frames["vi"].Bounds() || hashes["en"] == hashes["vi"] {
		t.Fatal("expected distinct localized captures at same size")
	}
	// Compare actual pixels, not merely PNG metadata or incidental compression differences.
	b := frames["en"].Bounds()
	different := 0
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			a := frames["en"].At(x, y)
			v := frames["vi"].At(x, y)
			ar, ag, ab, aa := a.RGBA()
			vr, vg, vb, va := v.RGBA()
			if ar != vr || ag != vg || ab != vb || aa != va {
				different++
			}
		}
	}
	if different < 100 {
		t.Fatalf("only %d differing pixels between EN and VI", different)
	}
	t.Logf("EN/VI distinct pixels=%d", different)
	if os.Getenv("COZY_GO_QA_ART") == "1" {
		runSyntheticArt(t, scratch, frames["en"], run)
	}
	town, care := os.Getenv("COZY_GO_QA_TOWN") == "1", os.Getenv("COZY_GO_QA_CARE") == "1"
	m4 := os.Getenv("COZY_GO_QA_WORKSHOP") == "1"
	m5 := os.Getenv("COZY_GO_QA_PLANNER") == "1"
	if m5 {
		runSyntheticLivestock(t, scratch, run)
	}
	m6 := os.Getenv("COZY_GO_QA_HEALTH") == "1"
	if m6 {
		runSyntheticTerrain(t, scratch, run)
	}
	m7 := os.Getenv("COZY_GO_QA_MAP") == "1"
	if town || care || m4 || m5 || m6 || m7 {
		run(false, "unknown smoke scene", "--smoke", "--smoke-scene", "nowhere")
		run(false, "provide both", "--smoke", "--width", "1280")
		run(false, "require --smoke", "--demo", "--smoke-scene", "seeds")
		type sizeCase struct {
			scene, w, h string
			wantW       int
		}
		var samples []sizeCase
		if town {
			samples = append(samples, sizeCase{"seeds", "960", "600", 960}, sizeCase{"market", "1280", "720", 1067}, sizeCase{"mira", "840", "600", 840})
		}
		if care {
			samples = append(samples, sizeCase{"chest", "840", "600", 840}, sizeCase{"pen", "1280", "720", 1067}, sizeCase{"quest", "960", "600", 960})
		}
		if m4 {
			samples = append(samples, sizeCase{"pair", "840", "600", 840}, sizeCase{"courier", "1280", "720", 1067}, sizeCase{"herd", "960", "600", 960}, sizeCase{"crops", "960", "600", 960})
		}
		if m5 {
			samples = append(samples, sizeCase{"inventory", "960", "600", 960}, sizeCase{"bag", "840", "600", 840}, sizeCase{"calendar", "1280", "720", 1067}, sizeCase{"draft", "840", "600", 840}, sizeCase{"prep", "960", "600", 960}, sizeCase{"pickup", "840", "600", 840})
		}
		if m6 {
			samples = append(samples, sizeCase{"prefs", "840", "600", 840}, sizeCase{"contrast", "960", "600", 960}, sizeCase{"health", "960", "600", 960}, sizeCase{"health-review", "840", "600", 840}, sizeCase{"rehome", "840", "600", 840}, sizeCase{"terrain", "960", "600", 960})
		}
		if m7 {
			samples = append(samples, sizeCase{"map", "840", "600", 840}, sizeCase{"chores", "1280", "720", 1067}, sizeCase{"choreflag", "960", "600", 960}, sizeCase{"walk-route", "960", "600", 960}, sizeCase{"town-art", "960", "600", 960}, sizeCase{"town-art-hc", "960", "600", 960}, sizeCase{"pens", "960", "600", 960}, sizeCase{"trees", "960", "600", 960})
		}
		unarmedSteps := map[string]image.Image{}
		for _, q := range samples {
			var first image.Image
			for _, lang := range []string{"en", "vi"} {
				p := filepath.Join(scratch, q.scene+"-"+lang+".png")
				run(true, "", "--smoke", "--smoke-scene", q.scene, "--width", q.w, "--height", q.h, "--lang", lang, "--capture", p)
				f, e := os.Open(p)
				if e != nil {
					t.Fatal(e)
				}
				im, e := png.Decode(f)
				f.Close()
				if e != nil {
					t.Fatal(e)
				}
				if s := im.Bounds().Size(); s.X != q.wantW || s.Y != 600 {
					t.Fatalf("%s/%s invalid logical viewport %v (%dx600 expected)", q.scene, lang, s, q.wantW)
				}
				if q.scene == "choreflag" || q.scene == "walk-route" {
					// Check the actual world overlay, not camera movement or changed HUD.
					match := 0
					area := image.Rect(460, 0, 650, 63)
					rr, gg, bb := uint32(255), uint32(250), uint32(230)
					need := 300
					if q.scene == "walk-route" {
						area = image.Rect(0, 76, 440, 280)
						rr, gg, bb = 249, 204, 92
						need = 120
					}
					for yy := area.Min.Y; yy < area.Max.Y; yy++ {
						for xx := area.Min.X; xx < area.Max.X; xx++ {
							r, g, b, a := im.At(xx, yy).RGBA()
							if r>>8 == rr && g>>8 == gg && b>>8 == bb && a>>8 == 255 {
								match++
							}
						}
					}
					if match < need {
						t.Fatalf("%s %s expected painted overlay, only %d matching pixels", q.scene, lang, match)
					}
					t.Logf("%s %s actual authored guide overlay pixels=%d", q.scene, lang, match)
				}
				if q.scene == "prep" {
					unarmedSteps[lang] = im
				}
				if q.scene == "pickup" {
					// The initial 840px Layout once cleared the staged ticket, hiding review.
					// Compare the centered panel at both logical widths, never the outer HUD.
					regular := unarmedSteps[lang]
					if regular == nil {
						t.Fatal("missing Prep baseline")
					}
					dx := regular.Bounds().Dx() / 2
					dx2 := im.Bounds().Dx() / 2
					changed := 0
					for y := 158; y < 503; y++ {
						for x := -330; x < 330; x++ {
							ar, ag, ab, aa := regular.At(dx+x, y).RGBA()
							br, bg, bb, ba := im.At(dx2+x, y).RGBA()
							if ar != br || ag != bg || ab != bb || aa != ba {
								changed++
							}
						}
					}
					if changed < 6000 {
						t.Fatalf("%s pickup is visually indistinguishable from unarmed Prep (%d centered pixels changed)", lang, changed)
					}
					t.Logf("%s armed pickup vs ordinary Prep: %d centered pixels", lang, changed)
				}
				if q.scene == "herd" || q.scene == "crops" || q.scene == "terrain" || q.scene == "contrast" || q.scene == "choreflag" || q.scene == "walk-route" || q.scene == "town-art" || q.scene == "town-art-hc" || q.scene == "pens" || q.scene == "trees" {
					// World scenes: confirm more than the corner HUD changes from an ordinary farm.
					ref := frames[lang]
					diff := 0
					for y := 105; y < 460; y++ {
						for x := 120; x < 840; x++ {
							ar, ag, ab, aa := ref.At(x, y).RGBA()
							br, bg, bb, ba := im.At(x, y).RGBA()
							if ar != br || ag != bg || ab != bb || aa != ba {
								diff++
							}
						}
					}
					if diff < 5000 {
						t.Fatalf("%s %s same as starting farm: %d pixels", q.scene, lang, diff)
					}
					t.Logf("%s %s actual world pixels differing from new farm=%d", q.scene, lang, diff)
					continue
				}
				if first == nil {
					first = im
					continue
				}
				// Restrict the comparison to the center panel: always-localized corner HUD must not satisfy this test.
				diff := 0
				for y := 100; y < 470; y++ {
					for x := q.wantW/2 - 260; x < q.wantW/2+260; x++ {
						ar, ag, ab, aa := first.At(x, y).RGBA()
						br, bg, bb, ba := im.At(x, y).RGBA()
						if ar != br || ag != bg || ab != bb || aa != ba {
							diff++
						}
					}
				}
				if diff < 500 {
					t.Fatalf("%s expected visibly localized panel; %d pixels", q.scene, diff)
				}
				t.Logf("%s EN/VI %dx600 actual rendered panel differing pixels=%d", q.scene, q.wantW, diff)
			}
		}
	}
	if got, e := os.ReadDir(appdata); e != nil || len(got) != 0 {
		t.Fatalf("native smoke unexpectedly wrote to default config: %v %v", got, e)
	}
	if got, e := os.ReadDir(cwd); e != nil || len(got) != 0 {
		ns := []string{}
		for _, f := range got {
			ns = append(ns, f.Name())
		}
		sort.Strings(ns)
		t.Fatalf("unexpected working-directory output: %v %v", ns, e)
	}
	if end := fileHash(t, exe); before != end {
		t.Fatal("executable changed during QA")
	}
}
