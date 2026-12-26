package pasture

import (
	"slices"
	"testing"
)

func newGrid(w, h int) Grid {
	g := Grid{Width: w, Height: h, Tiles: make([]Tile, w*h)}
	for i := range g.Tiles {
		g.Tiles[i].Usable = true
	}
	return g
}
func set(g Grid, x, y int, b Boundary, access bool) {
	g.Tiles[g.at(x, y)] = Tile{Boundary: b, GateAccess: access}
}
func rect(g Grid, x0, y0, x1, y1 int) {
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if x == x0 || x == x1 || y == y0 || y == y1 {
				set(g, x, y, Fence, false)
			}
		}
	}
	set(g, x0+2, y0, Gate, true)
}
func allReach(g Grid) []Reach {
	m := make([]Reach, len(g.Tiles))
	for i, t := range g.Tiles {
		if t.Boundary == Open {
			m[i] = Reach{Safe: true, Anchor: true, Edges: North | East | South | West}
		}
	}
	return m
}
func TestRectangleExactCapacity(t *testing.T) {
	g := newGrid(16, 16)
	rect(g, 2, 2, 9, 9) // 36 inner cells
	seed := g.at(5, 5)
	r := Analyze(g, []int{seed})[0]
	if r.Reason != Ready || len(r.Cells) != 36 || len(r.Gates) != 1 {
		t.Fatalf("region %+v", r)
	}
	for _, tc := range []struct{ density, level, want int }{{4, 1, 4}, {4, 2, 8}, {4, 3, 9}, {6, 1, 4}, {6, 2, 6}, {6, 3, 6}} {
		c := Evaluate(g, r, seed, allReach(g), tc.density, tc.level, 4)
		if c.Reason != Ready || len(c.Usable) != 36 || c.Actual != tc.want {
			t.Fatalf("tc %+v => %+v", tc, c)
		}
		for i, p := range c.Anchors {
			for _, a := range c.Anchors[:i] {
				dx, dy := p%g.Width-a%g.Width, p/g.Width-a/g.Width
				if dx*dx+dy*dy < 4 {
					t.Fatal("overlapping anchors")
				}
			}
		}
	}
}
func TestInvalidTopology(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(Grid)
		seeds  int
		want   Reason
	}{
		{"gap", func(g Grid) { set(g, 2, 5, Open, false) }, 1, OpenBoundary},
		{"diagonal only gap", func(g Grid) { set(g, 2, 2, Open, false) }, 1, DiagonalGap},
		{"gate not accessible", func(g Grid) { set(g, 4, 2, Gate, false) }, 1, NoGate},
		{"gate unsupported", func(g Grid) { set(g, 3, 2, Open, false) }, 1, OpenBoundary},
		{"gate at corner", func(g Grid) { set(g, 4, 2, Fence, false); set(g, 2, 2, Gate, true) }, 1, DiagonalGap},
		{"adjacent gates", func(g Grid) { set(g, 5, 2, Gate, true) }, 1, OpenBoundary},
		{"same component", func(g Grid) {}, 2, SharedRegion},
		{"standard footprint", func(g Grid) { g.Tiles[g.at(8, 8)].StandardFootprint = true }, 1, StandardConflict},
		{"protected tile", func(g Grid) { g.Tiles[g.at(8, 8)].Protected = true }, 1, ProtectedConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGrid(16, 16)
			rect(g, 2, 2, 9, 9)
			tc.modify(g)
			seeds := []int{g.at(5, 5)}
			if tc.seeds == 2 {
				seeds = append(seeds, g.at(6, 6))
			}
			for _, r := range Analyze(g, seeds) {
				if r.Reason != tc.want {
					t.Fatalf("want %v, got %+v", tc.want, r)
				}
				if r.Reason == OpenBoundary && len(r.Cells) != 0 {
					t.Fatal("unbounded invalid preview")
				}
			}
		})
	}
}
func TestDistinctPensAndSeedOrder(t *testing.T) {
	g := newGrid(24, 16)
	rect(g, 2, 2, 9, 9)
	rect(g, 13, 2, 20, 9)
	a, b := g.at(5, 5), g.at(16, 5)
	r := Analyze(g, []int{a, b})
	swapped := Analyze(g, []int{b, a})
	if !slices.Equal(r[0].Cells, swapped[1].Cells) || !slices.Equal(r[1].Cells, swapped[0].Cells) {
		t.Fatal("seed-order dependent output")
	}
	for _, p := range r[0].Cells {
		if slices.Contains(r[1].Cells, p) {
			t.Fatal("double counted area")
		}
	}
	for _, v := range r {
		if v.Reason != Ready || len(v.Cells) != 36 {
			t.Fatalf("invalid pen %+v", v)
		}
	}
}
func TestObstaclesNotWallsAndExcludedLane(t *testing.T) {
	g := newGrid(16, 16)
	rect(g, 2, 2, 9, 9)
	seed := g.at(5, 5)
	m := allReach(g)
	for y := 3; y <= 8; y++ {
		p := g.at(6, y)
		g.Tiles[p].Usable = false
		m[p] = Reach{}
	}
	// A service lane is reachable but excluded.
	g.Tiles[seed].Usable = false
	r := Analyze(g, []int{seed})[0]
	if r.Reason != Ready || len(r.Cells) != 36 {
		t.Fatal("obstacle unexpectedly became topology wall")
	}
	c := Evaluate(g, r, seed, m, 4, 3, 4)
	if len(c.Usable) != 17 || len(c.Excluded) != 19 || c.Actual != 4 {
		t.Fatalf("bad reachable count %+v", c)
	}
	// Removing a real fence cannot be disguised by filling the opening with scenery.
	g.Tiles[g.at(2, 5)] = Tile{Usable: false}
	m[g.at(2, 5)] = Reach{}
	if got := Analyze(g, []int{seed})[0].Reason; got != OpenBoundary {
		t.Fatalf("scenery sealed opening: %v", got)
	}
}
func TestSweptEdgesMustBeBidirectional(t *testing.T) {
	g := newGrid(12, 12)
	rect(g, 2, 2, 9, 9)
	r := Analyze(g, []int{g.at(5, 5)})[0]
	m := allReach(g)
	seed := g.at(5, 5)
	m[seed].Edges = East
	m[g.at(6, 5)].Edges &^= West
	c := Evaluate(g, r, seed, m, 4, 3, 4)
	if len(c.Usable) != 1 || c.Actual != 0 {
		t.Fatalf("accepted one-way sweep %+v", c)
	}
	m[seed].Safe = false
	if got := Evaluate(g, r, seed, m, 4, 3, 4); got.Reason != NoSafePath || got.Actual != 0 {
		t.Fatalf("unsafe seed %+v", got)
	}
}
func TestConcaveAndPartition(t *testing.T) {
	g := newGrid(20, 20)
	// L-shape outer boundary (2,2)..(12,12) minus its lower-right quadrant.
	for x := 2; x <= 12; x++ {
		set(g, x, 2, Fence, false)
	}
	for y := 2; y <= 12; y++ {
		set(g, 2, y, Fence, false)
	}
	for y := 2; y <= 7; y++ {
		set(g, 12, y, Fence, false)
	}
	for x := 7; x <= 12; x++ {
		set(g, x, 7, Fence, false)
	}
	for y := 7; y <= 12; y++ {
		set(g, 7, y, Fence, false)
	}
	for x := 2; x <= 7; x++ {
		set(g, x, 12, Fence, false)
	}
	set(g, 4, 2, Gate, true)
	r := Analyze(g, []int{g.at(4, 5)})[0]
	if r.Reason != Ready || len(r.Cells) != 56 {
		t.Fatalf("L shape incorrect %+v", r)
	}
	if slices.Contains(r.Cells, g.at(10, 10)) {
		t.Fatal("counted outside bounding box")
	}
	// Partition at x=5 (straight contiguous fence). The left region has access
	// via the original gate; right region must independently have its own gate.
	for y := 3; y <= 11; y++ {
		set(g, 5, y, Fence, false)
	}
	a, b := Analyze(g, []int{g.at(4, 5), g.at(6, 5)})[0], Analyze(g, []int{g.at(4, 5), g.at(6, 5)})[1]
	// Gate at x4 is still supported along horizontal wall; x5 T below
	// support is not adjacent to gate itself.
	if a.Reason != Ready || b.Reason != NoGate {
		t.Fatalf("partition results %v %v", a.Reason, b.Reason)
	}
}
func TestOversizeAndBadInput(t *testing.T) {
	g := newGrid(200, 128)
	rect(g, 5, 5, 70, 40)
	r := Analyze(g, []int{g.at(10, 10)})[0]
	if r.Reason != TooLarge || len(r.Cells) != 0 {
		t.Fatalf("oversize %+v", r)
	}
	bad := Grid{Width: 200, Height: 128, Tiles: []Tile{}}
	if got := Analyze(bad, []int{0})[0]; got.Reason != BadInput {
		t.Fatalf("invalid grid %+v", got)
	}
	if got := Analyze(g, []int{-1, g.at(5, 5), MaxCells}); got[0].Reason != BadInput || got[1].Reason != SeedBlocked || got[2].Reason != BadInput {
		t.Fatalf("invalid seeds %+v", got)
	}
}
func TestReadOnlyAndAnchorCap(t *testing.T) {
	g := newGrid(22, 22)
	rect(g, 2, 2, 19, 19)
	before := slices.Clone(g.Tiles)
	seed := g.at(5, 5)
	m := allReach(g)
	original := slices.Clone(m)
	for i := 0; i < 2; i++ {
		r := Analyze(g, []int{seed})[0]
		c := Evaluate(g, r, seed, m, 4, 3, 4)
		if c.Actual != 12 || len(c.Anchors) != 12 || len(c.Usable) != 256 {
			t.Fatalf("bad cap %+v", c)
		}
	}
	if !slices.Equal(g.Tiles, before) || !slices.Equal(m, original) {
		t.Fatal("preview mutated input")
	}
}
func BenchmarkTwelveRegions(b *testing.B) {
	g := newGrid(200, 128)
	var seeds []int
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			left, top := 4+x*30, 4+y*30
			rect(g, left, top, left+12, top+12)
			seeds = append(seeds, g.at(left+4, top+4))
		}
	}
	m := allReach(g)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for j, r := range Analyze(g, seeds) {
			if c := Evaluate(g, r, seeds[j], m, 6, 3, 4); c.Actual != 12 {
				b.Fatal(c.Actual)
			}
		}
	}
}

