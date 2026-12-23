package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
	"slices"
)

// Only accepted movement reaches this bounded renderer-local history. Keeping
// the segments rather than polluting every tile also works for offset sprites.
type footStep struct {
	a, b  world.Vec
	tick  uint64
	start bool
}
type riverFootTrail struct {
	owner                  *r.State
	town                   bool
	tick                   uint64
	log                    [48]footStep
	head, n                int
	last                   world.Vec
	minX, maxX, minY, maxY float64
	quiet                  bool
}

func (t *riverFootTrail) advance(s *r.State) {
	if s == nil {
		return
	}
	if t.owner != s || t.town != s.InTown() {
		*t = riverFootTrail{owner: s, town: s.InTown(), quiet: t.quiet}
	}
	t.tick++
	if t.n > 0 && t.tick-t.log[(t.head+47)%48].tick >= 48 {
		t.n = 0
	}
}
func (t *riverFootTrail) walk(s *r.State, a, b world.Vec) {
	spec := rc.Active().Terrain.FootBrush
	if s == nil || spec == nil || !spec.Enabled || t.quiet || a == b {
		return
	}
	if t.owner != s || t.town != s.InTown() {
		t.advance(s)
	}
	if world.Dist2(a, b) > 64 {
		t.n = 0
		return
	} // teleports are not footfalls
	start := t.n == 0 || t.tick-t.log[(t.head+47)%48].tick > 1 || t.last != a
	t.log[t.head] = footStep{a, b, t.tick, start}
	t.head = (t.head + 1) % 48
	t.n = min(t.n+1, 48)
	t.last = b
	// A few live steps occupy a small rectangle even when hundreds of meadow
	// decorations are visible; only plants near this trail need segment tests.
	t.minX, t.maxX, t.minY, t.maxY = a.X, a.X, a.Y, a.Y
	for i := 0; i < t.n; i++ {
		s := t.log[(t.head+48-t.n+i)%48]
		t.minX = min(t.minX, s.a.X, s.b.X)
		t.maxX = max(t.maxX, s.a.X, s.b.X)
		t.minY = min(t.minY, s.a.Y, s.b.Y)
		t.maxY = max(t.maxY, s.a.Y, s.b.Y)
	}
}
func footHit(a, b world.Vec, l, top, h, bt float64) bool {
	lo, hi := 0., 1.
	for _, v := range [2][4]float64{{a.X, b.X - a.X, l, h}, {a.Y, b.Y - a.Y, top, bt}} {
		if v[1] == 0 {
			if v[0] < v[2] || v[0] > v[3] {
				return false
			}
			continue
		}
		s, e := (v[2]-v[0])/v[1], (v[3]-v[0])/v[1]
		if s > e {
			s, e = e, s
		}
		lo = max(lo, s)
		hi = min(hi, e)
		if lo > hi {
			return false
		}
	}
	return true
}
func (t *riverFootTrail) displacement(x, y int, p rc.BrushProfile, sole rc.SoleSpec) float64 {
	if t.quiet || t.n == 0 || p.Tip == 0 {
		return 0
	}
	// Minkowski sum of rooted plant and native player sole (not sprite bounds).
	l, top, h, bt := float64(x-p.Width-sole.Right), float64(y-p.Depth-sole.Bottom), float64(x+p.Width-sole.Left), float64(y+p.Depth-sole.Top)
	if h < t.minX || l > t.maxX || bt < t.minY || top > t.maxY {
		return 0
	}
	var found bool
	var contact uint64
	dir := 0.
	for i := 0; i < t.n; i++ {
		s := t.log[(t.head+48-t.n+i)%48]
		if !s.start && s.a.X >= l && s.a.X <= h && s.a.Y >= top && s.a.Y <= bt {
			continue
		}
		if !footHit(s.a, s.b, l, top, h, bt) || found && s.tick-contact < 8 {
			continue
		}
		delta := s.b.Sub(s.a)
		dx := delta.X
		if math.Abs(dx) < math.Abs(delta.Y)*.35 {
			dx = .65 * math.Copysign(1, delta.Y)
		} else {
			dx = math.Copysign(1, dx)
		}
		found, contact, dir = true, s.tick, dx
	}
	if !found {
		return 0
	}
	age := float64(t.tick-contact) * 1000 / 60
	f := age / float64(p.Settle)
	if f >= 1 {
		return 0
	}
	// Two frames of onset, a short hold, then a smooth, critically damped-looking return.
	attack := min(1, (age+1000./60)/34)
	u := max(0, (f-.19)/.81)
	return dir * float64(p.Tip) * attack * (1 - u*u*(3-2*u))
}

