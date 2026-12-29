package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"maps"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Mixed soil at all chunk and map edges, including holes and bare skirts.
// Synthetic render-only fixture; no player save is opened or modified.
func mixedSoilChunkFields() map[int]r.Plot {
	fields := make(map[int]r.Plot)
	for row := 0; row < r.Rows; row++ {
		for col := 0; col < r.Cols; col++ {
			p := r.At(row, col)
			switch (row*197 + col*23 + int(r.Hash(p.ID())%13)) % 6 {
			case 0:
				continue
			case 1:
				fields[p.ID()] = r.Plot{Bare: true}
			case 2, 3:
				fields[p.ID()] = r.Plot{Planted: true, Growth: .3, Moist: 20}
			default:
				fields[p.ID()] = r.Plot{Planted: true, Growth: .6}
			}
		}
	}
	return fields
}

func TestSoilChunkExactHaloAndVisualKey(t *testing.T) {
	c := soilChunkCoord{2, 3}
	fields := map[int]r.Plot{}
	p := r.At(32, 48)
	fields[p.ID()] = r.Plot{Moist: 1, Planted: true, Growth: .2}
	key := soilSignature(fields, c)
	if key.cell(0, 0) != soilPresent|soilTilled|soilWet {
		t.Fatal("wrong center")
	}
	f := fields[p.ID()]
	f.Growth = .9
	f.Moist = 100
	f.Crop = r.CropWheat
	fields[p.ID()] = f
	if soilSignature(maps.Clone(fields), c) != key {
		t.Fatal("visual equivalent snapshot invalidated")
	}
	f.Moist = 0
	fields[p.ID()] = f
	if soilSignature(fields, c) == key {
		t.Fatal("wet -> dry unchanged")
	}
	f.Bare = true
	fields[p.ID()] = f
	bare := soilSignature(fields, c)
	f.Moist = 100
	fields[p.ID()] = f
	if soilSignature(fields, c) != bare {
		t.Fatal("bare moisture invalidated")
	}
	delete(fields, p.ID())
	if soilSignature(fields, c) != (soilChunkSignature{}) {
		t.Fatal("removed field remains")
	}
	// Every one-cell halo coordinate matters; second halo excluded.
	for row := -1; row <= 16; row++ {
		for col := -1; col <= 16; col++ {
			p := r.At(32+row, 48+col)
			fields[p.ID()] = r.Plot{Bare: true}
			got := soilSignature(fields, c)
			if got.cell(row, col) != soilPresent {
				t.Fatalf("missed halo %d,%d", row, col)
			}
			delete(fields, p.ID())
		}
	}
	fields[r.At(30, 48).ID()] = r.Plot{Bare: true}
	if soilSignature(fields, c) != (soilChunkSignature{}) {
		t.Fatal("second halo included")
	}
	// Invalid negative coordinates must never alias a valid linear map ID.
	fields[r.At(0, 199).ID()] = r.Plot{Bare: true}
	if soilSignature(fields, soilChunkCoord{}) != (soilChunkSignature{}) {
		t.Fatal("invalid edge aliased a valid key")
	}
}

func soilSyntheticAtlases() map[string]*image.RGBA {
	result := map[string]*image.RGBA{}
	for i, name := range []string{"dirt", "dry", "wet"} {
		sz := image.Pt(112, 128)
		if name == "dirt" {
			sz = image.Pt(48, 80)
		}
		im := image.NewRGBA(image.Rectangle{Max: sz})
		for y := range sz.Y {
			for x := range sz.X {
				if (x*11+y*3+i*7)%5 != 0 {
					im.SetRGBA(x, y, color.RGBA{uint8(x*17 + i*37), uint8(y*19 + i*59), uint8(x*3 + y*7 + i*97), 255})
				}
			}
		}
		result[name] = im
	}
	return result
}

func TestSoilChunkAlphaGate(t *testing.T) {
	im := soilSyntheticAtlases()["dry"]
	if !soilBinaryAlpha(im, im.Bounds()) {
		t.Fatal("binary atlas rejected")
	}
	im.SetRGBA(2, 3, color.RGBA{22, 31, 40, 100})
	if soilBinaryAlpha(im, im.Bounds()) {
		t.Fatal("fractional alpha accepted")
	}
	if soilBinaryAlpha(im, image.Rect(-1, 0, 1, 1)) {
		t.Fatal("invalid bounds accepted")
	}
}

