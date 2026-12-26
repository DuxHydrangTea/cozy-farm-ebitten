package desktop

import (
	"os"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestRiverInventoryCopyShapesWithBundledNoto(t *testing.T) {
	f, err := os.Open("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	source, err := text.NewGoTextFaceSource(f)
	if err != nil {
		t.Fatal(err)
	}
	ui := &Game{font: source, riverMetrics: &riverTextMetrics{}}

	type labelStyle struct {
		label       string
		size, width float64
	}

	labels := []labelStyle{{riverInvQuickHint, 21, 455}}

	for _, tc := range []struct {
		direction            r.InventoryDirection
		bag, stored, confirm string
	}{
		{r.InventoryDeposit, "Túi: 12 sang 7", "Kho: 8 sang 13", "Xác nhận cất 5"},
		{r.InventoryWithdraw, "Túi: 12 sang 17", "Kho: 8 sang 3", "Xác nhận lấy 5"},
	} {
		bag, stored, confirm := riverInvTransferLabels(r.InventoryQuote{
			Direction: tc.direction, Amount: 5, Wood: 12, Stored: 8,
		})
		if bag != tc.bag || stored != tc.stored || confirm != tc.confirm {
			t.Fatalf("wrong before/after quantities or action: %q, %q, %q", bag, stored, confirm)
		}
		labels = append(labels, labelStyle{bag, 19, 297}, labelStyle{stored, 19, 297})
	}

	// The bag draws to a 1280x720 logical surface; 960x600 letterboxes it
	// at 75%. Check both the logical fit and smaller effective glyph sizes.
	for _, scale := range []float64{0.75, 1} {
		for _, l := range labels {
			size, widthLimit := l.size*scale, l.width*scale
			width := ui.measure(l.label, size)
			if width > widthLimit {
				t.Fatalf("at %.2fx, %q measures %.2f px, exceeds %.2f px", scale, l.label, width, widthLimit)
			}
			glyphs := text.AppendLazyGlyphs(nil, l.label, ui.labelFace(size), nil)
			if len(glyphs) == 0 {
				t.Fatalf("at %.2fx, %q produced no glyphs", scale, l.label)
			}
			for _, g := range glyphs {
				if g.GID == 0 {
					t.Fatalf("at %.2fx, missing glyph at byte %d in %q", scale, g.StartIndexInBytes, l.label)
				}
			}
			t.Logf("%.2fx %q: %.2f/%.2f px", scale, l.label, width, widthLimit)
		}
	}
}
