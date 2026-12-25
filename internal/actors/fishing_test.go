package actors

import (
	"image"
	"image/color"
	"testing"
)

func TestFishingStripUsesAllNineCastAndEightReelFrames(t *testing.T) {
	body := image.NewRGBA(image.Rect(0, 0, pw, ph))
	rod := image.NewRGBA(image.Rect(0, 0, pw, 6*cell))
	for row := 0; row < 6; row++ {
		n := 9
		if row >= 3 {
			n = 8
		}
		for col := 0; col < n; col++ {
			a, b := fishingFrameRect(row+44, col), fishingFrameRect(row, col)
			body.Set(a.Min.X+32, a.Min.Y+41, color.White)
			rod.Set(b.Min.X+32, b.Min.Y+20, color.White)
		}
	}
	if !fishingStripValid(body, 44) || !fishingStripValid(rod, 0) {
		t.Fatal("authored strip rejected")
	}
	body.Set(8*cell+32, 44*cell+41, color.Transparent)
	if fishingStripValid(body, 44) {
		t.Fatal("missing ninth cast frame accepted")
	}
	if fishingStripValid(image.NewRGBA(image.Rect(0, 0, 576, 128)), 0) {
		t.Fatal("wrong-sized strip accepted")
	}
}
