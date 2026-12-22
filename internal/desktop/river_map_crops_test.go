package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverMapCropStatesAndNonColorLegend(t *testing.T) {
	for _, c := range []struct {
		name string
		p    r.Plot
		want riverMapCropStatus
	}{
		{"empty tilled", r.Plot{Moist: 100}, riverMapNoCrop},
		{"bare", r.Plot{Planted: true, Bare: true, Crop: r.CropWheat}, riverMapNoCrop},
		{"ripe always", r.Plot{Planted: true, Growth: 1, Moist: 0, Crop: r.CropWheat}, riverMapRipeCrop},
		{"first annual", r.Plot{Planted: true, Growth: .99999, Moist: 59.99, Crop: r.CropWheat}, riverMapDryCrop},
		{"threshold", r.Plot{Planted: true, Growth: .5, Moist: 60, Crop: r.CropTomato}, riverMapWetCrop},
		{"tall wet", r.Plot{Planted: true, Growth: .2, Moist: 100, Crop: r.CropPear}, riverMapWetCrop},
		{"next fruit slow", r.Plot{Planted: true, Growth: .8, Moist: 0, Crop: r.CropApple}, riverMapDryCrop},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := riverMapCropState(c.p); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
	var marks = map[box]bool{}
	for _, v := range []riverMapCropStatus{riverMapRipeCrop, riverMapDryCrop, riverMapWetCrop} {
		b := riverMapCropShape(v)
		if b.x < 0 || b.y < 0 || b.w < 2 || b.h < 2 || b.x+b.w > riverMapScale || b.y+b.h > riverMapScale || marks[b] {
			t.Fatalf("non-distinct or out-of-cell survey glyph: %+v", b)
		}
		marks[b] = true
	}
	if got := riverMapCropCaption(riverMapRipeCrop, 3); got != "Chín: 3" {
		t.Fatal(got)
	}
	if got := riverMapCropCaption(riverMapDryCrop, 0); got != "Cần tưới: 0" {
		t.Fatal(got)
	}
}
