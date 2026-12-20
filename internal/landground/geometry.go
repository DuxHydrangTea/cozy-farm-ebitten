// Package landground projects the source road footprints as native-resolution
// artwork. It is render data only and never participates in physics or targets.
package landground

import (
	"image"

	"cozyfarm.local/golang/internal/world"
)

const (
	Tile = 16
	Half = 8
	cols = (world.WorldW + Tile - 1) / Tile
	rows = (world.WorldH + Tile - 1) / Tile
)

var viewport = image.Rect(0, 0, world.WorldW, world.WorldH)

type Box struct{ X, Y, W, H int }

func (b Box) rect() image.Rectangle { return image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H) }

// Same footprint, anchors and connections as Odin render.odin art_farm_paths.
// Town's original horizontal links and full five counter approaches are kept.
func RoadBoxes(area world.Area) []Box {
	switch area {
	case world.Farm:
		b := []Box{{127, 363, 1380, 53}, {211, 296, 78, 107}, {1359, 378, 106, 231}, {267, 394, 52, 420}, {289, 744, 1090, 59}, {930, 409, 48, 346}, {1369, 478, 139, 65}}
		for i := 1; i <= 4; i++ {
			p := world.PenPos(i)
			b = append(b, Box{int(p.X) - 16, int(p.Y) + 28, 32, 202})
		}
		return b
	case world.Town:
		b := []Box{{355, 292, 851, 56}, {500, 689, 592, 54}, {106, 463, 1394, 95}, {710, 371, 198, 89}, {792, 451, 34, 17}}
		for _, p := range world.Stalls {
			if p.Y < 500 {
				b = append(b, Box{int(p.X) - 28, int(p.Y) - 17, 56, 206})
			} else {
				b = append(b, Box{int(p.X) - 28, 513, 56, 211})
			}
		}
		return b
	}
	return nil
}

type grid [rows][cols]bool

func roadGrid(area world.Area) (g grid) {
	paint := func(b Box) {
		// The verified 16px edge tiles put their outer 8px on grass. Reserve
		// that shoulder outside each road box so a 32px pen walk stays clear.
		q := b.rect().Inset(-Half).Intersect(viewport)
		for y := q.Min.Y / Tile; y*Tile < q.Max.Y; y++ {
			for x := q.Min.X / Tile; x*Tile < q.Max.X; x++ {
				p := image.Pt(x*Tile+Half, min(world.WorldH-1, y*Tile+Half))
				if p.In(q) {
					g[y][x] = true
				}
			}
		}
	}
	for i, b := range RoadBoxes(area) {
		if area == world.Farm && i >= 7 {
			// The source's opaque grass hid the previous track inside the pen.
			// Reveal a modest worn threshold in front of each open gate, not a
			// lengthy beige stick that reaches all the way to its feeding area.
			b.Y += 50
			b.H -= 50
			p := world.PenPos(i - 6)
			paint(Box{int(p.X) - 23, int(p.Y) + 70, 46, 26})
		}
		paint(b)
	}
	return
}
func (g *grid) road(c, r int) bool      { return c >= 0 && r >= 0 && c < cols && r < rows && g[r][c] }
func tileRect(x, y int) image.Rectangle { return image.Rect(x*Tile, y*Tile, (x+1)*Tile, (y+1)*Tile) }

// quarter returns the authored 8 px quadrant, never a stretched or mirrored
// whole tile. Connections are calculated from the immutable merged road grid.
// The separate inside-corner chips are in rows 8–9 of each seasonal atlas.
func (g *grid) quarter(c, r, qx, qy int) image.Rectangle {
	dx, dy := 2*qx-1, 2*qy-1
	vx, vy := g.road(c+dx, r), g.road(c, r+dy)
	tx, ty := 1, 6
	switch {
	case !vx && !vy:
		tx, ty = 1+dx, 6+dy
	case !vx:
		tx = 1 + dx
	case !vy:
		ty = 6 + dy
	case !g.road(c+dx, r+dy):
		tx, ty = 1-qx, 9-qy
	}
	x, y := tx*Tile+qx*Half, ty*Tile+qy*Half
	return image.Rect(x, y, x+Half, y+Half)
}

