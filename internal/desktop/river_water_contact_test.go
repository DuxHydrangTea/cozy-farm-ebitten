package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestF8ShoreInkMatchesPhysicalMaskAcrossTileSeams(t *testing.T) {
	blocked := func(x, y int) bool {
		p := r.At(y/r.Tile, x/r.Tile)
		q := r.ShoreRows(p)
		return q[y%r.Tile]&(1<<(x%r.Tile)) != 0
	}
	clear, inside, edge := 0, 0, 0
	for row := 79; row <= 89; row++ {
		for col := 144; col <= 166; col++ {
			p := r.At(row, col)
			stamp := shoreStampFor(p)
			for y := range r.Tile {
				wash, line := stamp.inks(y)
				for x := range r.Tile {
					wx, wy := col*r.Tile+x, row*r.Tile+y
					bit := uint16(1) << x
					b := blocked(wx, wy)
					wantLine := b && (!blocked(wx-1, wy) || !blocked(wx+1, wy) || !blocked(wx, wy-1) || !blocked(wx, wy+1))
					if (line&bit != 0) != wantLine || (wash&bit != 0) != (b && !wantLine) {
						t.Fatalf("wrong F8 at %d,%d", wx, wy)
					}
					switch {
					case wantLine:
						edge++
					case b:
						inside++
					default:
						clear++
					}
				}
			}
		}
	}
	if clear == 0 || inside == 0 || edge == 0 {
		t.Fatal(clear, inside, edge)
	}
}
