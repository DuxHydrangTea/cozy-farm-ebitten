package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverCropReviewIncludesEveryCropInFivePlots(t *testing.T) {
	checked := map[r.Crop]bool{}
	pages := (len(r.Crops()) + riverReviewRows - 1) / riverReviewRows
	for page := 1; page <= pages; page++ {
		s := r.New()
		p := riverCropReview{page: page}
		if err := p.plant(s); err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		for i, crop := range p.rows {
			if checked[crop] {
				t.Fatalf("crop repeated: %s", crop.Name())
			}
			checked[crop] = true
			for j, growth := range riverReviewGrowth {
				q := p.cell(i, j)
				got := s.Fields[q.ID()]
				if s.Index(q) >= 0 || !got.Planted || got.Crop != crop || got.Growth != growth {
					t.Fatalf("page %d tile %v, got %+v", page, q, got)
				}
			}
		}
	}
	if len(checked) != len(r.Crops()) {
		t.Fatalf("got %d crop rows, want %d", len(checked), len(r.Crops()))
	}
}

func TestRiverCropPickerDoesNotClickThrough(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, tool: r.Sow, moving: -1}
	in := riverInput{}
	if over, _ := g.routeMouse(&in, 120, 118, true, true, false); !over || in.use {
		t.Fatal("picker button press leaked to field")
	}
	if over, cmd := g.routeMouse(&in, 120, 118, false, false, true); !over || cmd != rhCrop || in.use {
		t.Fatal("picker button release leaked to field")
	}
	g.openCropPicker()
	if !g.cropPicker || g.s.SelectedCrop != r.CropWheat || g.cropFocus != 0 {
		t.Fatal("picker opened with wrong selection")
	}
	for i := range r.Crops() {
		a := riverCropBox(i)
		if !a.contains(a.x+5, a.y+5) || a.y+a.h >= 565 {
			t.Fatalf("slot %d outside picker: %+v", i, a)
		}
		if i > 0 && riverCropBox(i-1).contains(a.x+5, a.y+5) {
			t.Fatalf("slot %d overlaps last slot", i)
		}
	}
}
