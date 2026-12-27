package desktop

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"cozyfarm.local/golang/internal/landground"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPenRimLookupMatchesAllNativeLayouts(t *testing.T) {
	if len(riverPenRimTopology.rims) == 0 || riverPenRimTopology.rims[0] != ([8]penDirtRimPart{}) {
		t.Fatal("first tile must remain the plain soil tile")
	}
	for mode, lookup := range [...][]uint16{riverPenRimTopology.narrow[:], riverPenRimTopology.wide[:]} {
		for want := range lookup {
			var state [3][3]int
			m, radix := want, 3+mode
			for _, p := range riverPenRimNeighbors {
				state[p.Y+1][p.X+1], m = m%radix, m/radix
			}
			state[1][1] = 1
			join := func(x, y int) bool { c := state[y+1][x+1]; return c == 1 || c == 3 }
			grass := func(x, y int) bool { return state[y+1][x+1] == 2 }
			narrow := func(x, y int) bool { return state[y+1][x+1] == 3 }
			mask := riverPenRimMask(join, grass, narrow, mode == 1)
			parts := riverPenRimParts(join, grass, narrow, mode == 1)
			if mask != want || riverPenRimTopology.rims[lookup[mask]] != parts {
				t.Fatal("baked geometry differs from authored terrain", mode, mask, want, parts)
			}
			if mode == 1 {
				terrain := func(x, y int) bool { return join(x, y) || !grass(x, y) }
				q := landground.Neighborhood(terrain)
				// Only a genuine constrained port may replace a full quarter.
				if narrow(-1, 0) || narrow(1, 0) || narrow(0, -1) || narrow(0, 1) {
					q = penRoadQuarters(terrain, narrow)
				}
				wantN := 0
				for i, src := range q {
					dst := image.Pt(i%2*8, i/2*8)
					if src == dst.Add(image.Pt(16, 16)) {
						continue
					}
					if parts[wantN] != (penDirtRimPart{Source: image.Rectangle{Min: src, Max: src.Add(image.Pt(8, 8))}, Dest: image.Rectangle{Min: dst, Max: dst.Add(image.Pt(8, 8))}}) || !parts[wantN].Source.In(image.Rect(0, 0, 48, 80)) {
						t.Fatal("invalid authored full shoulder", mask, i, parts[wantN])
					}
					wantN++
				}
				for _, part := range parts[wantN:] {
					if !part.Dest.Empty() {
						t.Fatal("unexpected duplicate full shoulder", mask, part)
					}
				}
			}
		}
	}
	t.Logf("%d signatures (%d variants), two atlases", len(riverPenRimTopology.rims), len(riverPenRimTopology.rims)*riverPenRimVariants)
}

func TestRiverPenRimComposeSyntheticAtlas(t *testing.T) {
	s := riverPenRimTestSources()
	verifyRiverPenRimCompose(t, s)
}

func TestRiverPenRimComposeNativeAtlas(t *testing.T) {
	var s riverPenRimSources
	const path = "Tiles/Grass/"
	s.remember("edge", groundAsset(t, path+"Grass_Tiles_3.png"), image.Rect(0, 80, 48, 160))
	s.remember("path", groundAsset(t, path+"Path_Middle.png"), image.Rect(0, 0, 16, 16))
	s.remember("spots", groundAsset(t, path+"Path_Decoration.png"), image.Rect(0, 0, 48, 16))
	verifyRiverPenRimCompose(t, s)
}

func verifyRiverPenRimCompose(t *testing.T, sources riverPenRimSources) {
	t.Helper()
	grass, soil := composeRiverPenRimAtlas(sources)
	if grass == nil || soil == nil || grass.Bounds() != soil.Bounds() {
		t.Fatal("invalid composed source")
	}
	nGrass, nSoil := 0, 0
	for id, parts := range riverPenRimTopology.rims {
		for variant := range riverPenRimVariants {
			want := image.NewNRGBA(image.Rect(0, 0, r.Tile, r.Tile))
			base, px := sources.path, 0
			if variant > 0 {
				base, px = sources.spots, (variant-1)*r.Tile
			}
			draw.Draw(want, want.Bounds(), base.image, base.bounds.Min.Add(image.Pt(px, 0)), draw.Src)
			for _, part := range parts {
				draw.Draw(want, part.Dest, sources.edge.image, sources.edge.bounds.Min.Add(part.Source.Min), draw.Over)
			}
			at := riverPenRimOrigin(id, variant)
			for y := range r.Tile {
				for x := range r.Tile {
					g, s := grass.NRGBAAt(at.X+x, at.Y+y), soil.NRGBAAt(at.X+x, at.Y+y)
					old := want.NRGBAAt(x, y)
					if riverPenGrassShade(old) {
						nGrass++
						if g != old || s.A != 0 {
							t.Fatalf("baked grass overlaps soil or differs: %v %v, want %v", g, s, old)
						}
					} else {
						nSoil++
						if g.A != 0 || s != old {
							t.Fatalf("baked soil overlaps grass or differs: %v %v, want %v", g, s, old)
						}
					}
				}
			}
		}
	}
	if nGrass == 0 || nSoil == 0 {
		t.Fatal("direct witness needs both visible layers", nGrass, nSoil)
	}
	t.Logf("atlas %vx2 (%d RGBA bytes); %d grass/%d soil texels", grass.Bounds().Size(), len(grass.Pix)+len(soil.Pix), nGrass, nSoil)
}

