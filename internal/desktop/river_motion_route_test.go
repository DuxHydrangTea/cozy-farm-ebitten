package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestRiverMotionHelpRoutes(t *testing.T) {
	for _, zone := range []string{"farm", "town", "interior"} {
		for _, view := range [][2]int{{960, 600}, {1280, 720}} {
			t.Run(fmt.Sprintf("%s/%d", zone, view[0]), func(t *testing.T) {
				g := farmCheckGame()
				face, err := riverSessionFace(webFont)
				if err != nil {
					t.Fatal(err)
				}
				g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
				if zone == "town" {
					g.s.Player = r.FarmTownGate().Center()
					if !g.travelTown() {
						t.Fatal("town entrance")
					}
				}
				if zone == "interior" {
					g.interiorArtReady = true
					if err := g.prepareRiverFarmQAScene("interior-starter"); err != nil {
						t.Fatal(err)
					}
				}
				g.frame = 3599
				writes := 0
				g.motion.write = func(bool) error { writes++; return nil }
				input := riverMotionInput{active: true, focused: true, viewport: view}
				step := func(edit func(*riverMotionInput), want bool) {
					t.Helper()
					in := input
					if edit != nil {
						edit(&in)
					}
					if got := g.processRiverMotionHelp(in); got != want {
						t.Fatalf("toggle %v != %v: %+v", got, want, in)
					}
				}
				tap := func(i *riverMotionInput) { i.toggleTap = true; i.toggleDown = true }
				step(tap, false) // no Help, so F7/A cannot write
				before, _ := json.Marshal(g.s)
				if zone == "interior" {
					// Actual pointer route enters Help via press+release on its own button.
					b := interiorActionBoxes[interiorHelpButton]
					x, y := b.x+b.w/2, b.y+b.h/2
					g.stepInterior(riverInteriorInput{focused: true, mx: x, my: y, press: true})
					g.stepInterior(riverInteriorInput{focused: true, mx: x, my: y, release: true})
				} else {
					g.riverHelpFrame(true, false)
				}
				if !g.help {
					t.Fatal("help did not open")
				}
				step(tap, false) // a held opening confirm is not a toggle
				step(nil, false)
				step(tap, true)
				if !g.ui.reduced || writes != 1 {
					t.Fatal("fresh F7/A did not apply once")
				}
				step(func(i *riverMotionInput) { i.toggleDown = true }, false)
				step(nil, false)
				step(func(i *riverMotionInput) { i.hit = true; i.press = true; i.down = true }, false)
				step(func(i *riverMotionInput) { i.hit = true; i.release = true }, true)
				if g.ui.reduced || writes != 2 {
					t.Fatal("fresh click did not toggle off")
				}
				step(nil, false)
				step(func(i *riverMotionInput) { i.hit = true; i.press = true; i.down = true }, false)
				step(func(i *riverMotionInput) { i.blocked = true; i.hit = true; i.release = true }, false) // F5/close preemption
				step(nil, false)
				step(func(i *riverMotionInput) { i.hit = true; i.release = true }, false)
				if zone == "interior" {
					g.stepInterior(riverInteriorInput{focused: true, dx: 1, act: true, build: true})
					if !g.riverInteriorHelpFrame(riverInteriorInput{focused: true, help: true}, false) {
						t.Fatal("F1 close")
					}
				} else if zone == "town" {
					g.stepTown(riverInput{dx: 1, act: true, use: true}, false)
					g.riverHelpFrame(true, false)
				} else {
					g.riverHelpFrame(true, false)
				}
				step(tap, false)
				after, _ := json.Marshal(g.s)
				if g.help || g.frame != 3599 || !bytes.Equal(before, after) || writes != 2 {
					t.Fatal("help changed gameplay/save/frame or stale preference")
				}
			})
		}
	}
}

func TestRiverMotionInteriorHelpBuildGuard(t *testing.T) {
	g := farmCheckGame()
	g.interiorArtReady = true
	if err := g.prepareRiverFarmQAScene("interior-preview"); err != nil {
		t.Fatal(err)
	}
	if !g.interiorUI.build {
		t.Fatal("fixture")
	}
	g.stepInterior(riverInteriorInput{focused: true, help: true})
	if g.help {
		t.Fatal("F1 entered while placing furniture")
	}
	g.interiorUI.ticket.Cancel()
	g.interiorUI.ticket = nil
	g.interiorUI.build = false
	g.stepInterior(riverInteriorInput{focused: true, help: true})
	if !g.help {
		t.Fatal("F1 could not enter after exiting build")
	}
}

