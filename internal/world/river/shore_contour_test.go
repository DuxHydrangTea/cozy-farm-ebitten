package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"image"
	"math"
	"testing"
)

func TestMarchingShoreCasesAndSaddle(t *testing.T) {
	for mask := range 16 {
		f, n := marchCoast(image.Point{}, uint8(mask), 4)
		if (n == 0) != (mask == 0) || (n == 2) != (mask == 5 || mask == 10) {
			t.Fatal("bad topology", mask, n)
		}
		for i := range n {
			if f[i].area2() <= 0 {
				t.Fatal("not clockwise or collapsed", mask)
			}
			for j := 0; j < f[i].N; j++ {
				a, b := f[i].Points[j], f[i].Points[(j+1)%f[i].N]
				if a.X != b.X && a.Y != b.Y && abs(a.X-b.X) != abs(a.Y-b.Y) {
					t.Fatal("unstable contour angle", mask, a, b)
				}
			}
		}
	}
}

func TestShoreMeshContainsOnlyRealExposedEdges(t *testing.T) {
	g := currentCoast()
	all := image.Rect(0, 0, Cols*Tile, Rows*Tile)
	total, diags, maxLen, near, longNear := 0, 0, 0, 0, 0
	// A true boundary changes from blocked to free across its midpoint.
	// Avoid ambiguous equality at hinges using sub-pixel offsets.
	point := func(x, y float64) bool {
		if x < 0 || y < 0 || x >= Cols*Tile || y >= Rows*Tile {
			return false
		}
		return shoreShapeOverlap(At(int(y)/Tile, int(x)/Tile), x, y, x, y)
	}
	ShoreSegments(all, func(a, b image.Point) bool {
		total++
		dx, dy := b.X-a.X, b.Y-a.Y
		d := math.Hypot(float64(dx), float64(dy))
		if d == 0 {
			t.Fatal("empty edge")
		}
		midX, midY := (float64(a.X)+float64(b.X))/2, (float64(a.Y)+float64(b.Y))/2
		nx, ny := float64(-dy)/d*.1, float64(dx)/d*.1
		if point(midX+nx, midY+ny) == point(midX-nx, midY-ny) {
			t.Fatalf("internal edge %v-%v", a, b)
		}
		if dx != 0 && dy != 0 {
			diags++
			maxLen = max(maxLen, int(math.Round(d)))
			if midY >= 80*16 && midY <= 90*16 && midX >= 144*16 && midX <= 165*16 {
				near++
				if d >= 15 {
					longNear++
				}
			}
		}
		return true
	})
	if total != len(g.edges) || diags == 0 || near == 0 {
		t.Fatal("no real exposed slope or duplicate", total, len(g.edges), diags, near)
	}
	t.Logf("%d exposed segments, %d diagonal (longest %dpx), photo NW lake %d diagonals, %d >=15px, %d coarse fill pieces", total, diags, maxLen, near, longNear, len(g.faces))
}

func TestShoreViewportYieldOnceAndNoSteadyAlloc(t *testing.T) {
	box := image.Rect(147*Tile, 80*Tile, 169*Tile, 90*Tile)
	seen := map[[2]image.Point]bool{}
	ShoreSegments(box, func(a, b image.Point) bool {
		k := [2]image.Point{a, b}
		if seen[k] {
			t.Fatal("duplicate", k)
		}
		seen[k] = true
		return true
	})
	if len(seen) == 0 {
		t.Fatal("empty view")
	}
	for _, e := range currentCoast().edges {
		if box.Overlaps(e.bounds) && !seen[[2]image.Point{e.a, e.b}] {
			t.Fatalf("missing edge %v", e)
		}
	}
	if a := testing.AllocsPerRun(1000, func() {
		shoreShapeOverlap(At(81, 158), 2520.25, 1299.5, 2526.25, 1301.5)
		ShoreSegments(box, func(a, b image.Point) bool { return true })
	}); a != 0 {
		t.Fatal("steady heap", a)
	}
}
func BenchmarkAnalyticShoreBuild(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		makeCoastMesh(&rivercontent.Active().Terrain)
	}
}
func BenchmarkAnalyticShoreSweep(b *testing.B) {
	p := At(81, 158)
	currentCoast()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		shoreShapeOverlap(p, 2531.375, 1298.25, 2537.375, 1301.75)
	}
}
func BenchmarkAnalyticShoreVisibleEdges(b *testing.B) {
	box := image.Rect(140*Tile, 78*Tile, 170*Tile, 96*Tile)
	currentCoast()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ShoreSegments(box, func(a, b image.Point) bool { return true })
	}
}

func TestAnalyticInsetVariesWithoutChangingArt(t *testing.T) {
	base := rivercontent.Active().Terrain
	if base.Shore.Collision == nil {
		t.Fatal("shipped pack does not explicitly calibrate collision")
	}
	test := base
	test.Shore.Collision = &rivercontent.BankCollisionSpec{Profile: "straight_contour", InsetPixels: 0}
	p := At(81, 158)
	raster := ShoreRows(p)
	g := makeCoastMesh(&test)
	solid := func(mesh *coastMesh, x, y float64) bool {
		v := mesh.cells[p.ID()]
		for i := v.start; i < v.start+int(v.n); i++ {
			if mesh.faces[i].overlap(x, y, x, y) {
				return true
			}
		}
		return false
	}
	x, y := float64(p.Col*Tile+8), float64(p.Row*Tile+2)
	if solid(currentCoast(), x, y) || !solid(g, x, y) || raster != ShoreRows(p) {
		t.Fatal("collision-only tuning did not move the line independently of art")
	}
}
