package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/landground"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Bits NW,N,NE,W,E,SW,S,SE; each surface resolves its own connections.
// Coordinates in recipes below are native offsets within the authored source
// rectangle, not whole-PNG origins. No corner is mirrored or rotated.
type townFloorMask uint8

func (m townFloorMask) has(x, y int) bool {
	if x == 0 && y == 0 {
		return true
	}
	i := (y+1)*3 + x + 1
	if i > 4 {
		i--
	}
	return m&(1<<i) != 0
}
func quarterIndex(x, y int) int {
	i := (y+1)*3 + x + 1
	if i > 4 {
		i--
	}
	return i
}

type rimSource uint8

const (
	rimNone rimSource = iota
	rimOuter
	rimInner
)

func brickQuarter(m townFloorMask, q int) (rimSource, image.Point) {
	x, y := q%2, q/2
	dx, dy := 2*x-1, 2*y-1
	acrossX, acrossY := m.has(dx, 0), m.has(0, dy)
	switch {
	case !acrossX && !acrossY:
		return rimOuter, image.Pt(24*x, 24*y)
	case !acrossX:
		return rimOuter, image.Pt(24*x, 8+8*y)
	case !acrossY:
		return rimOuter, image.Pt(8+8*x, 24*y)
	case !m.has(dx, dy):
		return rimInner, image.Pt(32-24*x, 32-24*y)
	default:
		return rimNone, image.Point{}
	}
}
func cobbleQuarters(m townFloorMask) [4]image.Point {
	a := landground.Neighborhood(m.has)
	for q := range a {
		x, y := q%2, q/2
		dx, dy := 2*x-1, 2*y-1
		// Even a whole convex/straight native tile may adjoin a missing *other*
		// diagonal in a junction. Never drop the inward-facing authored notch.
		if m.has(dx, 0) && m.has(0, dy) && !m.has(dx, dy) {
			a[q] = image.Pt(16-8*x, 64-8*y)
			continue
		}
		// An isolated or 1-tile-wide strand needs the inside-facing half of its
		// edge. Four outermost corners of this atlas contain bare dirt alone.
		if !m.has(-1, 0) && !m.has(1, 0) {
			a[q].X -= 8 * dx
		}
		if !m.has(0, -1) && !m.has(0, 1) {
			a[q].Y -= 8 * dy
		}
	}
	return a
}

// Mark only pixels connected to the designated outside/hole. The matte
// color on the warm cobble sheet also occurs INSIDE closed stone outlines.
func floodTownArt(box image.Rectangle, seeds []image.Point, allow func(image.Point) bool) map[image.Point]bool {
	out := map[image.Point]bool{}
	queue := make([]image.Point, 0, box.Dx()*box.Dy())
	add := func(p image.Point) {
		if p.In(box) && !out[p] && allow(p) {
			out[p] = true
			queue = append(queue, p)
		}
	}
	for _, p := range seeds {
		add(p)
	}
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		for _, d := range [...]image.Point{{X: -1}, {X: 1}, {Y: -1}, {Y: 1}} {
			add(p.Add(d))
		}
	}
	return out
}
func floorEdgeSeeds(q image.Rectangle) []image.Point {
	var p []image.Point
	for x := q.Min.X; x < q.Max.X; x++ {
		p = append(p, image.Pt(x, q.Min.Y), image.Pt(x, q.Max.Y-1))
	}
	for y := q.Min.Y; y < q.Max.Y; y++ {
		p = append(p, image.Pt(q.Min.X, y), image.Pt(q.Max.X-1, y))
	}
	return p
}

type townFloorKey struct {
	mask townFloorMask
	x, y int
}
type townFloorPaint struct {
	mode                      string
	continuousRim, riverPorch bool
	fill, outer, inner, sheet *image.NRGBA
	outside                   map[image.Point]bool
	tiles                     map[townFloorKey]*e.Image
	grass                     *image.NRGBA
	grassTiles                map[townFloorMask]*e.Image
}

