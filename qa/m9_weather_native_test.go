package qa_test

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestM9OrdinaryWeather(t *testing.T) {
	raw := os.Getenv("COZY_CLASSIC_QA_EXE")
	if raw == "" || os.Getenv("COZY_GO_QA_WORLD") != "1" {
		t.Skip("set COZY_CLASSIC_QA_EXE and COZY_GO_QA_WORLD=1 for real native ordinary weather")
	}
	exe, e := filepath.Abs(raw)
	if e != nil {
		t.Fatal(e)
	}
	sum := fileHash(t, exe)
	dir := t.TempDir()
	if os.Getenv("COZY_GO_QA_KEEP") == "1" {
		dir, e = os.MkdirTemp("", "cozy-go-weather-kept-")
		if e != nil {
			t.Fatal(e)
		}
	}
	cwd, config := filepath.Join(dir, "cwd"), filepath.Join(dir, "profile")
	for _, p := range []string{cwd, config} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Logf("ordinary atmospheric QA SHA %s; %s", sum, dir)
	scenes := []string{"clear", "cloudy", "rain", "winter-clear", "snow", "dawn", "dusk", "night", "town-clear", "lanterns"}
	area := image.Rect(37, 100, 923, 442)
	glyph := image.Rect(703, 19, 727, 45)
	descriptions := map[string]image.Image{}
	luma := func(im image.Image, r image.Rectangle) float64 {
		var v uint64
		for y := r.Min.Y; y < r.Max.Y; y += 3 {
			for x := r.Min.X; x < r.Max.X; x += 3 {
				a, b, c, _ := im.At(x, y).RGBA()
				v += uint64(54*(a>>8) + 183*(b>>8) + 19*(c>>8))
			}
		}
		return float64(v) / float64(((r.Dx()+2)/3)*((r.Dy()+2)/3)*256)
	}
	for _, lang := range []string{"en", "vi"} {
		frames := map[string]image.Image{}
		for _, s := range scenes {
			p := filepath.Join(dir, "weather-"+s+"-"+lang+".png")
			cx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
			c := exec.CommandContext(cx, exe, "--smoke", "--smoke-scene", "weather-"+s, "--width", "960", "--height", "600", "--lang", lang, "--capture", p)
			c.Dir = cwd
			c.Env = append(os.Environ(), "APPDATA="+config, "LOCALAPPDATA="+config, "HOME="+config)
			out, err := c.CombinedOutput()
			cancel()
			if err != nil {
				t.Fatalf("%s/%s native: %v %s", s, lang, err, out)
			}
			fd, e := os.Open(p)
			if e != nil {
				t.Fatal(e)
			}
			im, e := png.Decode(fd)
			fd.Close()
			if e != nil || im.Bounds() != image.Rect(0, 0, 960, 600) {
				t.Fatalf("%s invalid image %v", s, e)
			}
			rgba := image.NewRGBA(im.Bounds())
			draw.Draw(rgba, rgba.Bounds(), im, im.Bounds().Min, draw.Src)
			frames[s] = rgba
			// This is the short weather description beside the clock. Ignore the always
			// localized Farm and day labels and the native action/hotbar below the world.
			textBox := image.Rect(730, 33, 942, 53)
			if lang == "en" {
				banner := image.NewRGBA(textBox)
				draw.Draw(banner, textBox, im, textBox.Min, draw.Src)
				descriptions[s] = banner
			} else if n := m8diff(descriptions[s], im, textBox); n < 100 {
				t.Fatalf("%s weather description not localized: %d", s, n)
			}
		}
		clear := frames["clear"]
		noon := luma(clear, area)
		for _, s := range []string{"cloudy", "dawn", "dusk", "night"} {
			if n := m8diff(clear, frames[s], area); n < area.Dx()*area.Dy()/4 {
				t.Fatalf("%s %s matched noon unexpectedly: %d", lang, s, n)
			}
		}
		sun, moon := m8diff(clear, frames["night"], glyph), m8diff(frames["dawn"], frames["dusk"], glyph)
		if sun < 24 || moon < 12 {
			t.Fatalf("%s clock glyphs failed to distinguish day/night and horizons: %d/%d", lang, sun, moon)
		}
		dusk, night := luma(frames["dusk"], area), luma(frames["night"], area)
		if !(night < noon-12 && dusk < noon-6) {
			t.Fatalf("%s sun/moon exposure noon %.1f dusk %.1f night %.1f", lang, noon, dusk, night)
		}
		townDay, townNight := luma(frames["town-clear"], area), luma(frames["lanterns"], area)
		if townNight >= townDay-10 {
			t.Fatalf("%s identical Plaza staging not darker at night: %.1f/%.1f", lang, townDay, townNight)
		}
		for _, pair := range [][2]string{{"rain", "clear"}, {"snow", "winter-clear"}} {
			wet, dry := frames[pair[0]], frames[pair[1]]
			different := m8diff(wet, dry, area)
			bright, groups := m8rain(wet, dry, area)
			checkR25ParticleCenters(t, wet, dry, pair[0], lang)
			if different < area.Dx()*area.Dy()/2 || len(groups) < 3 || bright < 25 {
				t.Fatalf("%s same-season %s/%s: %d world pixels %d bright particles %v components", lang, pair[0], pair[1], different, bright, groups)
			}
			t.Logf("%s/%s vs same noon/location/season: %d scene pixels; %d bright pixels / %d visible particle groups", lang, pair[0], different, bright, len(groups))
		}
		t.Logf("%s area mean luma noon %.1f/dusk %.1f/night %.1f; Town Plaza noon %.1f/night %.1f; midday-vs-moon %d pixels", lang, noon, dusk, night, townDay, townNight, sun)
	}
	for _, p := range []string{cwd, config} {
		q, e := os.ReadDir(p)
		if e != nil || len(q) != 0 {
			t.Fatalf("synthetic weather scene wrote to %s", p)
		}
	}
	if fileHash(t, exe) != sum {
		t.Fatal("candidate bytes changed")
	}
}

