package desktop

import (
	"image"
	"image/draw"

	"cozyfarm.local/golang/internal/landground"
	e "github.com/hajimehoshi/ebiten/v2"
)

// riverSoilAtlas is renderer-local. A source set is baked once when art is
// loaded, from the same CPU pixels (including matte removal) used to upload
// the original soil sheets. Atlas cells are immutable; no GPU readback,
// world state or cross-renderer references are needed.
type riverSoilAtlas struct {
	layers [3]riverSoilAtlasLayer
}

type riverSoilAtlasLayer struct {
	source *e.Image
	atlas  *e.Image
	tiles  map[[4]image.Point]*e.Image
}

func riverSoilLayerIndex(key string) int {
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

// Enumerate the actual canonical source tuples, not a presumed count or a
// second implementation of the autotiler. Include even neighborhoods with
// an absent center so the lookup is total over the resolver's input space;
// soil vertices are only drawn by the current renderer for masks 1..15.
func riverSoilTuples(key string) [][4]image.Point {
	seen := make(map[[4]image.Point]bool)
	var result [][4]image.Point
	add := func(parts [4]image.Point) {
		if !seen[parts] {
			seen[parts] = true
			result = append(result, parts)
		}
	}
	switch key {
	case "dirt":
		for mask := 0; mask < 16; mask++ {
			add(landground.SoilVertex(mask))
		}
	case "dry", "wet":
		for mask := 0; mask < 1<<9; mask++ {
			add(landground.Farmland(func(dc, dr int) bool {
				return mask&(1<<((dr+1)*3+dc+1)) != 0
			}))
		}
	}
	return result
}

const riverSoilAtlasCols = 8

func riverSoilAtlasCell(i int) image.Rectangle {
	x, y := i%riverSoilAtlasCols*16, i/riverSoilAtlasCols*16
	return image.Rect(x, y, x+16, y+16)
}

func riverSoilPartRect(origin image.Point, pt image.Point) image.Rectangle {
	return image.Rect(pt.X, pt.Y, pt.X+8, pt.Y+8).Add(origin)
}

// Bake adjacent 8×8 pieces into one 16×16 cell with no blending between
// quarters. The sheet can be a nonzero-bounds subimage (the dirt sheet is).
// Src is intentional: drawing over transparent pixels must not introduce
// an extra rounding/compositing pass.
func riverBakeSoilAtlas(key string, pixels image.Image, sheet image.Rectangle) (*image.RGBA, [][4]image.Point, bool) {
	if pixels == nil || !sheet.In(pixels.Bounds()) {
		return nil, nil, false
	}
	tuples := riverSoilTuples(key)
	if len(tuples) == 0 {
		return nil, nil, false
	}
	for _, parts := range tuples {
		for _, pt := range parts {
			if !riverSoilPartRect(sheet.Min, pt).In(sheet) {
				return nil, nil, false
			}
		}
	}
	w := min(riverSoilAtlasCols, len(tuples)) * 16
	h := ((len(tuples) + riverSoilAtlasCols - 1) / riverSoilAtlasCols) * 16
	baked := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, parts := range tuples {
		cell := riverSoilAtlasCell(i)
		for q, pt := range parts {
			dest := image.Rect(q%2*8, q/2*8, q%2*8+8, q/2*8+8).Add(cell.Min)
			draw.Draw(baked, dest, pixels, sheet.Min.Add(pt), draw.Src)
		}
	}
	return baked, tuples, true
}

// clear releases only our owned atlas parents, never the source assets.
// A subsequent load replaces the entire source set; old subimages are not
// retained. This is called alongside the renderer's existing art reload.
func (a *riverSoilAtlas) clear() {
	for i := range a.layers {
		a.layers[i].clear()
	}
}

func (l *riverSoilAtlasLayer) clear() {
	if l.atlas != nil {
		l.atlas.Deallocate()
	}
	*l = riverSoilAtlasLayer{}
}

func (a *riverSoilAtlas) install(key string, source *e.Image, pixels image.Image) bool {
	i := riverSoilLayerIndex(key)
	if i < 0 {
		return false
	}
	l := &a.layers[i]
	l.clear()
	if source == nil {
		return false
	}
	baked, tuples, ok := riverBakeSoilAtlas(key, pixels, source.Bounds())
	if !ok {
		return false
	}
	l.source = source
	l.atlas = e.NewImageFromImage(baked)
	l.tiles = make(map[[4]image.Point]*e.Image, len(tuples))
	for i, parts := range tuples {
		l.tiles[parts] = l.atlas.SubImage(riverSoilAtlasCell(i)).(*e.Image)
	}
	return true
}

func (a *riverSoilAtlas) lookup(key string, source *e.Image, parts [4]image.Point) *e.Image {
	i := riverSoilLayerIndex(key)
	if i < 0 {
		return nil
	}
	l := &a.layers[i]
	if l.source != source || source == nil {
		return nil
	}
	return l.tiles[parts]
}

// drawSoilQuarters is the shared P1-A/P1-B contract. Destination coordinates
// are native pixels, relative to the destination image. No tint is applied
// here, matching the legacy soil pass. Unknown tuple or source replacement
// uses the original four separate draws, so the helper is safe before load,
// in isolated tests, and for the independent legacy comparison path.
func (g *riverGame) drawSoilQuarters(dst *e.Image, key string, parts [4]image.Point, x, y int) {
	source := g.art[key]
	if tile := g.soilAtlas.lookup(key, source, parts); tile != nil {
		blitRiver(dst, tile, x, y, 1)
		return
	}
	for i, pt := range parts {
		blitRiver(dst, cutRiver(source, pt.X, pt.Y, 8, 8), x+i%2*8, y+i/2*8, 1)
	}
}
