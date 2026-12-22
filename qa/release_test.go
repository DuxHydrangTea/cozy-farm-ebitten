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
	raw := os.Getenv("COZY_CLASSIC_QA_EXE")
	if raw == "" {
		t.Skip("set COZY_CLASSIC_QA_EXE to the built Windows executable")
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
	m8 := os.Getenv("COZY_GO_QA_STUDIO") == "1"
	m9 := os.Getenv("COZY_GO_QA_WORLD") == "1"
	m10 := os.Getenv("COZY_GO_QA_ACTIONS") == "1"
	m11 := os.Getenv("COZY_GO_QA_GROUND") == "1"
	if town || care || m4 || m5 || m6 || m7 || m8 || m9 || m10 || m11 {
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
		if m8 {
			samples = append(samples, sizeCase{"studio", "960", "600", 960}, sizeCase{"studio-clean", "960", "600", 960}, sizeCase{"studio-weather", "960", "600", 960}, sizeCase{"studio-clear", "960", "600", 960}, sizeCase{"pantry", "840", "600", 840}, sizeCase{"compost", "960", "600", 960}, sizeCase{"compost-scraps", "960", "600", 960}, sizeCase{"errands", "1280", "720", 1067}, sizeCase{"errands-best", "1280", "720", 1067}, sizeCase{"favor", "960", "600", 960}, sizeCase{"stories", "840", "600", 840})
		}
		if m9 {
			samples = append(samples, sizeCase{"market-outlook", "960", "600", 960}, sizeCase{"land-plan", "840", "600", 840}, sizeCase{"festival", "1280", "720", 1067}, sizeCase{"festival-plaza", "960", "600", 960}, sizeCase{"festival-bench", "840", "600", 840}, sizeCase{"town-corners", "960", "600", 960}, sizeCase{"practice", "960", "600", 960}, sizeCase{"practice-field", "960", "600", 960}, sizeCase{"practice-neighbor", "960", "600", 960}, sizeCase{"daybook", "960", "600", 960}, sizeCase{"daybook-summary", "960", "600", 960})
		}
		if m10 {
			samples = append(samples, sizeCase{"focus", "960", "600", 960}, sizeCase{"focus-next", "960", "600", 960}, sizeCase{"focus-stale", "960", "600", 960}, sizeCase{"guide-vi", "840", "600", 840}, sizeCase{"guide-large", "840", "600", 840}, sizeCase{"guide-market", "840", "600", 840}, sizeCase{"guide-save", "840", "600", 840}, sizeCase{"controls", "960", "600", 960}, sizeCase{"controls-town", "960", "600", 960}, sizeCase{"market-spare", "960", "600", 960}, sizeCase{"market-buyback", "960", "600", 960}, sizeCase{"courier-deed", "960", "600", 960}, sizeCase{"transplant", "960", "600", 960}, sizeCase{"transplant-source", "960", "600", 960}, sizeCase{"transplant-moved", "960", "600", 960}, sizeCase{"profile", "960", "600", 960}, sizeCase{"profile-picker", "840", "600", 840})
		}
		if m11 {
			samples = append(samples, sizeCase{"cultivated-field", "960", "600", 960}, sizeCase{"town-lanes", "960", "600", 960}, sizeCase{"pen-yard", "960", "600", 960}, sizeCase{"courier-breakfast", "840", "600", 840}, sizeCase{"courier-specialty", "960", "600", 960})
		}
		m8frames := map[string]image.Image{}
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
				if strings.HasPrefix(q.scene, "focus") {
					card := image.Rect(273, 400, 685, 441)
					if lang == "en" {
						m8frames[q.scene+"/en"] = im
					} else if n := m8diff(m8frames[q.scene+"/en"], im, card); n < 160 {
						t.Fatalf("%s missing localized focus title/action at real card: %d", q.scene, n)
					}
					if q.scene == "focus" {
						m8frames["focus0/"+lang] = im
					} else if q.scene == "focus-next" {
						n := m8diff(m8frames["focus0/"+lang], im, card)
						if n < 150 {
							t.Fatalf("%s same target/preview after cycle: %d", lang, n)
						}
					} else if q.scene == "focus-stale" {
						n := m8diff(m8frames["focus0/"+lang], im, image.Rect(481, 448, 580, 471))
						if n < 650 {
							t.Fatalf("%s stale action not visually disabled: %d", lang, n)
						}
					}
					continue
				}
				if strings.HasPrefix(q.scene, "guide-") {
					// This is the deliberately Vietnamese guide even when standard game UI is set to English.
					body := image.Rect(105, 189, 730, 371)
					if lang == "en" {
						m8frames[q.scene+"/en"] = im
					} else if n := m8diff(m8frames[q.scene+"/en"], im, body); n != 0 {
						t.Fatalf("Vietnamese guide unexpectedly changed language with outer game locale: %s, %d body pixels", q.scene, n)
					}
					if q.scene == "guide-vi" {
						m8frames["vi-first/"+lang] = im
					} else if n := m8diff(m8frames["vi-first/"+lang], im, body); n < 600 {
						t.Fatalf("%s %s falsely identical to initial chapter or standard type: %d pixels", q.scene, lang, n)
					}
					continue
				}
				if q.scene == "transplant-source" {
					m8frames["transplant0/"+lang] = im
					continue
				}
				if q.scene == "transplant-moved" {
					old := m8frames["transplant0/"+lang]
					src := m8diff(old, im, image.Rect(466, 266, 496, 317))
					dst := m8diff(old, im, image.Rect(498, 266, 528, 317))
					control := m8diff(old, im, image.Rect(572, 230, 650, 278))
					if src < 25 || dst < 25 || control > 12 {
						t.Fatalf("%s actual crop transplant: source=%d adjacent destination=%d unchanged scenery=%d", lang, src, dst, control)
					}
					t.Logf("%s real 32px crop transfer: %d source, %d destination pixel changes; control=%d", lang, src, dst, control)
					continue
				}
				if q.scene == "practice-field" || q.scene == "practice-neighbor" {
					// Practice guidance sits above the playfield, never at the centre. Compare
					// the actual instruction text, not changing scene art or ordinary HUD.
					banner := image.Rect(213, 99, 747, 148)
					if lang == "en" {
						m8frames[q.scene+"/en"] = im
					} else {
						n := m8diff(m8frames[q.scene+"/en"], im, banner)
						if n < 250 {
							t.Fatalf("%s not localized in the lesson banner: %d", q.scene, n)
						}
					}
					if q.scene == "practice-field" {
						m8frames["field/"+lang] = im
					} else if n := m8diff(m8frames["field/"+lang], im, banner); n < 300 {
						t.Fatalf("two practical lessons show same objective: %s %d", lang, n)
					}
					continue
				}
				if q.scene == "festival-plaza" {
					// A day-seven public square is ordinary gameplay, not the Festival ledger.
					n := m8diff(frames[lang], im, image.Rect(80, 100, 880, 452))
					if n < 40000 {
						t.Fatalf("festival plaza didn't leave starting Farm; world delta %d", n)
					}
					if lang == "en" {
						m8frames["plaza/en"] = im
					} else {
						hint := m8diff(m8frames["plaza/en"], im, image.Rect(224, 491, 706, 527))
						if hint < 90 {
							t.Fatalf("festival location has no localized action hint: %d", hint)
						}
					}
					continue
				}
				if q.scene == "daybook" {
					m8frames["book/"+lang] = im
				}
				if q.scene == "daybook-summary" {
					n := m8diff(m8frames["book/"+lang], im, image.Rect(172, 154, 775, 437))
					if n < 1800 {
						t.Fatalf("%s daybook summary failed to change report rows: %d", lang, n)
					}
				}
				if q.scene == "favor" {
					// This is an active world-space follow, not a centered menu. Do not let the
					// always localized corners satisfy the banner test. The gold diamond must be
					// anchored over the actual Mira rather than an arbitrary HUD highlight.
					n := 0
					for y := 249; y < 272; y++ {
						for x := 467; x < 493; x++ {
							r, g, b, a := im.At(x, y).RGBA()
							if r>>8 == 249 && g>>8 == 204 && b>>8 == 92 && a>>8 == 255 {
								n++
							}
						}
					}
					if n < 45 {
						t.Fatalf("%s tracking pin missing over Mira (%d gold pixels)", lang, n)
					}
					if lang == "en" {
						m8frames["favor/en"] = im
					} else {
						delta := m8diff(m8frames["favor/en"], im, image.Rect(227, 65, 641, 89))
						if delta < 150 {
							t.Fatalf("tracked favor has no localized description in its dedicated banner: %d", delta)
						}
						t.Logf("bilingual favor deficit banner %d pixels differ; %d gold actor marker pixels", delta, n)
					}
					continue
				}
				if q.scene == "compost" || q.scene == "errands" {
					m8frames[q.scene+"/"+lang] = im
				}
				if q.scene == "compost-scraps" {
					n := m8diff(m8frames["compost/"+lang], im, image.Rect(125, 238, 416, 408))
					if n < 6000 {
						t.Fatalf("%s scraps didn't expose extra dish rows, %d pixels changed", lang, n)
					}
				}
				if q.scene == "errands-best" {
					n := m8diff(m8frames["errands/"+lang], im, image.Rect(54, 390, 1011, 444))
					if n < 900 {
						t.Fatalf("%s shortest comparison didn't expose saving/proposed order and action, %d pixels changed", lang, n)
					}
				}
				if strings.HasPrefix(q.scene, "studio") {
					m8frames[q.scene+"/"+lang] = im // clean world intentionally has no localized UI
					if q.scene == "studio" && lang == "vi" {
						n := m8diff(m8frames["studio/en"], im, image.Rect(201, 14, 759, 69)) + m8diff(m8frames["studio/en"], im, image.Rect(121, 519, 839, 590))
						if n < 600 {
							t.Fatalf("actual Studio EN/VI descriptions/controls have only %d different pixels", n)
						}
					}
					if q.scene == "studio-clean" {
						base := m8frames["studio/"+lang]
						title := m8diff(base, im, image.Rect(205, 14, 755, 70))
						commands := m8diff(base, im, image.Rect(125, 520, 835, 587))
						world := m8diff(base, im, image.Rect(384, 260, 559, 330))
						if title < 4000 || commands < 6600 || world > 10 {
							t.Fatalf("%s hiding Studio controls: top=%d commands=%d supposedly identical world=%d", lang, title, commands, world)
						}
						if lang == "vi" {
							// The farmhouse's physical sign is part of the photographed world, not HUD.
							ref := m8frames["studio-clean/en"]
							all := m8diff(ref, im, image.Rect(0, 0, 960, 600))
							sign := m8diff(ref, im, image.Rect(320, 34, 501, 83))
							if sign < 50 || all != sign {
								t.Fatalf("clean locale diff outside the photographed farmhouse sign: all=%d sign=%d", all, sign)
							}
						}

						t.Logf("%s same world patch and clean Studio controls removed: %d top / %d bottom pixels", lang, title, commands)
					}
					if q.scene == "studio-clear" {
						rain := m8frames["studio-weather/"+lang]
						area := image.Rect(30, 95, 930, 503)
						n := m8diff(rain, im, area)
						// The dusk+farmhouse camera is identical. Most grass and soil are lightly
						// tinted, but the 18 pale rain strokes form spatially separate highlights.
						total, clusters := m8rain(rain, im, area)
						if n < area.Dx()*area.Dy()/2 || total < 35 || len(clusters) < 4 {
							t.Fatalf("matching-camera rain vs clear lacks tint/streaks: area=%d changed=%d bright=%d groups=%v", area.Dx()*area.Dy(), n, total, clusters)
						}
						t.Logf("%s same Farmhouse/camera/dusk with rain: %d tinted pixels; %d brighter streak pixels in %d groups", lang, n, total, len(clusters))
					}
					if q.scene == "studio-weather" {
						n := m8diff(m8frames["studio/"+lang], im, image.Rect(30, 90, 930, 500))
						if n < 100000 {
							t.Fatalf("%s weather/farmhouse preview unexpectedly equals free camera: %d changed", lang, n)
						}
						t.Logf("%s combined Farmhouse/dusk/rain composition changed %d world pixels", lang, n)
					}
					continue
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
				if q.scene == "cultivated-field" || q.scene == "town-lanes" || q.scene == "pen-yard" || q.scene == "herd" || q.scene == "crops" || q.scene == "terrain" || q.scene == "contrast" || q.scene == "choreflag" || q.scene == "walk-route" || q.scene == "town-art" || q.scene == "town-art-hc" || q.scene == "pens" || q.scene == "trees" {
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

func m8diff(a, b image.Image, rect image.Rectangle) int {
	if a == nil || b == nil || !rect.In(a.Bounds()) || !rect.In(b.Bounds()) {
		panic("invalid native comparison")
	}
	n := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			ar, ag, ab, aa := a.At(x, y).RGBA()
			br, bg, bb, ba := b.At(x, y).RGBA()
			if ar != br || ag != bg || ab != bb || aa != ba {
				n++
			}
		}
	}
	return n
}

func m8rain(rain, clear image.Image, ar image.Rectangle) (int, []int) {
	w, h := ar.Dx(), ar.Dy()
	m := make([]bool, w*h)
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rr, rg, rb, _ := rain.At(x+ar.Min.X, y+ar.Min.Y).RGBA()
			cr, cg, cb, _ := clear.At(x+ar.Min.X, y+ar.Min.Y).RGBA()
			if int(rr>>8)+int(rg>>8)+int(rb>>8)-int(cr>>8)-int(cg>>8)-int(cb>>8) > 36 {
				m[y*w+x] = true
				n++
			}
		}
	}
	var clusters []int
	for i, v := range m {
		if !v {
			continue
		}
		m[i] = false
		q := []int{i}
		for j := 0; j < len(q); j++ {
			x, y := q[j]%w, q[j]/w
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xx, yy := x+dx, y+dy
					if xx < 0 || yy < 0 || xx >= w || yy >= h {
						continue
					}
					k := yy*w + xx
					if m[k] {
						m[k] = false
						q = append(q, k)
					}
				}
			}
		}
		if len(q) >= 4 && len(q) <= 90 {
			clusters = append(clusters, len(q))
		}
	}
	return n, clusters
}