func (v *townFloorPaint) prepare() {
	if v.mode == "brick_rim" {
		v.outside = floodTownArt(v.outer.Bounds(), floorEdgeSeeds(v.outer.Bounds()), func(p image.Point) bool { return v.outer.NRGBAAt(p.X, p.Y).A == 0 })
		return
	}
	matte := v.sheet.NRGBAAt(0, 0)
	allow := func(p image.Point) bool { return v.sheet.NRGBAAt(p.X, p.Y) == matte }
	top := image.Rect(0, 0, 48, 48)
	outside := floodTownArt(top, floorEdgeSeeds(top), allow)
	for p := range floodTownArt(image.Rect(0, 48, 32, 80), []image.Point{{X: 15, Y: 63}, {X: 16, Y: 63}, {X: 15, Y: 64}, {X: 16, Y: 64}}, allow) {
		outside[p] = true
	}
	for p := range outside {
		v.sheet.SetNRGBA(p.X, p.Y, color.NRGBA{})
	}
}
func (v *townFloorPaint) nativeTile(m townFloorMask, col, row int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	if v.mode == "cobble_3x5" {
		for q, s := range cobbleQuarters(m) {
			a := image.Pt(8*(q%2), 8*(q/2))
			draw.Draw(out, image.Rect(0, 0, 8, 8).Add(a), v.sheet, s, draw.Src)
		}
		return out
	}
	start := image.Pt((col%(v.fill.Bounds().Dx()/16))*16, (row%(v.fill.Bounds().Dy()/16))*16)
	draw.Draw(out, out.Bounds(), v.fill, start, draw.Src)
	for q := range 4 {
		bank, s := brickQuarter(m, q)
		// The artist painted separate colouring where a straight curb meets
		// a recess. Use that donor, not a similar-looking convex straight.
		// Otherwise place the two tangential 8px halves in sheet order.
		if v.continuousRim && bank == rimOuter {
			x, y := q%2, q/2
			dx, dy := 2*x-1, 2*y-1
			h, vert, diag := m.has(dx, 0), m.has(0, dy), m.has(dx, dy)
			switch {
			case !h && vert && diag:
				bank, s = rimInner, image.Pt(32-24*x, 16+8*y)
			case h && !vert && diag:
				bank, s = rimInner, image.Pt(16+8*x, 32-24*y)
			default:
				if s.X == 8 || s.X == 16 {
					s.X = 24 - s.X
				}
				if s.Y == 8 || s.Y == 16 {
					s.Y = 24 - s.Y
				}
			}
		}
		if bank == rimNone {
			continue
		}
		d := image.Pt(8*(q%2), 8*(q/2))
		src := v.inner
		if bank == rimOuter {
			src = v.outer
			for y := 0; y < 8; y++ {
				for x := 0; x < 8; x++ {
					if v.outside[s.Add(image.Pt(x, y))] {
						out.SetNRGBA(d.X+x, d.Y+y, color.NRGBA{})
					}
				}
			}
		}
		draw.Draw(out, image.Rect(0, 0, 8, 8).Add(d), src, s, draw.Over)
	}
	return out
}
func (v *townFloorPaint) tile(mask townFloorMask, col, row int) *e.Image {
	x, y := 0, 0
	if v.fill != nil {
		x = col % (v.fill.Bounds().Dx() / 16)
		y = row % (v.fill.Bounds().Dy() / 16)
	}
	k := townFloorKey{mask, x, y}
	if im := v.tiles[k]; im != nil {
		return im
	}
	im := e.NewImageFromImage(v.nativeTile(mask, x, y))
	v.tiles[k] = im
	return im
}

// The donor is the artist's actual unbacked 3x5 grass edge; retain native
// alpha (including its shadow). The fully connected centre is transparent.
// It is not the opaque Grass_Tiles road/cliff or water-facing atlas.
func townGrassOverlapSource(root *os.Root, q *c.TownGrassOverlap) (*image.NRGBA, error) {
	im := townSourceRegion(root, q.Asset, q.Source)
	if im == nil || im.Bounds().Size() != image.Pt(48, 80) {
		return nil, fmt.Errorf("invalid grass overlap source %s", q.Asset)
	}
	for y := 16; y < 32; y++ {
		for x := 16; x < 32; x++ {
			if im.NRGBAAt(x, y).A != 0 {
				return nil, fmt.Errorf("grass overlap %s: centre must be transparent", q.Asset)
			}
		}
	}
	for _, p := range []image.Point{{0, 0}, {47, 0}, {0, 47}, {47, 47}, {15, 63}} {
		if im.NRGBAAt(p.X, p.Y).A == 0 {
			return nil, fmt.Errorf("grass overlap %s: missing native outer or inner edge", q.Asset)
		}
	}
	return im, nil
}

