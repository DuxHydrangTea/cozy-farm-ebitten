package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestLakeDockScenesShowActualMooring(t *testing.T) {
	for _, scene := range []string{"shore-dock", "shore-dock-off"} {
		g := farmCheckGame()
		if err := g.prepareRiverFarmQAScene(scene); err != nil {
			t.Fatal(err)
		}
		deck := r.DockBounds()
		if g.s.Player != r.At(94, 141).Center() || !g.s.Fits(g.s.Player) || g.debugCollision != (scene == "shore-dock") {
			t.Fatal("not the actual shore-side approach", scene)
		}
		cam := g.cameraPixels()
		view := shoreVisibleBounds(cam, image.Pt(1280, 720))
		if !deck.In(view) || !dockBoatTopLeft(deck, c.Active().Terrain.Dock).In(view) {
			t.Fatal("deck or boat is off-camera")
		}
		for row := deck.Min.Y / r.Tile; row < deck.Max.Y/r.Tile; row++ {
			for col := deck.Min.X / r.Tile; col < deck.Max.X/r.Tile; col++ {
				p := r.At(row, col)
				if r.Land(p) != r.Dock || !g.s.Fits(p.Center()) {
					t.Fatalf("deck cell not walkable %v", p)
				}
			}
		}
		water := r.At(deck.Min.Y/r.Tile, deck.Max.X/r.Tile)
		if r.Land(water) != r.Water || g.s.Fits(water.Center()) {
			t.Fatal("boat is not a boarding area", water)
		}
	}
}
func TestLakeDockStampsUseAuthoredRectsAndAdjacentWater(t *testing.T) {
	deck := r.DockBounds()
	d := *c.Active().Terrain.Dock
	var stamps []dockStamp
	dockStamps(deck, &d, r.Land, func(s dockStamp) { stamps = append(stamps, s) })
	if len(stamps) == 0 {
		t.Fatal("no actual water-facing dock supports")
	}
	for _, s := range stamps {
		if s.dest.In(deck) {
			if s.dest.Max.X != deck.Max.X {
				t.Fatalf("terminal facing does not reach east end: %v", s)
			}
			for row := s.dest.Min.Y / r.Tile; row <= (s.dest.Max.Y-1)/r.Tile; row++ {
				if r.Land(r.At(row, deck.Max.X/r.Tile)) != r.Water {
					t.Fatal("terminal facing over dry ground")
				}
			}
			continue
		}
		if s.dest.Min.X < deck.Min.X || s.dest.Max.X > deck.Max.X || s.dest.Min.Y > deck.Max.Y || s.dest.Max.Y <= deck.Max.Y {
			t.Fatalf("support does not meet lower rim: %v", s)
		}
		for x := s.dest.Min.X / r.Tile; x <= (s.dest.Max.X-1)/r.Tile; x++ {
			if r.Land(r.At(deck.Max.Y/r.Tile, x)) != r.Water {
				t.Fatalf("pilings over a dry bank: %v", s)
			}
		}
	}
	dryCount := 0
	dockStamps(deck, &d, func(r.Cell) r.Terrain { return r.Grass }, func(dockStamp) { dryCount++ })
	if dryCount != 0 {
		t.Fatal("water-only trim rendered over fake dry terrain")
	}
	// New pack anchors must change layout without any changed placement code.
	d.BoatOffset = [2]int{-2, 3}
	if dockBoatTopLeft(deck, &d) != image.Pt(deck.Max.X-2, deck.Min.Y+3) {
		t.Fatal("boat ignored authored offset")
	}
	d.Trim = []c.DockDetail{{Source: [4]int{1, 3, 5, 9}, Offset: [2]int{12, 23}, Count: 2, RepeatX: 17, WaterOnly: true}}
	stamps = nil
	dockStamps(deck, &d, func(r.Cell) r.Terrain { return r.Water }, func(s dockStamp) { stamps = append(stamps, s) })
	if len(stamps) != 2 || stamps[1].source != image.Rect(1, 3, 6, 12) || stamps[1].dest.Min != deck.Min.Add(image.Pt(29, 23)) {
		t.Fatalf("data-driven alternate trim: %v", stamps)
	}
}

