package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"testing"
)

func TestF8ShoreProjectionAndCacheAtOddCameraOffsets(t *testing.T) {
	var size image.Point
	for y := 0; y <= 2*r.Tile; y++ {
		for x := 0; x <= 2*r.Tile; x++ {
			cam := riverCamera{x: 147*r.Tile*2 + x, y: 80*r.Tile*2 + y}
			visible := shoreVisibleBounds(cam, image.Pt(1280, 720))
			a := shoreOverlayBounds(visible)
			if !visible.In(a) || a.Min.X%r.Tile != 0 || a.Min.Y%r.Tile != 0 {
				t.Fatal(visible, a)
			}
			if size == (image.Point{}) {
				size = a.Size()
			} else if a.Size() != size {
				t.Fatal("camera jitter changed GPU cache dimensions", size, a.Size())
			}
			p := image.Pt(153*r.Tile+3, 85*r.Tile+6)
			sx, sy := shoreToLayer(p, a)
			if int(sx)+2*a.Min.X-cam.x != 2*p.X-cam.x || int(sy)+2*a.Min.Y-cam.y != 2*p.Y-cam.y {
				t.Fatal("contour not locked to world", cam, p)
			}
			if visible.Min.X*2 > cam.x || visible.Max.X*2 < cam.x+1280 || visible.Min.Y*2 > cam.y || visible.Max.Y*2 < cam.y+720 {
				t.Fatal("lost subpixel edge of view", cam, visible)
			}
		}
	}
}
func TestF8LakeReceivesExposedSegmentsNotArtPixels(t *testing.T) {
	area := image.Rect(141*r.Tile, 72*r.Tile, 171*r.Tile, 96*r.Tile)
	seen := map[[2]image.Point]bool{}
	diagonals, axis := 0, 0
	r.ShoreSegments(area, func(a, b image.Point) bool {
		if a == b || seen[[2]image.Point{a, b}] || seen[[2]image.Point{b, a}] {
			t.Fatalf("zero or duplicate stroke %v -> %v", a, b)
		}
		seen[[2]image.Point{a, b}] = true
		if a.X != b.X && a.Y != b.Y {
			diagonals++
		} else {
			axis++
		}
		return true
	})
	if diagonals == 0 || axis == 0 {
		t.Fatalf("expected actual diagonal bends and straight runs at the lake, got %d/%d", diagonals, axis)
	}
}
