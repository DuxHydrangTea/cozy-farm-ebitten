package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func picnicButterflyProfiles(t *testing.T) (c.TownArt, c.TownArt, c.TownFixture) {
	t.Helper()
	var yellow, pic c.TownArt
	var fixture c.TownFixture
	for _, a := range c.Active().Town.Art {
		switch a.ID {
		case "town.garden-butterfly":
			yellow = a
		case "town.picnic-butterfly":
			pic = a
		}
	}
	for _, f := range c.Active().Town.Fixtures {
		if f.ID == "picnic-butterfly" {
			fixture = f
		}
	}
	if yellow.Loop == nil || pic.Loop == nil || fixture.ID == "" {
		t.Fatal("missing actual metadata")
	}
	return yellow, pic, fixture
}
func writePicnicSheet(t *testing.T, dir, rel, fault string) {
	t.Helper()
	if fault == "missing" {
		return
	}
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	h := 24
	if fault == "short" {
		h = 16
	}
	im := image.NewNRGBA(image.Rect(0, 0, 16, h))
	for i := 0; i < 2; i++ {
		for y := 0; y < 8; y++ {
			for x := i * 8; x < (i+1)*8; x++ {
				if fault != "cyan-empty" && !(fault == "cyan-second-empty" && i == 1) {
					im.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + i*80), G: 160, B: 230, A: 255})
				}
				if fault != "yellow-empty" && h >= 24 {
					im.SetNRGBA(x, 16+y, color.NRGBA{R: 220, G: uint8(100 + i*100), B: 30, A: 255})
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	if fault == "truncated" {
		raw = raw[:40]
		if _, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil {
			t.Fatal("truncated fixture must keep valid header", err)
		}
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPicnicButterflyOptionalAtlasAndLegacyRequired(t *testing.T) {
	for _, kind := range []string{"valid", "cyan-empty", "cyan-second-empty", "missing", "short", "truncated", "optional-missing", "optional-truncated"} {
		t.Run(kind, func(t *testing.T) {
			yellow, pic, _ := picnicButterflyProfiles(t)
			dir := t.TempDir()
			// With one shared PNG an invalid payload invalidates BOTH rows.
			// A separate synthetic optional source exercises missing/truncated
			// optional payload with the original required yellow still valid.
			if kind == "optional-missing" || kind == "optional-truncated" {
				writePicnicSheet(t, dir, yellow.Asset, "valid")
				pic.Asset = "qa/optional-cyan.png"
				l := *pic.Loop
				l.Asset = pic.Asset
				pic.Loop = &l
				fault := "missing"
				if kind == "optional-truncated" {
					fault = "truncated"
				}
				writePicnicSheet(t, dir, pic.Asset, fault)
			} else {
				writePicnicSheet(t, dir, yellow.Asset, kind)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			g := &riverGame{s: &r.State{}, ui: &Game{reduced: true}}
			defer g.loadTownFrames(root, nil)
			spec := &c.TownSpec{Art: []c.TownArt{yellow, pic}}
			err = g.loadTownLoops(root, spec)
			requiredBad := kind == "missing" || kind == "short" || kind == "truncated"
			if requiredBad {
				if err == nil {
					t.Fatal("existing required yellow failure relaxed")
				}
				return
			}
			if err != nil {
				t.Fatal("optional failed launch", err)
			}
			if err = g.loadTownLocalArt(root, spec.Art); err != nil {
				t.Fatal("optional base copy prevented launch", err)
			}
			if _, ok := g.townLoops[yellow.ID]; !ok {
				t.Fatal("legacy yellow lost")
			}
			if _, ok := g.townFrames[yellow.ID]; !ok {
				t.Fatal("legacy journal thumbnail lost")
			}
			g.s.Minutes = 720
			g.frame = 9
			legacy, _ := g.townFrame(yellow.ID)
			if legacy != g.townLoops[yellow.ID].frames[1].img {
				t.Fatal("RM changed old yellow loop")
			}
			if kind != "valid" {
				if g.townLoops[pic.ID].frames != nil {
					t.Fatal("partial optional loop")
				}
				if im, _ := g.townFrame(pic.ID); im != nil {
					t.Fatal("optional invisible fallback")
				}
				if _, ok := g.townFrames[pic.ID]; ok {
					t.Fatal("optional static art")
				}
				if err := CheckTownOptionalLoopArtwork(root, pic); err == nil {
					t.Fatal("strict author check missed optional failure")
				}
				return
			}
			if err := CheckTownOptionalLoopArtwork(root, pic); err != nil {
				t.Fatal(err)
			}
			a := g.townLoops[pic.ID]
			if len(a.frames) != 2 {
				t.Fatal("optional frames missing")
			}
			for _, minute := range []int{419, 420, 1079, 1080} {
				g.s.Minutes = minute
				im, off := g.townFrame(pic.ID)
				if minute == 419 || minute == 1080 {
					if im != nil {
						t.Fatal("hidden loop substituted base")
					}
					continue
				}
				if im != a.frames[0].img || off != image.Pt(3, -12) || im.Bounds().Size() != image.Pt(8, 8) {
					t.Fatal("quiet native frame", minute)
				}
			}
			// Execute the same draw entry point as the live town. The actual
			// two-scale framebuffer/owner art checks run on Dot-On's native gate.
			g.s.Minutes = 720
			_, _, f := picnicButterflyProfiles(t)
			view := e.NewImage(640, 360)
			defer view.Deallocate()
			g.drawTownFixture(view, f, 1200, 32, 0)
			// 8×8 native art at offset [3,-12] yields a 16px logical
			// footprint and a 12px physical one in the 960×600 letterbox.
			center := townPt(f.Cell).Center()
			x, y := int(center.X)+3-4-1200, int(center.Y)-12+8-8-32
			if x != 263 || y != 220 {
				t.Fatal("actual fixture pivot", x, y)
			}
			for _, tc := range []struct {
				w, h       int
				x, y, size float64
			}{{1280, 720, 526, 440, 16}, {960, 600, 394.5, 360, 12}} {
				scale := float64(tc.w) / 1280
				px := float64(x*2) * scale
				py := float64(tc.h-int(720*scale))/2 + float64(y*2)*scale
				size := float64(a.frames[0].img.Bounds().Dx()*2) * scale
				if px != tc.x || py != tc.y || size != tc.size || px < 0 || py < 0 || px+size > float64(tc.w) || py+size > float64(tc.h) {
					t.Fatal("logical viewport fit", tc, px, py, size)
				}
			}
		})
	}
}
