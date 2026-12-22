package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverMapCropStatus uint8

const (
	riverMapNoCrop riverMapCropStatus = iota
	riverMapRipeCrop
	riverMapDryCrop
	riverMapWetCrop
)

var riverMapCropLegend = [...]struct {
	name string
	ink  rgb
}{
	{},
	{"Chín", rgb{255, 213, 93, 255}},
	{"Cần tưới", rgb{183, 236, 255, 255}},
	{"Đang lớn, đủ ẩm", rgb{213, 239, 130, 255}},
}

func riverMapCropState(p r.Plot) riverMapCropStatus {
	if !p.Planted || p.Bare || !p.Crop.Valid() {
		return riverMapNoCrop
	}
	if p.Growth >= 1 {
		return riverMapRipeCrop
	}
	if r.GrowthRate(p.Moist) < 1 {
		return riverMapDryCrop
	}
	return riverMapWetCrop
}

// Shape offsets are measured in the four survey pixels of a cell, not
// world tile size. The legend draws the same marks at double that size.
func riverMapCropShape(status riverMapCropStatus) box {
	switch status {
	case riverMapRipeCrop:
		return box{0, 0, 4, 4}
	case riverMapDryCrop:
		return box{0, 1, 4, 2}
	case riverMapWetCrop:
		return box{1, 1, 2, 2}
	default:
		return box{}
	}
}

func drawRiverMapCrop(dst *e.Image, x, y, scale float64, status riverMapCropStatus) {
	if status == riverMapNoCrop {
		return
	}
	s := riverMapCropShape(status)
	fill(dst, x+float64(s.x)*scale, y+float64(s.y)*scale,
		float64(s.w)*scale, float64(s.h)*scale, riverMapCropLegend[status].ink)
}

func riverMapCropCaption(status riverMapCropStatus, count int) string {
	return fmt.Sprintf("%s: %d", riverMapCropLegend[status].name, count)
}
