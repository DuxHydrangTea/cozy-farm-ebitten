package desktop

import (
	"image"
	"os"

	"cozyfarm.local/golang/internal/landground"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverPenTrough  = "pen.decor.trough"
	riverPenEggNest = "pen.decor.nest-egg"
)

var coopNestAnchors = [...]image.Point{{X: -19, Y: -53}, {X: 0, Y: -53}, {X: 19, Y: -53}}

func riverPenEggNests(o r.Object) int {
	if o.Kind != r.Coop {
		return 0
	}
	n := 0
	for _, a := range o.Herd {
		n += a.Goods
	}
	return max(0, min(len(coopNestAnchors), n))
}

type penProp struct {
	kind r.Kind
	x, y int // Native-pixel contact point relative to the pen anchor.
}

var barnProps = [...]penProp{
	{r.Hay, 39, -48}, {r.Hay, 47, -35}, {r.Barrel, 49, -54},
	{r.Lamp, -26, 22},
}
var coopProps = [...]penProp{
	{r.Hay, 30, -45}, {r.Barrel, 34, -59},
}

func riverPenProps(k r.Kind) []penProp {
	switch k {
	case r.Barn:
		return barnProps[:]
	case r.Coop:
		return coopProps[:]
	}
	return nil
}

// These are visual overlays only; rail and building ground shapes remain
// the sole movement blockers. Assets are never added to save data or stock.
func riverPenDirt(kind r.Kind, dr, dc int) bool {
	switch kind {
	case r.Barn:
		return dc == 0 && dr >= -3 && dr <= 1 ||
			dr == -3 && dc >= -2 && dc <= 0
	case r.Coop:
		return dc == 0 && dr >= -2 && dr <= 1 ||
			dr == -2 && dc >= 0 && dc <= 2 ||
			dr == -1 && dc == 2
	}
	return false
}

func (g *riverGame) penVisualCell(p r.Cell, owner int) bool {
	if !p.Valid() || r.Land(p) != r.Grass {
		return false
	}
	if _, field := g.s.Fields[p.ID()]; field {
		return false
	}
	i := g.s.Index(p)
	return i < 0 || i == owner
}

func (g *riverGame) drawRiverPenGround(ox, oy int) {
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		v := o.Anchor()
		if x, y := int(v.X)-ox, int(v.Y)-oy; x < -90 || x > 730 || y < -48 || y > 480 {
			continue
		}
		dirt := func(p r.Cell) bool {
			return riverPenDirt(o.Kind, p.Row-o.Foot.Row, p.Col-o.Foot.Col) &&
				!r.PenRailPresent(o, p) && g.penVisualCell(p, i)
		}
		for dr := -3; dr <= 1; dr++ {
			for dc := -2; dc <= 2; dc++ {
				p := o.Foot.Add(dr, dc)
				if !dirt(p) {
					continue
				}
				x, y := p.Col*r.Tile-ox, p.Row*r.Tile-oy
				parts := landground.Neighborhood(func(dx, dy int) bool { return dirt(p.Add(dy, dx)) })
				for q, src := range parts {
					blitRiver(g.view, cutRiver(g.art["edge"], src.X, src.Y, 8, 8), x+q%2*8, y+q/2*8, 1)
				}
			}
		}

		// Low plants are ground detail just like the farm's existing meadow.
		// Keep authored flowers outside the pen and away from the gate.
		cells, key := [...]r.Cell{o.Foot.Add(-1, -3), o.Foot.Add(-2, 3), o.Foot.Add(-3, 2)}, "tuft"
		if o.Kind == r.Coop {
			cells, key = [...]r.Cell{o.Foot.Add(1, -2), o.Foot.Add(1, 2), o.Foot.Add(-1, 4)}, "daisy"
		}
		for j, p := range cells {
			if g.penVisualCell(p, i) && !r.PenRailPresent(o, p) && !dirt(p) {
				f := (g.frame/13 + 3*j) % 8
				g.meadowBrush(p, key, f*r.Tile, 0, p.Col*r.Tile-ox, p.Row*r.Tile-oy, 0, 0, key == "daisy")
			}
		}
	}
}

// Optional in slim installations. The original, verified frame comes from
// internal/penart/spec.go; the version/path and rectangle are not inferred.
func (g *riverGame) loadRiverPenDecor(root *os.Root) {
	const path = "Outdoor decoration/Water_Troughs.png"
	if sheet := localart.ReadPNG(root, path, 96, 32); sheet != nil {
		src := e.NewImageFromImage(sheet)
		g.art[riverPenTrough] = cutRiver(src, 64, 0, 32, 16)
		g.artSourcePaths[riverPenTrough] = path
	}
	// The egg frame is verified in the Odin project's farm_care_nest.odin.
	// Do not infer an empty-nest frame from the rest of the atlas.
	const nests = "Outdoor decoration/Nests.png"
	if sheet := localart.ReadPNG(root, nests, 48, 64); sheet != nil {
		src := e.NewImageFromImage(sheet)
		g.art[riverPenEggNest] = cutRiver(src, 0, 16, 16, 16)
		g.artSourcePaths[riverPenEggNest] = nests
	}
}

func (g *riverGame) queueRiverPenProps(i int, o r.Object, ox, oy int, alpha float32, lampKey string, add func(int, func())) {
	v := o.Anchor()
	for _, p := range riverPenProps(o.Kind) {
		spec := r.ObjectSpecFor(p.kind)
		sprite := g.art[spec.Sprite]
		if p.kind == r.Lamp && g.art[lampKey] != nil {
			sprite = g.art[lampKey]
		}
		x, y := int(v.X)+p.x, int(v.Y)+p.y
		if sprite == nil || !g.penVisualCell(r.At(y/r.Tile, x/r.Tile), i) {
			continue
		}
		add(y, func() {
			blitRiver(g.view, sprite, x-ox-sprite.Bounds().Dx()/2, y-oy-sprite.Bounds().Dy(), alpha)
		})
	}
	if sprite := g.art[riverPenEggNest]; sprite != nil {
		for _, nest := range coopNestAnchors[:riverPenEggNests(o)] {
			at := image.Pt(int(v.X), int(v.Y)).Add(nest)
			if g.penVisualCell(r.At(at.Y/r.Tile, at.X/r.Tile), i) {
				add(at.Y, func() {
					blitRiver(g.view, sprite, at.X-ox-8, at.Y-oy-14, alpha)
				})
			}
		}
	}
	if sprite := g.art[riverPenTrough]; sprite != nil {
		rx, ry := -43, -40
		if o.Kind == r.Coop {
			// A 32px sprite reaches x=-45 here; stay inside the
			// x=-48 side rail and between the animal lanes at y=-48/-32.
			rx, ry = -29, -40
		}
		at := image.Pt(int(v.X)+rx, int(v.Y)+ry)
		if g.penVisualCell(r.At(at.Y/r.Tile, at.X/r.Tile), i) {
			add(at.Y, func() {
				blitRiver(g.view, sprite, at.X-ox-16, at.Y-oy-14, alpha)
			})
		}
	}
}
