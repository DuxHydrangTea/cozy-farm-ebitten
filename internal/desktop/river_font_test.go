package desktop

import (
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestRiverDesktopFontSelection(t *testing.T) {
	for _, tc := range []struct {
		name                string
		preferred, fallback []byte
		fail                bool
	}{
		{"missing-system", nil, webFont, false},
		{"corrupt-system", []byte("not a font"), webFont, false},
		{"incomplete-system", goregular.TTF, webFont, false},
		{"valid-system-with-invalid-fallback", webFont, []byte("not a font"), false},
		{"corrupt-both", []byte("not a font"), []byte("broken"), true},
		{"missing-embedded", nil, nil, true},
		{"incomplete-system-and-embedded", goregular.TTF, goregular.TTF, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			face, err := chooseRiverDesktopFace(tc.preferred, tc.fallback)
			if tc.fail {
				if face != nil || err == nil || !strings.Contains(err.Error(), "invalid embedded Noto Sans") {
					t.Fatal(face, err)
				}
			} else if face == nil || err != nil {
				t.Fatal(face, err)
			}
		})
	}
	if _, err := riverSessionFace([]byte("broken explicit font")); err == nil {
		t.Fatal("explicit font silently changed")
	}
	if _, err := riverSessionFace(webFont); err != nil {
		t.Fatal(err)
	}
	if _, err := riverSessionFace(nil); err != nil {
		t.Fatal(err)
	}
}

func TestRiverDesktopFontFishingCaptions(t *testing.T) {
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, scene := range []string{"fishing-guide-approach", "fishing-guide-water-edge", "fishing-guide-ready", "fishing-guide-equipped", "fishing-town-reel-mid", "fishing-farm-layout-f8"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			b, visible := g.fishingHUDBounds()
			if !visible {
				t.Fatal("missing HUD")
			}
			var caption string
			fontSize, minimum := 22., 16.
			if b == fishReelHUD {
				caption = fishingReelCaption(g.fishQAView())
				fontSize, minimum = fishReelTextSize, 17.
			} else {
				spot, ok := g.fishingGuideSpot(g.fishingStatus())
				if !ok {
					t.Fatal("missing guide spot")
				}
				_, rod := g.fishingStatus()
				caption, _ = g.fishingGuideCaption(spot, rod)
			}
			for _, scale := range []float64{.75, 1} {
				if actual := fontSize * min(1., float64(b.w-32)/g.ui.measure(caption, fontSize)) * scale; actual < minimum {
					t.Fatal("caption too small", caption, actual, scale)
				}
			}
		})
	}
}