func TestLakeDockMatteIsExactAndUsedOnlyOnTrim(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 5, 1))
	colors := []color.NRGBA{{0, 149, 233, 255}, {0, 109, 168, 255}, {1, 149, 233, 255}, {0, 109, 168, 64}, {145, 83, 59, 255}}
	for x, c := range colors {
		im.SetNRGBA(x, 0, c)
	}
	out := keyDockMatte(im, im.Bounds(), [][3]uint8{{0, 149, 233}, {0, 109, 168}})
	for x, c := range colors {
		got := out.NRGBAAt(x, 0)
		if x < 2 {
			if got.A != 0 {
				t.Fatal("opaque matte color survived")
			}
		} else if got != c {
			t.Fatal("overbroad key", x, c, got)
		}
		if im.NRGBAAt(x, 0) != c {
			t.Fatal("mutated original floor image")
		}
	}
}
func TestLakeDockPublishedArtMakesContact(t *testing.T) {
	d := c.Active().Terrain.Dock
	decode := func(path string) image.Image {
		f, err := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(path)))
		if os.IsNotExist(err) {
			t.Skipf("licensed native asset unavailable: %s", path)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		im, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	deck, boat := decode(d.DeckAsset), decode(d.BoatAsset)
	for _, q := range d.DeckRows {
		for y := q[1]; y < q[1]+q[3]; y++ {
			for x := q[0]; x < q[0]+q[2]; x++ {
				p := color.NRGBAModel.Convert(deck.At(x, y)).(color.NRGBA)
				if p.A != 255 {
					t.Fatal("walkable plank contains transparent pixels", x, y)
				}
				for _, k := range d.TrimKeyColors {
					if k == [3]uint8{p.R, p.G, p.B} {
						t.Fatal("walkable plank contains water matte", x, y)
					}
				}
			}
		}
	}
	box := r.DockBounds()
	anchor := dockBoatTopLeft(box, d)
	peg := image.Pt(3, 14)
	hull := image.Pt(24, 34)
	for _, pt := range []image.Point{peg, hull} {
		_, _, _, a := boat.At(d.BoatSource[0]+pt.X, d.BoatSource[1]+pt.Y).RGBA()
		if a == 0 {
			t.Fatalf("missing native boat reference %v", pt)
		}
	}
	if !anchor.Add(peg).In(box) || anchor.Add(hull).X < box.Max.X {
		t.Fatalf("mooring peg should touch wood, hull should stay in water: %v %v", anchor, box)
	}
}