func soilPaintParts(dst draw.Image, atlases map[string]*image.RGBA, layer string, parts [4]image.Point, x, y int) {
	for i, p := range parts {
		pos := image.Pt(x+i%2*8, y+i/2*8)
		draw.Draw(dst, image.Rectangle{Min: pos, Max: pos.Add(image.Pt(8, 8))}, atlases[layer], p, draw.Over)
	}
}

// Independently repeat the legacy viewport traversal, rather than relying
// on the candidate's halo or mask logic. All inputs use the real autotiler.
func legacySoilCPU(dst draw.Image, atlases map[string]*image.RGBA, fields map[int]r.Plot, ox, oy, w, h int) {
	for row := oy / 16; row <= (oy+h+8)/16; row++ {
		for col := ox / 16; col <= (ox+w+8)/16; col++ {
			mask := 0
			for i := range 4 {
				p := r.At(row-1+i/2, col-1+i%2)
				if p.Valid() {
					if _, ok := fields[p.ID()]; ok {
						mask |= 1 << i
					}
				}
			}
			if mask != 0 {
				soilPaintParts(dst, atlases, "dirt", landground.SoilVertex(mask), col*16-ox-8, row*16-oy-8)
			}
		}
	}
	for row := oy / 16; row <= min(r.Rows-1, (oy+h)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+w)/16); col++ {
			p := r.At(row, col)
			f, ok := fields[p.ID()]
			if !ok || f.Bare {
				continue
			}
			for _, layer := range []string{"dry", "wet"} {
				if layer == "wet" && !(f.Moist > 0) {
					continue
				}
				parts := landground.Farmland(func(dc, dr int) bool {
					q := p.Add(dr, dc)
					if !q.Valid() {
						return false
					}
					n, ok := fields[q.ID()]
					return ok && !n.Bare && (layer == "dry" || n.Moist > 0)
				})
				soilPaintParts(dst, atlases, layer, parts, col*16-ox, row*16-oy)
			}
		}
	}
}
func soilChunkCPU(dst *image.RGBA, atlases map[string]*image.RGBA, fields map[int]r.Plot, ox, oy int, cache bool) {
	for row := oy / soilChunkPixels; row <= (oy+dst.Bounds().Dy()-1)/soilChunkPixels; row++ {
		for col := ox / soilChunkPixels; col <= (ox+dst.Bounds().Dx()-1)/soilChunkPixels; col++ {
			c := soilChunkCoord{row, col}
			key := soilSignature(fields, c)
			pos := c.origin(ox, oy)
			owned := image.Rectangle{Min: pos, Max: pos.Add(image.Pt(soilChunkPixels, soilChunkPixels))}
			if cache {
				im := image.NewRGBA(image.Rect(0, 0, soilChunkPixels, soilChunkPixels))
				key.drawParts(0, 0, func(layer string, parts [4]image.Point, x, y int) { soilPaintParts(im, atlases, layer, parts, x, y) })
				draw.Draw(dst, owned, im, image.Point{}, draw.Over)
			} else {
				clip := dst.SubImage(owned).(*image.RGBA)
				key.drawParts(pos.X, pos.Y, func(layer string, parts [4]image.Point, x, y int) { soilPaintParts(clip, atlases, layer, parts, x, y) })
			}
		}
	}
}
func TestSoilChunkPlanPixelParityCPU(t *testing.T) {
	atlases := soilSyntheticAtlases()
	fields := mixedSoilChunkFields()
	for _, p := range []image.Point{{X: 0, Y: 0}, {X: 247, Y: 251}, {X: 256, Y: 256}, {X: 265, Y: 509}, {X: 1505, Y: 713}, {X: r.Cols*16 - 640, Y: r.Rows*16 - 360}} {
		t.Run(fmt.Sprint(p), func(t *testing.T) {
			newView := func() *image.RGBA {
				im := image.NewRGBA(image.Rect(0, 0, 641, 361))
				draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{83, 107, 49, 255}), image.Point{}, draw.Src)
				return im
			}
			old, baked, clipped := newView(), newView(), newView()
			legacySoilCPU(old, atlases, fields, p.X, p.Y, 640, 360)
			soilChunkCPU(baked, atlases, fields, p.X, p.Y, true)
			soilChunkCPU(clipped, atlases, fields, p.X, p.Y, false)
			for name, candidate := range map[string]*image.RGBA{"baked": baked, "clipped": clipped} {
				if !bytes.Equal(old.Pix, candidate.Pix) {
					for y := range 361 {
						for x := range 641 {
							if old.RGBAAt(x, y) != candidate.RGBAAt(x, y) {
								t.Fatalf("%s first difference at %d,%d: legacy %v got %v", name, x, y, old.RGBAAt(x, y), candidate.RGBAAt(x, y))
							}
						}
					}
				}
			}
		})
	}
}