func checkR25ParticleCenters(t *testing.T, wet, dry image.Image, scene, lang string) {
	t.Helper()
	data, e := os.ReadFile("testdata/weather_centers_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	kind, want := 0, 7
	if scene == "snow" {
		kind, want = 1, 8
	}
	delta := func(x, y int) int {
		r, g, b, _ := wet.At(x, y).RGBA()
		u, v, w, _ := dry.At(x, y).RGBA()
		return int(r>>8) + int(g>>8) + int(b>>8) - int(u>>8) - int(v>>8) - int(w>>8)
	}
	hits, outliers := 0, 0
	for _, s := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var k, id, x, y int
		if n, e := fmt.Sscan(s, &k, &id, &x, &y); e != nil || n != 4 {
			t.Fatal(s, e)
		}
		if k != kind {
			continue
		}
		if kind == 0 {
			x += 2
			y += 6
		}
		var neighbours []int
		for _, dx := range []int{-8, 8} {
			for _, dy := range []int{-6, 0, 6} {
				neighbours = append(neighbours, delta(x+dx, y+dy))
			}
		}
		sort.Ints(neighbours)
		amb := neighbours[2]
		peak := -1000
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				peak = max(peak, delta(x+dx, y+dy))
			}
		}
		if peak-amb > 55 {
			hits++
		}
		if neighbours[5]-amb > 55 {
			outliers++
		}
	}
	if hits != want || outliers > 1 {
		t.Fatalf("%s %s / Odin particle centers: %d/%d, adjacent control outliers=%d", lang, scene, hits, want, outliers)
	}
	t.Logf("%s actual %s pixels at %d/%d independent Odin particle sites, surrounding-control outliers=%d", lang, scene, hits, want, outliers)
}
