package landground

import (
	"image"
	"testing"
)

func TestNeighborhoodAtlas(t *testing.T) {
	for mask := 0; mask < 512; mask++ {
		if mask&(1<<4) == 0 {
			continue
		}
		parts := Neighborhood(func(x, y int) bool { return mask&(1<<((y+1)*3+x+1)) != 0 })
		for i, p := range parts {
			if p.X%16 != i%2*8 || p.Y%16 != i/2*8 || !p.In(image.Rect(0, 0, 48, 80)) || p.X >= 32 && p.Y >= 48 {
				t.Fatal(mask, p)
			}
		}
	}
	for _, tc := range []struct {
		x, y int
		want image.Point
	}{{1, 1, image.Pt(0, 48)}, {0, -1, image.Pt(16, 0)}, {-1, 0, image.Pt(0, 16)}} {
		src := Neighborhood(func(x, y int) bool { return x != tc.x || y != tc.y })
		if src[0] != tc.want {
			t.Fatal(tc, src)
		}
	}
}