// Whole native tiles preserve the authored corner's painted texture in all
// four quadrants. Mixed junctions still resolve their quadrants independently.
func (g *grid) corner(c, r int) (src image.Point, ok bool) {
	n, e, s, w := g.road(c, r-1), g.road(c+1, r), g.road(c, r+1), g.road(c-1, r)
	switch {
	case n && e && !s && !w:
		return image.Pt(0, 7*Tile), true
	case n && !e && !s && w:
		return image.Pt(2*Tile, 7*Tile), true
	case !n && e && s && !w:
		return image.Pt(0, 5*Tile), true
	case !n && !e && s && w:
		return image.Pt(2*Tile, 5*Tile), true
	case n && e && s && w:
		count := 0
		for _, d := range [...]image.Point{{X: -1, Y: -1}, {X: 1, Y: -1}, {X: -1, Y: 1}, {X: 1, Y: 1}} {
			if g.road(c+d.X, r+d.Y) {
				continue
			}
			count++
			src = image.Pt((1-d.X)/2*Tile, (17-d.Y)/2*Tile)
		}
		return src, count == 1
	}
	return image.Point{}, false
}
func (g *grid) center(c, r int) bool {
	for y := -1; y <= 1; y++ {
		for x := -1; x <= 1; x++ {
			if !g.road(c+x, r+y) {
				return false
			}
		}
	}
	return true
}
func FarmGatePave() Box { p := world.GateFarm; return Box{int(p.X) - 43, int(p.Y) - 3, 86, 26} }
func FountainPave() Box { p := world.FountainPos; return Box{int(p.X) - 17, int(p.Y) + 34, 34, 17} }
func TownLanePave() Box { return Box{108, 477, 1390, 67} }

// Join the original plaza apron to the stone avenue using the same tile
// origin, rather than leaving an isolated rectangle at the noticeboard.
func FountainPaveLink() Box {
	p := FountainPave()
	return Box{p.X, p.Y + p.H, p.W, TownLanePave().Y - (p.Y + p.H) + 1}
}

// The original plaza bounds are x710..908, y371..460. The apron is inset
// and stepped at its corners; only its short existing south approach
// crosses the last open grass line to the avenue. All pieces use one
// native pavement origin so adjacent floor pieces meet without seams.
func PlazaApron() [3]Box {
	return [3]Box{{740, 405, 142, 65}, {730, 421, 169, 45}, {744, 460, 140, 18}}
}

type Stamp struct{ Src, Dst image.Rectangle }

func Pavement(b Box) (out []Stamp) {
	q := b.rect().Intersect(viewport)
	if q.Empty() {
		return
	}
	for y := q.Min.Y / Tile; y*Tile < q.Max.Y; y++ {
		for x := q.Min.X / Tile; x*Tile < q.Max.X; x++ {
			cell := tileRect(x, y)
			dst := cell.Intersect(q)
			src := dst.Sub(cell.Min).Add(image.Pt(x%2*Tile, y%2*Tile))
			out = append(out, Stamp{src, dst})
		}
	}
	return
}

const BasinSide = 66

func patchAxis(i, extent int) (band, offset, size int) {
	last := (extent+Tile-1)/Tile - 1
	switch i {
	case 0:
		return 0, 0, Tile
	case last:
		return 2, extent - Tile, Tile
	}
	return 1, i * Tile, min(Tile, extent-Tile-i*Tile)
}
func FountainBasin() (out []Stamp) {
	p := world.FountainPos
	origin := image.Pt(int(p.X)-BasinSide/2, int(p.Y)-BasinSide/2)
	return Basin(origin)
}
func Basin(origin image.Point) (out []Stamp) {
	n := (BasinSide + Tile - 1) / Tile
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			tx, x, w := patchAxis(c, BasinSide)
			ty, y, h := patchAxis(r, BasinSide)
			a := image.Rect(tx*Tile, ty*Tile, tx*Tile+w, ty*Tile+h)
			b := image.Rect(x, y, x+w, y+h).Add(origin)
			out = append(out, Stamp{a, b})
		}
	}
	return
}