func TestOpenGapHintBoundedAndNearSeed(t *testing.T) {
	g := newGrid(200, 128)
	rect(g, 2, 2, 9, 9)
	set(g, 2, 5, Open, false)
	seed := g.at(5, 5)
	for y := 70; y < 110; y += 4 {
		for x := 100; x < 190; x += 4 {
			set(g, x-1, y, Fence, false)
			set(g, x+1, y, Fence, false)
		}
	}
	r := Analyze(g, []int{seed})[0]
	if r.Reason != OpenBoundary || len(r.Cells) != 0 || len(r.Gaps) > 16 || !slices.Contains(r.Gaps, g.at(2, 5)) {
		t.Fatalf("wrong bounded gap hint %+v", r)
	}
	for _, p := range r.Gaps {
		dx, dy := p%g.Width-5, p/g.Width-5
		if dx*dx+dy*dy > 48*48 {
			t.Fatal("highlighted remote fence")
		}
	}
}

func TestNestedHoleAndGateNetwork(t *testing.T) {
	g := newGrid(20, 20)
	rect(g, 2, 2, 15, 15)
	rect(g, 5, 5, 10, 10)
	outer, inner := g.at(4, 4), g.at(7, 7)
	results := Analyze(g, []int{outer, inner})
	if results[0].Reason != Ready || results[1].Reason != Ready || len(results[0].Cells) != 108 || len(results[1].Cells) != 16 {
		t.Fatalf("nested region leak or duplicate count: %+v", results)
	}
	for _, p := range results[0].Cells {
		if slices.Contains(results[1].Cells, p) {
			t.Fatal("double-counted nested hole")
		}
	}
	// A gate between two enclosed regions alone is not public access.
	set(g, 4, 2, Gate, false)
	results = Analyze(g, []int{outer, inner})
	for _, r := range results {
		if r.Reason != NoGate {
			t.Fatalf("sealed gate network accepted %+v", r)
		}
	}
	// Restore exterior witness but remove inner gate witness: only outer pen.
	set(g, 4, 2, Gate, true)
	set(g, 7, 5, Gate, false)
	results = Analyze(g, []int{outer, inner})
	if results[0].Reason != Ready || results[1].Reason != NoGate {
		t.Fatalf("inaccessible inner gate accepted %+v", results)
	}
}
func TestAnchorBottleneckIndependentOfArea(t *testing.T) {
	g := newGrid(16, 16)
	rect(g, 2, 2, 9, 9)
	seed := g.at(5, 5)
	r := Analyze(g, []int{seed})[0]
	m := allReach(g)
	for i := range m {
		m[i].Anchor = false
	}
	for _, p := range []int{g.at(3, 3), g.at(5, 3), g.at(7, 3)} {
		m[p].Anchor = true
	}
	c := Evaluate(g, r, seed, m, 4, 3, 4)
	if len(c.Usable) != 36 || c.AreaCapacity != 9 || c.AnchorCapacity != 3 || c.Actual != 3 {
		t.Fatalf("area overrode anchor bottleneck %+v", c)
	}
}