// A hand-built short crop at a single corner cannot satisfy this: every
// native pixel of both true rail cores must be supplied once, including the
// two shore-side columns that deliberately have no underwater support stamps.
func TestNativeLakeDockRimCoverageAndFourEndJoins(t *testing.T) {
	deck := r.DockBounds()
	d := c.Active().Terrain.Dock
	if d.Rim == nil {
		t.Fatal("shipped wood has no continuous rim")
	}
	var stamps []dockStamp
	dockRimStamps(deck, d.Rim, func(s dockStamp) { stamps = append(stamps, s) })
	src, err := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(d.Rim.Asset)))
	if os.IsNotExist(err) {
		t.Skip("licensed native atlas unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	atlas, err := png.Decode(src)
	if err != nil {
		t.Fatal(err)
	}
	corners := map[image.Rectangle]bool{}
	for side, b := range []c.DockBand{d.Rim.North, d.Rim.South} {
		top := deck.Min.Y
		if side == 1 {
			top = deck.Max.Y - b.Body[3]
		}
		for dx := 0; dx < deck.Dx(); dx++ {
			for dy := 0; dy < b.Body[3]; dy++ {
				dst := image.Pt(deck.Min.X+dx, top+dy)
				hits := 0
				for _, s := range stamps {
					if !dst.In(s.dest) {
						continue
					}
					hits++
					sp := s.source.Min.Add(dst.Sub(s.dest.Min))
					if !sp.In(atlas.Bounds()) {
						t.Fatalf("unavailable crop %v", sp)
					}
					col := color.NRGBAModel.Convert(atlas.At(sp.X, sp.Y)).(color.NRGBA)
					if col.A != 255 || col.B > col.R {
						t.Fatalf("real rail has a transparent/water hole at %v (%v, %v)", dst, sp, col)
					}
					if dx == 0 || dx == deck.Dx()-1 {
						corners[s.source] = true
						q := b.West
						if dx == deck.Dx()-1 {
							q = b.East
						}
						if s.source != image.Rect(q[0], q[1], q[0]+q[2], q[1]+q[3]) || s.dest.Min.Y != top-b.CapLift {
							t.Fatal("corner cap not registered to the true beam", s)
						}
					}
				}
				if hits != 1 {
					t.Fatalf("rim seam or overlap at %v: %d components", dst, hits)
				}
			}
		}
	}
	if len(corners) != 4 {
		t.Fatalf("not four distinct authored corners: %v", corners)
	}
	gap := image.Rect(deck.Min.X, deck.Min.Y+11, deck.Min.X+2, deck.Max.Y-10)
	for _, s := range stamps {
		if s.dest.Overlaps(gap) {
			t.Fatal("visual rail across western landing", s)
		}
	}
	var lower []dockStamp
	dockStamps(deck, d, r.Land, func(s dockStamp) {
		if !s.east {
			lower = append(lower, s)
		}
	})
	if len(lower) != 4 {
		t.Fatalf("unexpected water-side supports: %v", lower)
	}
	// The terminal leg butts up against the SE corner, NOT a second peg on top.
	end := lower[len(lower)-1]
	if end.dest.Min.Y != deck.Max.Y || end.dest.Max.X != deck.Max.X {
		t.Fatalf("SE leg does not join the corner cap: %v", end)
	}
	// Old packs without rim keep their authored look; the new default must not
	// implicitly draw surface caps onto some user's different deck art.
	n := 0
	dockRimStamps(deck, nil, func(dockStamp) { n++ })
	if n != 0 {
		t.Fatal("invented rim on old explicit dock")
	}
}

// Do not reserve a newly coined public sprite ID when adding an engine layer.
// The existing shore-* namespace was private before pier rims existed.
func TestLakeDockRendererKeepsLegacyArtistSpriteID(t *testing.T) {
	reg, err := c.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	sp := reg.Objects.Sprites[0]
	sp.ID = "dock-rim"
	reg.Objects.Sprites = append(reg.Objects.Sprites, sp)
	if err := CheckRiverRenderDefinitions(reg); err != nil {
		t.Fatal("a previously valid artist ID was taken by the engine", err)
	}
	reg.Terrain.Dock.Rim = nil
	if err := CheckRiverRenderDefinitions(reg); err != nil {
		t.Fatal("pre-rim pack no longer loads", err)
	}
}

// Check the exposed silhouettes, not just the horizontal wood beam that passes
// behind them. A fully opaque final row of a truncated post is not a rounded toe.
func TestNativeDockFourExposedCornerSilhouettes(t *testing.T) {
	d := c.Active().Terrain.Dock
	deck := r.DockBounds()
	load := func(name string) image.Image {
		f, e := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(name)))
		if os.IsNotExist(e) {
			t.Skip("licensed native art unavailable")
		}
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		im, e := png.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		return im
	}
	rim := load(d.Rim.Asset)
	support := load(d.DeckAsset)
	support = keyDockMatte(support, support.Bounds(), d.TrimKeyColors)
	type draw struct {
		stamp dockStamp
		src   image.Image
	}
	var layers []draw
	dockStamps(deck, d, r.Land, func(s dockStamp) {
		if s.east {
			layers = append(layers, draw{s, support})
		}
	})
	dockRimStamps(deck, d.Rim, func(s dockStamp) { layers = append(layers, draw{s, rim}) })
	dockStamps(deck, d, r.Land, func(s dockStamp) {
		if !s.east {
			layers = append(layers, draw{s, support})
		}
	})
	wood := func(p image.Point) bool {
		var ink color.NRGBA
		for _, l := range layers {
			s := l.stamp
			if !p.In(s.dest) {
				continue
			}
			sp := s.source.Min.Add(p.Sub(s.dest.Min))
			col := color.NRGBAModel.Convert(l.src.At(sp.X, sp.Y)).(color.NRGBA)
			if col.A != 0 {
				ink = col
			}
		}
		if ink.A != 0 && (ink.A != 255 || ink.B > ink.R) {
			t.Fatalf("painted non-wood/background outside floor at %v: %v", p, ink)
		}
		return ink.A != 0
	}
	// Upper crowns extend three native rows above the floor; lower toes end
	// in a three-pixel tip then return to transparent/underlying land or water.
	for _, tc := range []struct {
		name   string
		dx, dy int
		rows   []uint8
	}{
		{"NW", 0, -3, []uint8{0x1c, 0x3e, 0x7f}},
		{"NE", 88, -3, []uint8{0x38, 0x7c, 0xfe}},
		{"SW", 0, 32, []uint8{0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x3e, 0x1c, 0}},
		{"SE", 89, 32, []uint8{0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x3e, 0x1c, 0}},
	} {
		for y, want := range tc.rows {
			var got uint8
			for x := range 8 {
				if wood(deck.Min.Add(image.Pt(tc.dx+x, tc.dy+y))) {
					got |= 1 << x
				}
			}
			if got != want {
				t.Fatalf("%s native silhouette row %d: %08b, want %08b", tc.name, y, got, want)
			}
		}
	}
}
