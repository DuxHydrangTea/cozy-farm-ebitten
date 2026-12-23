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
		if s.dest.Min.X < deck.Min.X || s.dest.Max.X > deck.Max.X || s.dest.Min.Y >= deck.Max.Y || s.dest.Max.Y <= deck.Max.Y {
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