// CheckTownGrassOverlapArtwork is the same CPU-only check used by the
// content author CLI before it can open a game save.
func CheckTownGrassOverlapArtwork(root *os.Root, q *c.TownGrassOverlap) error {
	_, err := townGrassOverlapSource(root, q)
	return err
}

// Native artist edges are broad: a one-cell knee with a missing diagonal
// can get four opaque corners. If the atlas would hide the entire road,
// take the inward 4px strip of those *same* native edge donors. This keeps
// a visible centre on such narrow custom routes without cutting a flat
// rectangular window into the grass, recolouring it, or moving the road.
func grassQuarterSources(mask townFloorMask, inset int) [4]image.Point {
	a := cobbleQuarters(mask)
	if inset == 0 {
		return a
	}
	for q, s := range a {
		dx, dy := 2*(q%2)-1, 2*(q/2)-1
		h, v, d := mask.has(dx, 0), mask.has(0, dy), mask.has(dx, dy)
		inward := h && v && !d
		if !h || inward {
			s.X -= inset * dx
		}
		if !v || inward {
			s.Y -= inset * dy
		}
		a[q] = s
	}
	return a
}
func (v *townFloorPaint) nativeGrassTile(mask townFloorMask) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	if mask == 255 || v.grass == nil {
		return out
	}
	for _, inset := range []int{0, 4} {
		for q, s := range grassQuarterSources(mask, inset) {
			a := image.Pt(8*(q%2), 8*(q/2))
			draw.Draw(out, image.Rect(0, 0, 8, 8).Add(a), v.grass, s, draw.Src)
		}
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				if out.NRGBAAt(x, y).A < 255 {
					return out
				}
			}
		}
	}
	// A malformed substitute that paints even all inward donors must not
	// hide the path. The validated bundled grass never needs this fallback.
	return image.NewNRGBA(out.Bounds())
}
func (v *townFloorPaint) grassTile(mask townFloorMask) *e.Image {
	if mask == 255 || v.grass == nil {
		return nil
	}
	if im := v.grassTiles[mask]; im != nil {
		return im
	}
	if v.grassTiles == nil {
		v.grassTiles = make(map[townFloorMask]*e.Image)
	}
	im := e.NewImageFromImage(v.nativeGrassTile(mask))
	v.grassTiles[mask] = im
	return im
}

func (g *riverGame) loadTownFloors(root *os.Root, t *c.TownSpec) error {
	m := &g.townGround
	for _, p := range m.paints {
		for _, im := range p.tiles {
			im.Deallocate()
		}
		for _, im := range p.grassTiles {
			im.Deallocate()
		}
	}
	m.spec = nil
	m.paints = make(map[string]*townFloorPaint, len(t.FloorMaterials))
	for _, p := range t.FloorMaterials {
		v := &townFloorPaint{mode: p.Mode, continuousRim: p.ContinuousRim, tiles: make(map[townFloorKey]*e.Image)}
		get := func(q *[4]int) (*image.NRGBA, error) {
			if q == nil {
				return nil, nil
			}
			im := townSourceRegion(root, p.Asset, *q)
			if im == nil {
				return nil, fmt.Errorf("town floor %s: invalid crop in %s", p.ID, p.Asset)
			}
			return im, nil
		}
		var err error
		if v.fill, err = get(p.Fill); err != nil {
			return err
		}
		if v.outer, err = get(p.Outer); err != nil {
			return err
		}
		if v.inner, err = get(p.Inner); err != nil {
			return err
		}
		if v.sheet, err = get(p.Sheet); err != nil {
			return err
		}
		if q := p.GrassOverlap; q != nil {
			v.grass, err = townGrassOverlapSource(root, q)
			if err != nil {
				return fmt.Errorf("town floor %s: %w", p.ID, err)
			}
		}
		v.prepare()
		if supportsRiverPorch(p) {
			v.prepareRiverPorch()
		}
		m.paints[p.ID] = v
	}
	return nil
}
