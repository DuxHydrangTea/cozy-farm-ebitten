package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"image/color"
)

func dockAtlasExtent(d *c.DockSpec) image.Point {
	var pt image.Point
	add := func(q [4]int) { pt.X = max(pt.X, q[0]+q[2]); pt.Y = max(pt.Y, q[1]+q[3]) }
	for _, q := range d.DeckRows {
		add(q)
	}
	for _, t := range d.Trim {
		add(t.Source)
	}
	return pt
}
func dockBoatTopLeft(deck image.Rectangle, d *c.DockSpec) image.Point {
	return image.Pt(deck.Max.X+d.BoatOffset[0], deck.Min.Y+d.BoatOffset[1])
}

// This atlas has a flat two-color water matte outside some wood components.
// Key ONLY those explicit opaque colors in trim copies. Original support art,
// deck floor, boat shadow and actual animated water otherwise remain untouched.
func keyDockMatte(src image.Image, bounds image.Rectangle, keys [][3]uint8) *image.NRGBA {
	keyed := make(map[[3]uint8]bool, len(keys))
	for _, k := range keys {
		keyed[k] = true
	}
	dst := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
			if c.A == 255 && keyed[[3]uint8{c.R, c.G, c.B}] {
				continue
			}
			dst.SetNRGBA(x, y, c)
		}
	}
	return dst
}

type dockStamp struct{ source, dest image.Rectangle }

func dockStamps(deck image.Rectangle, spec *c.DockSpec, land func(r.Cell) r.Terrain, yield func(dockStamp)) {
	for _, t := range spec.Trim {
		q := t.Source
		src := image.Rect(q[0], q[1], q[0]+q[2], q[1]+q[3])
		for n := 0; n < t.Count; n++ {
			pos := deck.Min.Add(image.Pt(t.Offset[0]+n*t.RepeatX, t.Offset[1]))
			rect := image.Rectangle{Min: pos, Max: pos.Add(src.Size())}
			if t.WaterOnly {
				ok := true
				if t.Edge == "east" {
					for row := rect.Min.Y / r.Tile; row <= (rect.Max.Y-1)/r.Tile; row++ {
						ok = ok && land(r.At(row, deck.Max.X/r.Tile)) == r.Water
					}
				} else {
					for col := rect.Min.X / r.Tile; col <= (rect.Max.X-1)/r.Tile; col++ {
						ok = ok && land(r.At(deck.Max.Y/r.Tile, col)) == r.Water
					}
				}
				if !ok {
					continue
				}
			}
			yield(dockStamp{src, rect})
		}
	}
}
func (g *riverGame) drawLakeDockTrim(ox, oy int, trace *riverTileSourceTrace) {
	if g.dockTrim == nil {
		return
	}
	view := image.Rect(ox, oy, ox+g.view.Bounds().Dx(), oy+g.view.Bounds().Dy())
	deck := r.DockBounds()
	if !deck.Inset(-2 * r.Tile).Overlaps(view) {
		return
	}
	aim := image.Rect(g.aim.Col*r.Tile, g.aim.Row*r.Tile, (g.aim.Col+1)*r.Tile, (g.aim.Row+1)*r.Tile)
	dockStamps(deck, c.Active().Terrain.Dock, r.Land, func(s dockStamp) {
		if !s.dest.Overlaps(view) {
			return
		}
		q := s.source
		im := cutRiver(g.dockTrim, q.Min.X, q.Min.Y, q.Dx(), q.Dy())
		blitRiver(g.view, im, s.dest.Min.X-ox, s.dest.Min.Y-oy, 1)
		if trace != nil {
			if clipped := s.dest.Intersect(aim); !clipped.Empty() {
				trace.note(riverTilePart{key: "dock", bounds: clipped.Sub(s.dest.Min).Add(q.Min)}, true)
			}
		}
	})
}
