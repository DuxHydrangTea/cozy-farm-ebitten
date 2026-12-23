package rivercontent

import (
	"strings"
	"testing"
)

func TestTreeRootCannotEscapeReservation(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range [][4]int{{-12, 0, -7, 3}, {0, -13, 3, -7}, {1, 1, 1, 5}, {-4, -3, 11, 3}} {
		d := r.Trees
		d.Types = append([]TreeSpec(nil), d.Types...)
		d.Types[0].Root = root
		if err := validateTrees(&d); err == nil || !strings.Contains(err.Error(), "16px reservation") {
			t.Fatalf("outside broad phase %v: %v", root, err)
		}
	}
}
func TestShippedGroveMatchesAllHistoricPositions(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	for row := 0; row < 128; row++ {
		for col := 0; col < 200; col++ {
			seed := uint32(row*200 + col + 721)
			seed ^= seed >> 16
			seed *= 0x7feb352d
			seed ^= seed >> 15
			seed *= 0x846ca68b
			seed ^= seed >> 16
			for _, base := range []string{"oak", "birch", "spruce"} {
				before, ok := LegacyTree(base, col, row, seed)
				cur, exists := r.Trees.Choose(base, col, row, seed)
				if !ok || !exists || cur.ID != before.ID || cur.Root != before.Root || cur.Sprite != before.Sprite || cur.DrawShift != before.DrawShift {
					t.Fatalf("diverged %s %d,%d: %v => %v", base, col, row, before, cur)
				}
			}
		}
	}
}