type brushShape struct{ x, top, root int }

func measureBrush(im image.Image, rect image.Rectangle) (brushShape, bool) {
	minY, maxY := rect.Max.Y, rect.Min.Y-1
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a >= 0x1000 {
				minY = min(minY, y)
				maxY = max(maxY, y)
			}
		}
	}
	if maxY <= minY {
		return brushShape{}, false
	}
	sx, cnt := 0, 0
	for y := max(minY, maxY-1); y <= maxY; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a >= 0x1000 {
				sx += x - rect.Min.X
				cnt++
			}
		}
	}
	return brushShape{sx / max(1, cnt), minY - rect.Min.Y, maxY - rect.Min.Y}, true
}

type brushShapeID struct {
	key  string
	rect image.Rectangle
}

func (g *riverGame) rememberBrush(key string, im image.Image, rect image.Rectangle) {
	if g.brushShapes == nil {
		g.brushShapes = map[brushShapeID]brushShape{}
	}
	if q, ok := measureBrush(im, rect); ok {
		g.brushShapes[brushShapeID{key, rect}] = q
	}
}
func (g *riverGame) nativeBrush(dst, src *e.Image, key string, x, y, wx, wy int, flower bool, alpha float32) {
	spec := rc.Active().Terrain.FootBrush
	q, ok := g.brushShapes[brushShapeID{key, src.Bounds()}]
	if !ok || spec == nil || !spec.Enabled || g.footBrush.n == 0 {
		blitRiver(dst, src, x, y, alpha)
		return
	}
	profile := spec.Grass
	if flower {
		profile = spec.Flower
	}
	dx := g.footBrush.displacement(wx+q.x, wy+q.root, profile, rc.Active().Terrain.PlayerSole)
	if math.Abs(dx) < .5 {
		blitRiver(dst, src, x, y, alpha)
		return
	}
	// Translate runs of source rows by whole native texels. Never resample the
	// next atlas frame, stretch a stem, or clip foliage at a tile boundary.
	h := src.Bounds().Dy()
	offset := func(row int) int {
		f := max(0., min(1., float64(q.root-1-row)/float64(max(1, q.root-1-q.top))))
		return int(math.Round(dx * f))
	}
	for row := 0; row < h; {
		shift := offset(row)
		end := row + 1
		for end < h && offset(end) == shift {
			end++
		}
		blitRiver(dst, cutRiver(src, 0, row, src.Bounds().Dx(), end-row), x+shift, y+row, alpha)
		row = end
	}
}
func (g *riverGame) meadowBrush(p r.Cell, key string, sx, sy, x, y, dx, dy int, flower bool) {
	src := cutRiver(g.art[key], sx, sy, 16, 16)
	g.nativeBrush(g.view, src, key, x+dx, y+dy, p.Col*16+dx, p.Row*16+dy, flower, 1)
}
func (g *riverGame) cropBrush(p r.Cell, f r.Plot) float64 {
	spec := rc.Active().Terrain.FootBrush
	if spec == nil || !spec.Enabled || f.Crop.Orchard() && f.Growth >= .5 {
		return 0
	}
	q := spec.Young
	if f.Growth >= .5 {
		q = spec.Mature
	}
	return g.footBrush.displacement(p.Col*16+8, p.Row*16+12, q, rc.Active().Terrain.PlayerSole)
}
func townBrushFlower(s string) bool {
	b := rc.Active().Terrain.FootBrush
	return b != nil && b.Enabled && slices.Contains(b.TownFlowers, s)
}
