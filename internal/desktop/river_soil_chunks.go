package desktop

import (
	"image"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	soilChunkTiles       = 16
	soilChunkPixels      = soilChunkTiles * r.Tile
	soilChunkHalo        = soilChunkTiles + 2
	soilChunkCapacity    = 24 // 6 MiB raw RGBA; atlas/driver overhead is separate.
	soilChunkBuildBudget = 2
)

const (
	soilPresent uint8 = 1 << iota
	soilTilled
	soilWet
)

// The full comparable key includes the one-cell halo, not just a hash.
// It deliberately excludes crop type, growth, moisture magnitude, revision
// and State identity: none of those affect the static soil imagery.
type soilChunkSignature [soilChunkHalo * soilChunkHalo]uint8

type soilChunkCoord struct{ row, col int }

func (c soilChunkCoord) origin(ox, oy int) image.Point {
	return image.Pt(c.col*soilChunkPixels-ox, c.row*soilChunkPixels-oy)
}

func soilPlotVisual(f r.Plot, exists bool) uint8 {
	if !exists {
		return 0
	}
	if f.Bare {
		return soilPresent
	}
	if f.Moist > 0 {
		return soilPresent | soilTilled | soilWet
	}
	return soilPresent | soilTilled
}

func soilSignature(fields map[int]r.Plot, c soilChunkCoord) (key soilChunkSignature) {
	for y := range soilChunkHalo {
		for x := range soilChunkHalo {
			p := r.At(c.row*soilChunkTiles+y-1, c.col*soilChunkTiles+x-1)
			if p.Valid() {
				f, ok := fields[p.ID()]
				key[y*soilChunkHalo+x] = soilPlotVisual(f, ok)
			}
		}
	}
	return
}

// Local coordinates [-1,16] are valid inside a key.
func (k *soilChunkSignature) cell(row, col int) uint8 {
	return k[(row+1)*soilChunkHalo+col+1]
}

func (k *soilChunkSignature) vertexMask(row, col int) (mask int) {
	for i := range 4 {
		if k.cell(row-1+i/2, col-1+i%2)&soilPresent != 0 {
			mask |= 1 << i
		}
	}
	return
}

func (k *soilChunkSignature) farmland(row, col int, bit uint8) [4]image.Point {
	return landground.Farmland(func(dc, dr int) bool {
		return k.cell(row+dr, col+dc)&bit != 0
	})
}

// A cache composed into a transparent intermediate and then drawn over
// terrain is pixel-exact when every source texel is either opaque or clear.
// A replacement asset with fractional alpha must instead use the original
// sequential blending path. Verify the decoded, processed CPU image once;
// never read back the GPU image to decide this in Draw.
func soilBinaryAlpha(im image.Image, rect image.Rectangle) bool {
	if im == nil || !rect.In(im.Bounds()) || rect.Empty() {
		return false
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a != 0 && a != 0xffff {
				return false
			}
		}
	}
	return true
}

type soilChunkEntry struct {
	key  soilChunkSignature
	img  *e.Image
	used uint64
}

type riverSoilChunks struct {
	// Art pointers are checked against the current art map. Only images
	// validated at CPU load can be composed. Never reuse stale art.
	art      [3]*e.Image
	entries  map[soilChunkCoord]soilChunkEntry
	clock    uint64
	disabled bool // independent legacy A/B, no save/config mutation
}

func soilArtIndex(key string) int {
	switch key {
	case "dirt":
		return 0
	case "dry":
		return 1
	case "wet":
		return 2
	default:
		return -1
	}
}

func (c *riverSoilChunks) rememberArt(key string, src *e.Image, im image.Image, rect image.Rectangle) {
	i := soilArtIndex(key)
	if i >= 0 && soilBinaryAlpha(im, rect) {
		c.art[i] = src
	}
}

func (c *riverSoilChunks) ready(art map[string]*e.Image) bool {
	return c.art[0] != nil && c.art[0] == art["dirt"] &&
		c.art[1] != nil && c.art[1] == art["dry"] &&
		c.art[2] != nil && c.art[2] == art["wet"]
}

func (c *riverSoilChunks) remove(coord soilChunkCoord) {
	if entry, ok := c.entries[coord]; ok {
		entry.img.Deallocate()
		delete(c.entries, coord)
	}
}

func (c *riverSoilChunks) clear() {
	for coord := range c.entries {
		c.remove(coord)
	}
	c.entries = nil
	c.clock = 0
}

func (c *riverSoilChunks) resetArt() {
	c.clear()
	c.art = [3]*e.Image{}
}

func (c *riverSoilChunks) store(coord soilChunkCoord, key soilChunkSignature, img *e.Image) {
	if c.entries == nil {
		c.entries = make(map[soilChunkCoord]soilChunkEntry, soilChunkCapacity)
	}
	if _, ok := c.entries[coord]; ok {
		c.remove(coord)
	}
	if len(c.entries) >= soilChunkCapacity {
		var oldest soilChunkCoord
		var used uint64
		first := true
		for pos, entry := range c.entries {
			if first || entry.used < used {
				oldest, used, first = pos, entry.used, false
			}
		}
		c.remove(oldest)
	}
	c.clock++
	c.entries[coord] = soilChunkEntry{key: key, img: img, used: c.clock}
}