func TestRiverMotionNativeSessionIsolation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("APPDATA", base)
	actual, err := os.UserConfigDir()
	if err != nil || actual != base {
		t.Skip("platform config env override unavailable")
	}
	dir := filepath.Join(base, "CozyFarmGolang")
	path := filepath.Join(dir, "river-v1.json")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = save.SaveRiver(path, r.New()); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pref := riverNativeSessionMotion(path, false, false)
	if pref.reduced || pref.write == nil {
		t.Fatal("normal default")
	}
	pref.toggle()
	if !riverNativeSessionMotion(path, false, false).reduced {
		t.Fatal("normal reload")
	}
	for _, p := range []riverMotionPreference{riverNativeSessionMotion("", false, false), riverNativeSessionMotion(path, true, false), riverNativeSessionMotion(path, false, true), riverNativeSessionMotion(filepath.Join(base, "fixture.json"), false, false)} {
		if p.reduced || p.write != nil {
			t.Fatal("QA accessed persistent options")
		}
		p.toggle()
		p.toggle()
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, disk) || !riverNativeSessionMotion(path, false, false).reduced {
		t.Fatal("preference overwrote progress or QA changed preference", err)
	}
}

func TestRiverMotionHelpCopyAndBounds(t *testing.T) {
	face, err := riverSessionFace(webFont)
	if err != nil {
		t.Fatal(err)
	}
	g := farmCheckGame()
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
	g.help = true
	for _, pad := range []bool{false, true} {
		g.inputHints.pad = pad
		lines := g.riverHelpLines(riverFarmHelpKeyboard)
		if len(lines) != 13 {
			t.Fatal("wrong rows")
		}
		for _, line := range lines {
			size := 17.
			if w := g.ui.measure(line, size); w > 790 {
				size *= 790 / w
			}
			if size*.75 < 11.5 {
				t.Fatalf("help copy too small at 960: %q size %.1f", line, size)
			}
			for _, glyph := range text.AppendLazyGlyphs(nil, line, g.ui.labelFace(size), nil) {
				if glyph.GID == 0 {
					t.Fatalf("missing Help glyph %q at %d", line, glyph.StartIndexInBytes)
				}
			}
		}
		dst := e.NewImage(1280, 720)
		g.drawCurrentRiverMotion(dst, riverMotionFarmHelp)
		g.drawRiverMotionStatus(dst, 770, 138, 265, maize)
		g.drawRiverInteriorHelp(dst)
		dst.Dispose()
	}
	townButtons := townWorldButtons()
	for _, b := range append([]box{fishTownRodHUD, fishTownModeHUD, fishStatusHUD, fishReelHUD, residentTownButton, {373, 639, 588, 66}}, townButtons[:]...) {
		if cropOverlap(riverMotionTownOpen, b) != 0 {
			t.Fatalf("town help overlaps %v", b)
		}
	}
	for _, b := range []box{riverMotionInteriorHelp, riverMotionInteriorClose} {
		if !((box{304, 160, 672, 320}).contains(b.x, b.y) && (box{304, 160, 672, 320}).contains(b.x+b.w-1, b.y+b.h-1)) {
			t.Fatal("interior help clipped")
		}
	}
}

func TestRiverMotionActualLayoutResizeDisarms(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{}
	g.help = true
	if w, h := g.Layout(960, 600); w != 1280 || h != 720 || g.motionOutsideSize() != ([2]int{960, 600}) {
		t.Fatal("logical layout")
	}
	in := riverMotionInput{active: true, focused: true, viewport: g.motionOutsideSize()}
	g.processRiverMotionHelp(in)
	press := in
	press.hit = true
	press.press = true
	press.down = true
	if g.processRiverMotionHelp(press) {
		t.Fatal("press toggled")
	}
	g.Layout(1280, 720)
	release := in
	release.viewport = g.motionOutsideSize()
	release.hit = true
	release.release = true
	if g.processRiverMotionHelp(release) || g.ui.reduced {
		t.Fatal("resize stale release toggled")
	}
	fresh := in
	fresh.viewport = g.motionOutsideSize()
	g.processRiverMotionHelp(fresh)
	fresh.toggleTap = true
	fresh.toggleDown = true
	if !g.processRiverMotionHelp(fresh) || !g.ui.reduced {
		t.Fatal("fresh confirm after resize")
	}
}