func TestLargeIrregularPastureAnchorsCoverBothArms(t *testing.T) {
	g := newGrid(48, 48)
	// Two broad lobes joined at the elbow. A row-major packing puts
	// nearly every animal against the northern edge.
	var cells []int
	for y := 4; y <= 32; y++ {
		for x := 4; x <= 34; x++ {
			if y <= 14 || x <= 18 {
				cells = append(cells, g.at(x, y))
			}
		}
	}
	region := Region{Reason: Ready, Cells: cells}
	m := allReach(g)
	c := Evaluate(g, region, g.at(5, 5), m, 6, 3, 4)
	if c.Actual != 12 || len(c.Anchors) != 12 {
		t.Fatalf("unexpected large pasture capacity %+v", c)
	}
	for _, prefix := range []int{4, 8, 12} {
		minY, maxY, minX, maxX := 48, -1, 48, -1
		for _, p := range c.Anchors[:prefix] {
			minY = min(minY, p/g.Width)
			maxY = max(maxY, p/g.Width)
			minX = min(minX, p%g.Width)
			maxX = max(maxX, p%g.Width)
		}
		if maxY-minY < 20 || maxX-minX < 20 {
			t.Fatalf("%d animals clustered: x=%d..%d y=%d..%d", prefix, minX, maxX, minY, maxY)
		}
	}
	for i, p := range c.Anchors {
		for _, q := range c.Anchors[:i] {
			if tileDistanceSquared(p, q, g.Width) < 4 {
				t.Fatal("spacing violated")
			}
		}
	}
	reversed := slices.Clone(cells)
	slices.Reverse(reversed)
	again := Evaluate(g, Region{Reason: Ready, Cells: reversed}, g.at(5, 5), m, 6, 3, 4)
	if !slices.Equal(c.Anchors, again.Anchors) {
		t.Fatal("candidate order changed result")
	}
}
func TestAnchorPackingFallbackDoesNotReduceOldCapacity(t *testing.T) {
	// Center-first can strand both ends in a short corridor. The former
	// first-row packing fits two, so the fallback must retain both.
	candidates := []int{0, 2, 4}
	if n := len(farthestAnchors(candidates, 8, 9)); n != 1 {
		t.Fatalf("expected adversarial center packing, got %d", n)
	}
	got := distributedAnchors(candidates, 8, 9)
	if !slices.Equal(got, []int{0, 4}) {
		t.Fatalf("fallback lost old count: %v", got)
	}
}
func TestDistributedAnchorsNeverWorseThanLegacy(t *testing.T) {
	g := newGrid(33, 33)
	// Fixed deterministic stress masks include fragmented allowed anchors.
	for seed := 1; seed <= 128; seed++ {
		var candidate []int
		x := uint32(seed)
		for p := 0; p < len(g.Tiles); p++ {
			x = x*1664525 + 1013904223
			if x%13 == 0 {
				candidate = append(candidate, p)
			}
		}
		for _, space := range []int{4, 9, 16, 25, 64} {
			old := rowMajorAnchors(candidate, g.Width, space)
			got := distributedAnchors(candidate, g.Width, space)
			if len(got) < len(old) || len(got) > MaxAnimals {
				t.Fatalf("seed %d spacing %d old=%d new=%d", seed, space, len(old), len(got))
			}
			for i, p := range got {
				if !slices.Contains(candidate, p) {
					t.Fatal("unverified candidate")
				}
				for _, q := range got[:i] {
					if tileDistanceSquared(p, q, g.Width) < space {
						t.Fatal("invalid separation")
					}
				}
			}
		}
	}
}
