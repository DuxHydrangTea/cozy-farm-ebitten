package meadow

import (
	"image"
	"os"
	"testing"
)

func TestSprigsAreSparseSeasonalAndStationary(t *testing.T) {
	for season := 0; season < 4; season++ {
		n, grass, floral, marks := 0, 0, 0, 0
		Visit(0, image.Rect(0, 0, 1600, 1000), func(s Stamp) {
			k, fr, x, y := sprigAt(s, 0, season)
			c, f, xx, yy := sprigAt(s, 0, season)
			if k != c || fr != f || x != xx || y != yy || fr > 2 || x < -2 || x > 2 || y < -2 || y > 2 {
				t.Fatal("unstable sprig")
			}
			n++
			switch {
			case k < 0:
				marks++
			case k < 3:
				grass++
			default:
				floral++
			}
		})
		if grass*2 < n || marks*3 > n || marks*10 < n || floral*5 > n || (season >= 2 && floral > 0) || (season < 2 && floral == 0) {
			t.Fatal(season, n, marks, grass, floral)
		}
	}
}
func TestActualLocalGrassAndFlowerSource(t *testing.T) {
	p := os.Getenv("COZY_MEADOW_INSPECT")
	if p == "" {
		t.Skip("local licensed input only")
	}
	r := readSprigs(p)
	for k, row := range r {
		for i, im := range row {
			if im == nil {
				t.Fatalf("missing %s pose %d", sprigFiles[k], i)
			}
		}
	}
}
