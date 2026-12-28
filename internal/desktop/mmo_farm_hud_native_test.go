//go:build !js

package desktop

import (
	"math"
	"testing"
)

func mmoFarmHUDOverlaps(a, b box) bool {
	return a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}
func TestMMOFarmHUDLayoutAndFont(t *testing.T) {
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	u := &Game{font: face, riverMetrics: &riverTextMetrics{}}
	for _, town := range []bool{false, true} {
		labels := mmoFarmHUDLabels(town)
		boxes := []box{mmoFarmHUDTitle, mmoFarmHUDMetadata, mmoPersonalBagBox, mmoInventoryBox}
		for _, label := range labels {
			b := label.area
			if b.x < 0 || b.y < 0 || b.x+b.w > 1280 || b.y+b.h > mmoFarmHUDHeight {
				t.Fatal("shortcut outside header", label)
			}
			for _, old := range boxes {
				if mmoFarmHUDOverlaps(old, b) {
					t.Fatal("shortcut overlap", old, label)
				}
			}
			boxes = append(boxes, b)
			width := u.measure(label.text, label.size)
			effective := label.size * math.Min(1, float64(b.w)/width)
			if effective*.75 < 13 {
				t.Fatalf("label too small at width960: %q %.2fpt width %.2f", label.text, effective*.75, width)
			}
			if label.text == "F1 / R3 · Trợ giúp" && width > float64(b.w) {
				t.Fatal("F1 clipped")
			}
			t.Logf("%q width=%.1f logical size=%.1f physical960=%.1f", label.text, width, effective, effective*.75)
		}
		if len(labels) != 3+1+boolIntHUD(town) {
			t.Fatal("missing shortcuts", labels)
		}
	}
	// The current UI uses RGBA palettes; the opaque background makes text
	// independent of terrain. Test WCAG-style contrast of the existing colors.
	if dark.A != 255 || mint.A != 255 {
		t.Fatal("nonopaque HUD colors")
	}
	lum := func(c rgb) float64 {
		channel := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= .04045 {
				return x / 12.92
			}
			return math.Pow((x+.055)/1.055, 2.4)
		}
		return .2126*channel(c.R) + .7152*channel(c.G) + .0722*channel(c.B)
	}
	ratio := (lum(mint) + .05) / (lum(dark) + .05)
	if ratio < 4.5 {
		t.Fatalf("insufficient contrast %.2f", ratio)
	}
	t.Logf("mint/dark contrast %.2f", ratio)
	metadata := "qa_farmer_long_handle_2026_123456 · 2147483647 xu · V12 · rev 9999999"
	metadataWidth := u.measure(metadata, 21)
	metadataEffective := 21 * math.Min(1, float64(mmoFarmHUDMetadata.w)/metadataWidth)
	if metadataEffective*.75 < 13 {
		t.Fatalf("typical long metadata unreadable: %.2fpx", metadataEffective*.75)
	}
	t.Logf("long metadata width=%.1f physical960=%.1f", metadataWidth, metadataEffective*.75)
	contextLabels := mmoFarmContextLabels(true, "F · Nhận cần câu")
	if len(contextLabels) != 2 || mmoFarmHUDOverlaps(contextLabels[0].area, contextLabels[1].area) {
		t.Fatal("context boxes overlap")
	}
	for _, label := range contextLabels {
		b := label.area
		if b.y < mmoFarmHUDHeight || b.y+b.h > 626 || b.x < 0 || b.x+b.w > 1280 {
			t.Fatal("context bounds", label)
		}
		if u.measure(label.text, label.size) > float64(b.w-14) {
			t.Fatal("context label clipped", label)
		}
	}
}
func boolIntHUD(v bool) int {
	if v {
		return 1
	}
	return 0
}
