package main

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYardSheetRejectsOversizedStandInBeforeLaunch(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "yard.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 48, 80))); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "yard.png", Width: 48, Height: 80}}}}
	if err = checkContentArt(reg, dir); err != nil {
		t.Fatal("legacy pack without animals", err)
	}
	reg.TownAnimals = &c.TownAnimals{Looks: []c.YardLook{{ID: "hen", Asset: "yard.png", Sheet: [2]int{48, 80}}}}
	if err = checkContentArt(reg, dir); err != nil {
		t.Fatal("native match", err)
	}
	reg.TownAnimals.Looks[0].Sheet = [2]int{32, 64} // fits inside the PNG, but this is not that sheet
	if err = checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.animal.hen") {
		t.Fatal("unexpected whole-sheet dimensions accepted or unidentified", err)
	}
}

// The shared native/WASM launch preflight runs before opening a save. Use
// actual legacy look metadata and synthetic PNGs, not proprietary art.
func TestLaunchYardArtOptionalFallbackAndRequiredFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		optional bool
		source   string
		fault    string
	}{
		{"A-old-cache", true, "base", "missing"},
		{"B-size", true, "base", "size"},
		{"optional-corrupt-header", true, "base", "header"},
		{"D-truncated-override", true, "override", "truncated"},
		{"optional-override-missing", true, "override", "missing"},
		{"optional-override-size", true, "override", "size"},
		{"optional-alpha", true, "override", "alpha"},
		{"valid", true, "base", "none"},
		{"required-missing", false, "base", "missing"},
		{"required-size", false, "base", "size"},
		{"required-header", false, "base", "header"},
		{"required-alpha", false, "override", "alpha"},
		{"E-required-truncated", false, "base", "truncated"},
		{"required-override-missing", false, "override", "missing"},
		{"required-override-size", false, "override", "size"},
		{"required-override-truncated", false, "override", "truncated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(path string, sheet [2]int, fault string) {
				t.Helper()
				if fault == "missing" {
					return
				}
				path = filepath.Join(dir, filepath.FromSlash(path))
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if fault == "size" {
					sheet[0]--
				}
				im := image.NewNRGBA(image.Rect(0, 0, sheet[0], sheet[1]))
				if fault != "alpha" {
					for i := 3; i < len(im.Pix); i += 4 {
						im.Pix[i] = 255
					}
				}
				var data bytes.Buffer
				if err := png.Encode(&data, im); err != nil {
					t.Fatal(err)
				}
				b := data.Bytes()
				if fault == "header" {
					b = []byte("bad PNG")
				} else if fault == "truncated" {
					b = b[:40]
					if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
						t.Fatalf("fixture must retain valid PNG header: %v", err)
					}
					if _, err := png.Decode(bytes.NewReader(b)); err == nil {
						t.Fatal("fixture must have invalid image payload")
					}
				}
				if err := os.WriteFile(path, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			var legacy []c.YardLook
			required := map[string]bool{"hen": true, "rooster": true, "duck": true, "goose": true, "ewe": true, "pig": true, "honeybee": true}
			for _, l := range c.Active().TownAnimals.Looks {
				if l.Optional {
					continue
				}
				if !required[l.ID] {
					t.Fatal("unexpected required look", l.ID)
				}
				delete(required, l.ID)
				legacy = append(legacy, l)
			}
			if len(legacy) != 7 || len(required) != 0 {
				t.Fatal("missing legacy looks", required)
			}
			for _, l := range legacy {
				write(l.Asset, l.Sheet, "none")
			}
			write("shore.png", [2]int{16, 16}, "none")
			l := c.YardLook{ID: "qa-water", Optional: tc.optional, Asset: "Animals/QA/Idle.png", Sheet: [2]int{64, 32}, Size: 32, Clips: map[string]c.YardClip{"idle": {Count: 2, Ticks: 9}, "dive": {Count: 3, Ticks: 9, Asset: "Animals/QA/Dive.png", Sheet: &[2]int{96, 32}}}}
			baseFault, overrideFault := "none", "none"
			if tc.source == "base" {
				baseFault = tc.fault
			} else {
				overrideFault = tc.fault
			}
			// E uses the real required legacy hen instead of a new required look.
			if tc.name == "E-required-truncated" {
				l = legacy[0]
				write(l.Asset, l.Sheet, "truncated")
			} else {
				write(l.Asset, l.Sheet, baseFault)
				write(l.Clips["dive"].Asset, *l.Clips["dive"].Sheet, overrideFault)
			}
			looks := append([]c.YardLook{l}, legacy...)
			if tc.name == "E-required-truncated" {
				looks = legacy // no duplicated production ID
			}
			reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "shore.png", Width: 16, Height: 16}}}, TownAnimals: &c.TownAnimals{Looks: looks}}
			launchErr := checkLaunchContentArt(reg, dir)
			if tc.optional || tc.fault == "none" {
				if launchErr != nil {
					t.Fatalf("launch must allow optional fallback: %v", launchErr)
				}
			} else if launchErr == nil || !strings.Contains(launchErr.Error(), "town.animal."+l.ID) {
				t.Fatalf("required failure not identified: %v", launchErr)
			}
			authorErr := checkContentArt(reg, dir)
			if tc.fault == "none" {
				if authorErr != nil {
					t.Fatal(authorErr)
				}
			} else if authorErr == nil || !strings.Contains(authorErr.Error(), "town.animal."+l.ID) {
				t.Fatalf("author should diagnose broken sheet: %v", authorErr)
			}
		})
	}
}

func TestLaunchProductionCapybaraRemainsOptional(t *testing.T) {
	d := c.Active().TownAnimals
	dir := t.TempDir()
	write := func(path string, sheet [2]int) {
		t.Helper()
		path = filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		im := image.NewNRGBA(image.Rect(0, 0, sheet[0], sheet[1]))
		for i := 3; i < len(im.Pix); i += 4 {
			im.Pix[i] = 255
		}
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var capy *c.YardLook
	var looks []c.YardLook
	for i, l := range d.Looks {
		if l.ID == "capybara" {
			capy = &d.Looks[i]
			continue
		}
		if l.Optional {
			continue
		}
		write(l.Asset, l.Sheet)
		for _, cl := range l.Clips {
			if cl.Asset != "" {
				write(cl.Asset, *cl.Sheet)
			}
		}
		looks = append(looks, l)
	}
	if len(looks) != 7 || capy == nil || !capy.Optional {
		t.Fatal("required legacy set or capybara optional flag changed")
	}
	looks = append(looks, *capy)
	write("shore.png", [2]int{16, 16})
	reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "shore.png", Width: 16, Height: 16}}}, TownAnimals: &c.TownAnimals{Looks: looks}}
	if err := checkLaunchContentArt(reg, dir); err != nil {
		t.Fatal("old pack stopped launching", err)
	}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.animal.capybara") {
		t.Fatal("author check must diagnose absent optional capybara", err)
	}
	write(capy.Asset, capy.Sheet)
	for _, cl := range capy.Clips {
		if cl.Asset != "" {
			write(cl.Asset, *cl.Sheet)
		}
	}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("complete synthetic capybara", err)
	}
	for id, cl := range capy.Clips {
		path, sz := capy.ClipSource(cl)
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
			t.Fatal(err)
		}
		if err := checkLaunchContentArt(reg, dir); err != nil {
			t.Fatal(id, "missing optional clip prevents launch", err)
		}
		if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.animal.capybara") {
			t.Fatal(id, "strict author check failed", err)
		}
		write(path, sz)
	}
}
