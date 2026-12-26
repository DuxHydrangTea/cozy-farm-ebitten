package desktop

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/unicode/norm"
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

// Build a disposable cmap in memory, preserving the required precomposed
// glyphs, combining marks and printable Basic Latin except one. Do not alter or distribute the
// bundled font. This is a controlled coverage failure, not a corrupt font.
func riverFontWithoutGlyph(t *testing.T, missing rune) []byte {
	t.Helper()
	font, err := sfnt.Parse(webFont)
	if err != nil {
		t.Fatal(err)
	}
	required := map[rune]bool{}
	for _, ch := range riverVietnameseGlyphs + norm.NFD.String(riverVietnameseGlyphs) {
		if ch != missing {
			required[ch] = true
		}
	}
	runes := make([]rune, 0, len(required))
	for ch := range required {
		runes = append(runes, ch)
	}
	slices.Sort(runes)
	// A Unicode full-repertoire format 12 cmap, one singleton group per rune.
	cmap := make([]byte, 12+16+12*len(runes))
	be := binary.BigEndian
	be.PutUint16(cmap[2:], 1)
	be.PutUint16(cmap[4:], 3)
	be.PutUint16(cmap[6:], 10)
	be.PutUint32(cmap[8:], 12)
	be.PutUint16(cmap[12:], 12)
	be.PutUint32(cmap[16:], uint32(len(cmap)-12))
	be.PutUint32(cmap[24:], uint32(len(runes)))
	for i, ch := range runes {
		glyph, err := font.GlyphIndex(nil, ch)
		if err != nil || glyph == 0 {
			t.Fatalf("original font missing %U: %v", ch, err)
		}
		p := cmap[28+i*12:]
		be.PutUint32(p, uint32(ch))
		be.PutUint32(p[4:], uint32(ch))
		be.PutUint32(p[8:], uint32(glyph))
	}
	data := bytes.Clone(webFont)
	for i := 0; i < int(be.Uint16(data[4:])); i++ {
		entry := data[12+i*16:]
		if string(entry[:4]) != "cmap" {
			continue
		}
		at, size := int(be.Uint32(entry[8:])), int(be.Uint32(entry[12:]))
		if len(cmap) > size {
			t.Fatal("test cmap does not fit")
		}
		copy(data[at:at+size], cmap)
		return data
	}
	t.Fatal("missing cmap table")
	return nil
}

func TestRiverVietnameseCombiningCoverage(t *testing.T) {
	const marks = "\u0300\u0301\u0303\u0309\u0323\u0302\u0306\u031B"
	sample := "Đến ô viền sáng ở bờ khô · Quay mặt về phía nước · ẮẰẲẴẶ ẤẦẨẪẬ ỚỜỞỠỢ ỨỪỬỮỰ"
	nfd := norm.NFD.String(sample)
	if nfd == sample {
		t.Fatal("sample must exercise decomposed text")
	}
	font, err := sfnt.Parse(webFont)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range sample + nfd {
		if glyph, err := font.GlyphIndex(nil, ch); err != nil || glyph == 0 {
			t.Fatalf("font missing %U", ch)
		}
	}
	for _, mark := range marks {
		t.Run(fmt.Sprintf("%04X", mark), func(t *testing.T) {
			if !strings.ContainsRune(riverVietnameseGlyphs, mark) || !strings.ContainsRune(nfd, mark) {
				t.Fatalf("coverage or sample omits %U", mark)
			}
			assertRiverGlyphFallback(t, mark)
		})
	}
}

func assertRiverGlyphFallback(t *testing.T, missing rune) {
	t.Helper()
	bad := riverFontWithoutGlyph(t, missing)
	parsed, err := sfnt.Parse(bad)
	if err != nil {
		t.Fatal("test font must parse", err)
	}
	for _, ch := range riverVietnameseGlyphs {
		g, err := parsed.GlyphIndex(nil, ch)
		if err != nil || (g == 0) != (ch == missing) {
			t.Fatalf("missing glyphs must be exactly %U, found %U=%d %v", missing, ch, g, err)
		}
	}
	if face, err := riverVietnameseFace(bad); face != nil || err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%U", missing)) {
		t.Fatal("preferred font missing required glyph was not rejected", err)
	}
	if face, err := chooseRiverDesktopFace(bad, webFont); face == nil || err != nil {
		t.Fatal("valid fallback not selected", err)
	}
	if face, err := chooseRiverDesktopFace(bad, nil); face != nil || err == nil {
		t.Fatal("incomplete preferred font bypassed fallback validation", err)
	}
}

func TestRiverPrintableBasicLatinCoverage(t *testing.T) {
	font, err := sfnt.Parse(webFont)
	if err != nil {
		t.Fatal(err)
	}
	for ch := rune(0x20); ch <= 0x7e; ch++ {
		if !strings.ContainsRune(riverVietnameseGlyphs, ch) {
			t.Fatalf("coverage omits %U", ch)
		}
		if g, err := font.GlyphIndex(nil, ch); err != nil || g == 0 {
			t.Fatalf("font missing %U", ch)
		}
	}
	for _, ch := range "Aa0!~" {
		t.Run(fmt.Sprintf("%04X", ch), func(t *testing.T) {
			assertRiverGlyphFallback(t, ch)
		})
	}
}
