package landground

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestSourceFootprintsAndConnections(t *testing.T) {
	for a := world.Farm; a <= world.Town; a++ {
		boxes := RoadBoxes(a)
		n := 11
		if a == world.Town {
			n = 10
		}
		if len(boxes) != n {
			t.Fatal(a, len(boxes))
		}
		g := roadGrid(a)
		found := func(p world.Vec) bool { return g.road(int(p.X)/Tile, int(p.Y)/Tile) }
		if a == world.Farm {
			for _, p := range []world.Vec{{X: 248, Y: 326}, {X: 1310, Y: 393}, world.GateFarm, {X: 287, Y: 620}, {X: 960, Y: 695}, {X: 600, Y: 774}, world.PenPos(2).Add(world.Vec{Y: 196})} {
				if !found(p) {
					t.Fatal("disconnected Farm visual anchor", p)
				}
			}
			if found(world.Vec{X: 675, Y: 597}) {
				t.Fatal("road intrudes into field")
			}
		} else {
			for _, p := range world.Stalls {
				if !found(p.Add(world.Vec{Y: 22})) {
					t.Fatal("Town stall disconnected", p)
				}
			}
			if !found(world.GateTown) || !found(world.FestivalPos) {
				t.Fatal("live gate/bulletin atlas missing")
			}
		}
		if g.road(-1, 3) || g.road(cols, 3) || g.road(3, rows) || g.road(3, -1) {
			t.Fatal("out of world")
		}
	}
}
func TestExactSeasonalAtlasQuarterSemantics(t *testing.T) {
	var g grid
	c, r := 25, 24
	g[r][c] = true
	assert := func(qx, qy, sx, sy int) {
		t.Helper()
		if q := g.quarter(c, r, qx, qy); q != image.Rect(sx, sy, sx+8, sy+8) {
			t.Fatal(q, sx, sy)
		}
	}
	assert(0, 0, 0, 80)
	assert(1, 0, 40, 80)
	assert(0, 1, 0, 120)
	assert(1, 1, 40, 120)
	g[r-1][c] = true
	assert(0, 0, 0, 96)
	g[r][c-1] = true
	assert(0, 0, 16, 144)
	g[r-1][c-1] = true
	assert(0, 0, 16, 96)
	g[r][c+1] = true
	assert(1, 0, 8, 144)
	g[r+1][c] = true
	assert(0, 1, 16, 136)
	assert(1, 1, 8, 136)
}
func TestNativePavementAndBasinNoStretchOrOutsideSampling(t *testing.T) {
	if p := FarmGatePave(); p != (Box{1407, 507, 86, 26}) {
		t.Fatal(p)
	}
	q := Pavement(FarmGatePave())
	if q[0] != (Stamp{image.Rect(31, 27, 32, 32), image.Rect(1407, 507, 1408, 512)}) {
		t.Fatal(q[0])
	}
	if f := FountainPave(); f != (Box{792, 451, 34, 17}) {
		t.Fatal(f)
	}
	for _, b := range []Box{FarmGatePave(), FountainPave(), TownLanePave(), {1580, 988, 80, 80}} {
		cells := Pavement(b)
		area := 0
		for _, s := range cells {
			if !s.Src.In(image.Rect(0, 0, 32, 32)) || s.Src.Size() != s.Dst.Size() {
				t.Fatal(s)
			}
			area += s.Dst.Dx() * s.Dst.Dy()
		}
		assert := b.rect().Intersect(viewport)
		if area != assert.Dx()*assert.Dy() {
			t.Fatal(area, assert)
		}
	}
	b := FountainBasin()
	if len(b) != 25 || b[3] != (Stamp{image.Rect(16, 0, 18, 16), image.Rect(824, 384, 826, 400)}) || b[24].Dst != image.Rect(826, 434, 842, 450) {
		t.Fatal(b[3], b[24])
	}
	area := 0
	for _, s := range b {
		if s.Src.Size() != s.Dst.Size() || !s.Src.In(image.Rect(0, 0, 48, 48)) {
			t.Fatal(s)
		}
		area += s.Dst.Dx() * s.Dst.Dy()
	}
	if area != 66*66 {
		t.Fatal(area)
	}
}
func solid(w, h int, c color.NRGBA) *image.NRGBA {
	p := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(p, p.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return p
}
func TestOptionalEdgeValidationAndNoArtPixelsWritten(t *testing.T) {
	green, tan := color.NRGBA{G: 130, A: 255}, color.NRGBA{R: 180, G: 120, A: 255}
	atlas := solid(256, 160, tan)
	grass := solid(16, 16, green)
	path := solid(16, 16, tan)
	atlas.SetNRGBA(0, 80, green)
	atlas.SetNRGBA(47, 127, green)
	if !matches(atlas, grass, path) {
		t.Fatal("valid fixture rejected")
	}
	atlas.SetNRGBA(20, 99, green)
	if matches(atlas, grass, path) {
		t.Fatal("wrong payload at same dimensions accepted")
	}
	atlas.SetNRGBA(20, 99, tan)
	keyed := withKey(atlas, green)
	if pixel(atlas, 0, 80).A != 255 || pixel(keyed, 0, 80).A != 0 || pixel(keyed, 20, 99) != tan {
		t.Fatal("unexpected atlas mutation or color mask")
	}
	a := &Art{}
	if a.Roads(world.Farm, 0) != nil {
		t.Fatal("no-art fallback should be caller-owned")
	}
	a.edge[0] = keyed
	r := a.Roads(world.Farm, 0)
	if r == nil || r.Bounds() != viewport || pixel(r, 1230, 387) != tan || pixel(r, 620, 600).A != 0 {
		t.Fatal("farm exact viewport or outside coverage")
	}
	if a.Roads(9, 0) != nil || a.Roads(world.Farm, 2) != nil {
		t.Fatal("unrecognized terrain should not synthesize a different style")
	}
}
func TestFountainOnlyReadsOriginalJetParts(t *testing.T) {
	a := &Art{jet: solid(256, 48, color.NRGBA{B: 170, A: 255})}
	f := a.JetFrames()
	for _, p := range f {
		if p.Bounds() != image.Rect(0, 0, 16, 22) || pixel(p, 0, 10).A != 0 || pixel(p, 6, 10).A != 255 || pixel(p, 0, 20).A != 0 || pixel(p, 4, 20).A != 255 {
			t.Fatal("frame contains beyond source's crop")
		}
	}
	if JetFrame(.20, false) != 1 || JetFrame(1.35, false) != 0 || JetFrame(.6, true) != 0 {
		t.Fatal("original elapsed / reduced-motion quantization")
	}
}

func BenchmarkNativeRoadBackdrop(b *testing.B) {
	for _, a := range []world.Area{world.Farm, world.Town} {
		label := "Farm"
		if a == world.Town {
			label = "Town"
		}
		b.Run(label, func(b *testing.B) {
			fixture := &Art{steps: solid(144, 128, color.NRGBA{R: 110, G: 113, B: 105, A: 255}), accents: solid(48, 16, color.NRGBA{R: 150, G: 115, A: 255})}
			fixture.edge[0] = solid(256, 160, color.NRGBA{R: 175, G: 130, A: 255})
			b.ReportAllocs()
			b.ResetTimer()
			for j := 0; j < b.N; j++ {
				if fixture.Roads(a, 0) == nil {
					b.Fatal("no backdrop")
				}
			}
		})
	}
}

func TestEachAuthoredRoadBranchJoinsItsMainLane(t *testing.T) {
	for _, a := range []world.Area{world.Farm, world.Town} {
		g := roadGrid(a)
		start := image.Pt(int(world.GateFarm.X)/Tile, int(world.GateFarm.Y)/Tile)
		if a == world.Town {
			start = image.Pt(int(world.GateTown.X)/Tile, int(world.GateTown.Y)/Tile)
		}
		var seen grid
		queue := []image.Point{start}
		seen[start.Y][start.X] = true
		for head := 0; head < len(queue); head++ {
			for _, d := range []image.Point{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
				p := queue[head].Add(d)
				if g.road(p.X, p.Y) && !seen[p.Y][p.X] {
					seen[p.Y][p.X] = true
					queue = append(queue, p)
				}
			}
		}
		if len(queue) < 300 {
			t.Fatal("incomplete main path", a, len(queue))
		}
		for y := range g {
			for x, road := range g[y] {
				if road && !seen[y][x] {
					t.Fatalf("isolated authored road cell %d %d in %d", x, y, a)
				}
			}
		}
	}
}

func TestPassTwoPreservesWideOpenPenApproachAndActualCorners(t *testing.T) {
	g := roadGrid(world.Farm)
	for k := 1; k <= 4; k++ {
		p := world.PenPos(k)
		at := int(p.X) / Tile
		outside := int(p.Y+125) / Tile
		if !g.road(at-1, outside) || !g.road(at, outside) || !g.road(at+1, outside) {
			t.Fatal("nominal 32px walkway lost authored shoulder room", k)
		}
		if g.road(at, int(p.Y+40)/Tile) || !g.road(at, int(p.Y+80)/Tile) {
			t.Fatal("worn threshold detached or intrusion into pen", k)
		}
	}
	var synthetic grid
	c, r := 25, 25
	synthetic[r][c], synthetic[r][c+1], synthetic[r+1][c] = true, true, true
	if p, ok := synthetic.corner(c, r); !ok || p != image.Pt(0, 80) {
		t.Fatal("convex corner must use all 16px", p, ok)
	}
	synthetic[r-1][c], synthetic[r][c-1] = true, true
	synthetic[r-1][c+1], synthetic[r+1][c+1], synthetic[r+1][c-1] = true, true, true
	if p, ok := synthetic.corner(c, r); !ok || p != image.Pt(16, 144) {
		t.Fatal("concave NW must use entire authored tile", p, ok)
	}
}
func TestSourcePlazaHasConnectedPavingWithOpenEarthMargins(t *testing.T) {
	zones := PlazaApron()
	for _, a := range zones {
		if a.X < 720 || a.X+a.W > 900 || a.Y < 371 || a.Y+a.H > TownLanePave().Y+1 {
			t.Fatal("plaza outside its authored square and approach", a)
		}
	}
	if zones[2].Y+zones[2].H <= TownLanePave().Y || zones[1].Y+zones[1].H <= zones[2].Y {
		t.Fatal("apron disconnected from main avenue")
	}
}