func TestSoilChunkLRUAndSnapshotReuse(t *testing.T) {
	var c riverSoilChunks
	key := soilChunkSignature{1}
	for i := range soilChunkCapacity {
		c.store(soilChunkCoord{0, i}, key, e.NewImage(1, 1))
	}
	reused := c.get(soilChunkCoord{0, 0}, key)
	if reused == nil {
		t.Fatal("missing initial entry")
	}
	c.store(soilChunkCoord{1, 1}, key, e.NewImage(1, 1))
	if len(c.entries) != soilChunkCapacity || c.get(soilChunkCoord{0, 1}, key) != nil || c.get(soilChunkCoord{0, 0}, key) != reused {
		t.Fatal("wrong LRU eviction")
	}
	key[1] = 2
	if c.get(soilChunkCoord{0, 0}, key) != nil || len(c.entries) != soilChunkCapacity-1 {
		t.Fatal("stale image not retired")
	}
	c.clear()
	if len(c.entries) != 0 {
		t.Fatal("clear did not retire resources")
	}
}

// Opt-in native GPU oracle with actual authorized local artwork. Run
// singly under a graphical desktop or Xvfb; never use synthetic FPS.
func TestSoilChunkNativePixelParity(t *testing.T) {
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("opt-in native soil atlas witness")
	}
	s := r.New()
	g := &riverGame{s: s, view: e.NewImage(641, 361)}
	if err := g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	if !g.soilChunks.ready(g.art) {
		t.Fatal("actual pack not binary alpha or incorrect binding")
	}
	s.Fields = mixedSoilChunkFields()
	q := &farmJPEGNativeWitness{g: g}
	q.check = func() error {
		defer g.soilChunks.clear()
		defer g.view.Deallocate()
		check := func(x, y int, label string) error {
			buf := func(disabled bool) []byte {
				g.soilChunks.disabled = disabled
				g.view.Fill(color.RGBA{83, 107, 49, 255})
				g.fieldsInView(x, y, 640, 360, nil)
				raw := make([]byte, 641*361*4)
				g.view.ReadPixels(raw)
				return raw
			}
			old, new := buf(true), buf(false)
			if !bytes.Equal(old, new) {
				for i := 0; i < len(old); i += 4 {
					if !bytes.Equal(old[i:i+4], new[i:i+4]) {
						return fmt.Errorf("%s at %d,%d: legacy %v cache %v", label, i/4%641, i/4/641, old[i:i+4], new[i:i+4])
					}
				}
			}
			if len(g.soilChunks.entries) > soilChunkCapacity {
				return fmt.Errorf("unbounded cache")
			}
			return nil
		}
		initial, _ := json.Marshal(g.s)
		for i := range 5 {
			if err := check(247, 251, fmt.Sprintf("cold/warm %d", i)); err != nil {
				return err
			}
		}
		// Cached image identity must survive a visually equivalent replacement.
		coord := soilChunkCoord{1, 1}
		entry := g.soilChunks.entries[coord]
		if entry.img == nil {
			return fmt.Errorf("expected warm cache at %v", coord)
		}
		candidate := *g.s
		candidate.Fields = maps.Clone(g.s.Fields)
		g.s = &candidate
		if err := check(247, 251, "replacement"); err != nil {
			return err
		}
		if g.soilChunks.entries[coord].img != entry.img {
			return fmt.Errorf("unchanged snapshot rebaked")
		}
		after, _ := json.Marshal(g.s)
		if !bytes.Equal(initial, after) {
			return fmt.Errorf("render mutated save")
		}
		// A shared vertex/neighbor crosses both row and column boundary.
		p := r.At(32, 32)
		for i, f := range []r.Plot{{Bare: true}, {Moist: 0, Planted: true}, {Moist: 100, Planted: true}} {
			g.s.Fields[p.ID()] = f
			if err := check(247, 251, fmt.Sprintf("dirty %d", i)); err != nil {
				return err
			}
		}
		delete(g.s.Fields, p.ID())
		if err := check(247, 251, "clear"); err != nil {
			return err
		}
		for _, pt := range []image.Point{{X: 256, Y: 256}, {X: 0, Y: 0}, {X: 1505, Y: 713}, {X: 2560, Y: 1688}, {X: 1621, Y: 912}, {X: 247, Y: 251}} {
			if err := check(pt.X, pt.Y, fmt.Sprint(pt)); err != nil {
				return err
			}
		}
		return nil
	}
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
}
