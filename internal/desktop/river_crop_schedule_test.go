package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestFarmCropTimingDistinguishesFirstAndNextCycles(t *testing.T) {
	for _, c := range []r.Crop{r.CropApple, r.CropCherry, r.CropPeach, r.CropPear} {
		if got := farmCropTiming(c); got != "Đủ ẩm: lứa đầu ~7,8 ngày · lứa sau ~3 ngày" {
			t.Errorf("%s: %s", c.Name(), got)
		}
	}
	if got := farmCropTiming(r.CropWheat); got != "Đủ ẩm: ~3 ngày · thu một vụ" {
		t.Fatal(got)
	}
	if got := farmCropTiming(r.CropTomato); got != "Đủ ẩm: ~3,5 ngày · thu một vụ" {
		t.Fatal(got)
	}
}