func (c *riverSoilChunks) get(coord soilChunkCoord, key soilChunkSignature) *e.Image {
	entry, ok := c.entries[coord]
	if !ok {
		return nil
	}
	if entry.key != key {
		// Never show an old image even if our per-frame bake budget is gone.
		c.remove(coord)
		return nil
	}
	c.clock++
	entry.used = c.clock
	c.entries[coord] = entry
	return entry.img
}

// This adapter uses the original four exact quarters. P1-A can substitute
// its precomposed tile helper here without changing the cache/key/clip logic.
func (g *riverGame) blitSoilChunkParts(dst *e.Image, key string, parts [4]image.Point, x, y int) {
	for i, pt := range parts {
		blitRiver(dst, cutRiver(g.art[key], pt.X, pt.Y, 8, 8), x+i%2*8, y+i/2*8, 1)
	}
}

// All dirt vertices are drawn before any tilled/wet tile. Vertices at both
// boundaries straddle the output rectangle; the destination's clip owns
// precisely the local 256x256 region. The adjacent chunk draws only its
// own other half, using identical halo inputs.
func (g *riverGame) paintSoilChunk(dst *e.Image, key *soilChunkSignature, x, y int) {
	key.drawParts(x, y, func(layer string, parts [4]image.Point, px, py int) {
		g.blitSoilChunkParts(dst, layer, parts, px, py)
	})
}

// The integer draw plan is testable without a graphics context.
func (key *soilChunkSignature) drawParts(x, y int, draw func(string, [4]image.Point, int, int)) {
	for row := 0; row <= soilChunkTiles; row++ {
		for col := 0; col <= soilChunkTiles; col++ {
			mask := key.vertexMask(row, col)
			if mask != 0 {
				draw("dirt", landground.SoilVertex(mask), x+col*r.Tile-8, y+row*r.Tile-8)
			}
		}
	}
	for row := range soilChunkTiles {
		for col := range soilChunkTiles {
			f := key.cell(row, col)
			if f&soilTilled == 0 {
				continue
			}
			px, py := x+col*r.Tile, y+row*r.Tile
			draw("dry", key.farmland(row, col, soilTilled), px, py)
			if f&soilWet != 0 {
				draw("wet", key.farmland(row, col, soilWet), px, py)
			}
		}
	}
}

// Render visible chunks only. The legacy viewport has one extra native
// pixel for odd half-scale camera offsets. The last field vertex may also
// own a few pixels beyond the map, so do not drop the bottom/right fringe.
// Unusual negative/oversized targets keep the legacy path.
func (g *riverGame) drawSoilChunks(ox, oy, width, height int) bool {
	c := &g.soilChunks
	if c.disabled || g.treeRenderExport || g.view == nil {
		return false
	}
	if !c.ready(g.art) {
		c.clear()
		return false
	}
	bounds := g.view.Bounds()
	if ox < 0 || oy < 0 || width <= 0 || height <= 0 ||
		bounds.Min != (image.Point{}) || bounds.Dx() > width+1 || bounds.Dy() > height+1 ||
		width > 640 || height > 360 || bounds.Empty() {
		return false
	}
	budget := soilChunkBuildBudget
	for row := oy / soilChunkPixels; row <= (oy+bounds.Dy()-1)/soilChunkPixels; row++ {
		for col := ox / soilChunkPixels; col <= (ox+bounds.Dx()-1)/soilChunkPixels; col++ {
			coord := soilChunkCoord{row, col}
			key := soilSignature(g.s.Fields, coord)
			if key == (soilChunkSignature{}) {
				c.remove(coord)
				continue
			}
			origin := coord.origin(ox, oy)
			if img := c.get(coord, key); img != nil {
				blitRiver(g.view, img, origin.X, origin.Y, 1)
			} else if budget > 0 {
				budget--
				// New image per dirty bake: no writes to an already-used
				// render source. Unmanaged avoids atlas packing churn.
				img := e.NewImageWithOptions(image.Rect(0, 0, soilChunkPixels, soilChunkPixels), &e.NewImageOptions{Unmanaged: true})
				g.paintSoilChunk(img, &key, 0, 0)
				c.store(coord, key, img)
				blitRiver(g.view, img, origin.X, origin.Y, 1)
			} else {
				// Clip the original ordered draw to this chunk only, rather
				// than displaying stale soil or repainting across neighbors.
				rect := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(soilChunkPixels, soilChunkPixels))}.Intersect(bounds)
				dst := g.view.SubImage(rect).(*e.Image)
				g.paintSoilChunk(dst, &key, origin.X, origin.Y)
			}
		}
	}
	return true
}
