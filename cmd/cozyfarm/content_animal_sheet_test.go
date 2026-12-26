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
			legacy := c.Active().TownAnimals.Looks
			if len(legacy) != 7 {
				t.Fatal("update legacy witness")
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