func TestRiverPenRimComposeKeepsUntouchedFallback(t *testing.T) {
	s := riverPenRimTestSources()
	s.edge.image = image.NewNRGBA(image.Rect(0, 80, 48, 160))
	if g, p := composeRiverPenRimAtlas(s); g != nil || p != nil {
		t.Fatal("recognition fallback must use untouched renderer")
	}
}

func riverPenRimTestSources() riverPenRimSources {
	edge := image.NewNRGBA(image.Rect(0, 80, 48, 160))
	palette := []color.NRGBA{
		{R: 124, G: 150, B: 60, A: 255}, {R: 99, G: 119, B: 49, A: 255}, {R: 53, G: 62, B: 30, A: 255},
		{R: 228, G: 166, B: 114, A: 255}, {R: 184, G: 111, B: 80, A: 255}, {},
		{R: 124, G: 150, B: 60, A: 144},
	}
	for y := 80; y < 160; y++ {
		for x := range 48 {
			edge.SetNRGBA(x, y, palette[(y*48+x)%len(palette)])
		}
	}
	path := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	spots := image.NewNRGBA(image.Rect(0, 0, 48, 16))
	draw.Draw(path, path.Bounds(), &image.Uniform{C: palette[3]}, image.Point{}, draw.Src)
	draw.Draw(spots, spots.Bounds(), &image.Uniform{C: palette[3]}, image.Point{}, draw.Src)
	for i := range 3 {
		spots.SetNRGBA(16*i+i, i, palette[4])
	}
	var s riverPenRimSources
	s.remember("edge", edge, edge.Bounds())
	s.remember("path", path, path.Bounds())
	s.remember("spots", spots, spots.Bounds())
	return s
}

func TestRiverPenPortShadeAllNativeBounds(t *testing.T) {
	for mask := 0; mask < riverPenRimMasks; mask++ {
		var state [3][3]int
		m := mask
		for _, p := range riverPenRimNeighbors {
			state[p.Y+1][p.X+1], m = m%3, m/3
		}
		joined := func(x, y int) bool { return state[y+1][x+1] == 1 }
		grass := func(x, y int) bool { return state[y+1][x+1] == 2 }
		parts, n := riverPenPortShadeParts(joined, grass)
		for _, p := range parts[:n] {
			if p.Source.Empty() || !p.Source.In(image.Rect(0, 0, 48, 80)) || !p.Dest.Intersect(image.Rect(0, 0, 16, 16)).Empty() || p.Source.Size() != p.Dest.Size() || joined(p.Neighbor.X, p.Neighbor.Y) || !grass(p.Neighbor.X, p.Neighbor.Y) {
				t.Fatal("invalid exterior shade", mask, p)
			}
		}
	}
}

func TestRiverPenPortNativeSoilAndExteriorShade(t *testing.T) {
	var s riverPenRimSources
	const path = "Tiles/Grass/"
	s.remember("edge", groundAsset(t, path+"Grass_Tiles_3.png"), image.Rect(0, 80, 48, 160))
	s.remember("path", groundAsset(t, path+"Path_Middle.png"), image.Rect(0, 0, 16, 16))
	s.remember("spots", groundAsset(t, path+"Path_Decoration.png"), image.Rect(0, 0, 48, 16))
	grass, soil := composeRiverPenRimAtlas(s)
	shadow := riverPenPortShade(s.edge)
	for _, axis := range []int{0, 1} {
		join := func(x, y int) bool {
			if axis == 0 {
				return x == 0
			}
			return y == 0
		}
		meadow := func(x, y int) bool { return !join(x, y) }
		id := int(riverPenRimTopology.narrow[riverPenRimMask(join, meadow, nil, false)])
		at := riverPenRimOrigin(id, 0)
		// The middle four pixels are soil for the complete path length.
		for long := 0; long < 16; long++ {
			for across := 6; across <= 9; across++ {
				x, y := across, long
				if axis == 1 {
					x, y = y, x
				}
				c := soil.NRGBAAt(at.X+x, at.Y+y)
				if c.A != 255 || grass.NRGBAAt(at.X+x, at.Y+y).A != 0 {
					t.Fatal("port soil bridge missing", axis, x, y, c)
				}
			}
		}
		parts, n := riverPenPortShadeParts(join, meadow)
		shadeCount := 0
		for _, p := range parts[:n] {
			for y := p.Source.Min.Y; y < p.Source.Max.Y; y++ {
				for x := p.Source.Min.X; x < p.Source.Max.X; x++ {
					c := shadow.NRGBAAt(x, y)
					if c.A == 0 {
						continue
					}
					shadeCount++
					if !riverPenGrassShade(c) || c == (color.NRGBA{R: 124, G: 150, B: 60, A: 255}) {
						t.Fatal("non-shadow pixel leaked", c, p)
					}
				}
			}
		}
		if shadeCount == 0 {
			t.Fatal("native exterior shadow missing", axis)
		}
		t.Logf("axis=%d contiguous native center 4x16; %d exterior shaded pixels", axis, shadeCount)
	}
}
