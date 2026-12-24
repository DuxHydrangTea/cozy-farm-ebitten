package river

import (
	"image"
	"sort"
	"sync"
	"sync/atomic"

	rivercontent "cozyfarm.local/golang/content/river"
)

// ShoreFace is a filled convex polygon (clockwise in screen coordinates).
// Coordinates are native world pixels; only the first N vertices are used.
// Faces tessellate the blocked area. Draw ShoreSegments for its outer edge.
type ShoreFace struct {
	Points [8]image.Point
	N      int
}
type shoreRange struct {
	start int
	n     uint8
}
type coastEdge struct {
	a, b   image.Point
	bounds image.Rectangle
}

const coastBucket = 16 * Tile
const coastCols = (Cols*Tile + coastBucket - 1) / coastBucket
const coastRows = (Rows*Tile + coastBucket - 1) / coastBucket

type coastMesh struct {
	spec  *rivercontent.TerrainSpec
	cells [Size]shoreRange
	faces []ShoreFace
	edges []coastEdge
	bins  [coastRows * coastCols][]int
}

var activeCoast atomic.Pointer[coastMesh]
var coastMu sync.Mutex

func currentCoast() *coastMesh {
	spec := &rivercontent.Active().Terrain
	if g := activeCoast.Load(); g != nil && g.spec == spec {
		return g
	}
	coastMu.Lock()
	defer coastMu.Unlock()
	if g := activeCoast.Load(); g != nil && g.spec == spec {
		return g
	}
	g := makeCoastMesh(spec)
	activeCoast.Store(g)
	return g
}
func (f *ShoreFace) add(p image.Point) {
	if f.N == 0 || f.Points[f.N-1] != p {
		f.Points[f.N] = p
		f.N++
	}
}
func rectFace(l, t, r, b int) ShoreFace {
	return ShoreFace{N: 4, Points: [8]image.Point{{X: l, Y: t}, {X: r, Y: t}, {X: r, Y: b}, {X: l, Y: b}}}
}
func (f ShoreFace) area2() int {
	a := 0
	for i := 0; i < f.N; i++ {
		p, q := f.Points[i], f.Points[(i+1)%f.N]
		a += p.X*q.Y - q.X*p.Y
	}
	return a
}

// Clip features to their simulation tile. Shared atlas/art cells may
// visualize grass inside water but no new blocker is permitted across an
// originally dry building lane, bridge deck or dock cell.
func clipShoreFace(f ShoreFace, box image.Rectangle) ShoreFace {
	for side := range 4 {
		if f.N < 3 {
			return ShoreFace{}
		}
		var out ShoreFace
		axis := func(p image.Point) int {
			if side%2 == 0 {
				return p.X
			}
			return p.Y
		}
		limit := [4]int{box.Min.X, box.Min.Y, box.Max.X, box.Max.Y}[side]
		inside := func(n int) bool {
			if side < 2 {
				return n >= limit
			}
			return n <= limit
		}
		prev := f.Points[f.N-1]
		a := axis(prev)
		was := inside(a)
		for i := 0; i < f.N; i++ {
			p := f.Points[i]
			b := axis(p)
			in := inside(b)
			if in != was {
				// The half-tile mesh uses strictly axial or 45-degree
				// edges, hence all intersections with tile boundaries land
				// at exact integer world coordinates (no rounding seams).
				out.add(image.Pt(prev.X+(p.X-prev.X)*(limit-a)/(b-a), prev.Y+(p.Y-prev.Y)*(limit-a)/(b-a)))
			}
			if in {
				out.add(p)
			}
			prev, a, was = p, b, in
		}
		if out.N > 1 && out.Points[0] == out.Points[out.N-1] {
			out.N--
		}
		f = out
	}
	if f.N < 3 || f.area2() <= 0 {
		return ShoreFace{}
	}
	return f
}

// March a shared 16x16 dual-grid patch between the centers of four map cells.
// Crossing offsets depend only on their two incident wet/dry corners, so the
// neighbouring patch meets at exactly the same vertex. No atlas pixels enter
// this calculation. The two possible diagonal saddles keep water tips apart.
func marchCoast(p image.Point, mask uint8, inset int) (faces [2]ShoreFace, n int) {
	corner := [4]image.Point{p, p.Add(image.Pt(Tile, 0)), p.Add(image.Pt(Tile, Tile)), p.Add(image.Pt(0, Tile))}
	wet := func(i int) bool { return mask&(1<<i) != 0 }
	cross := func(i int) image.Point {
		a, b := corner[i], corner[(i+1)%4]
		d := Tile/2 - inset
		if !wet(i) {
			d = Tile/2 + inset
		}
		return image.Pt(a.X+(b.X-a.X)*d/Tile, a.Y+(b.Y-a.Y)*d/Tile)
	}
	if mask == 5 || mask == 10 {
		for j := range 4 {
			if wet(j) {
				f := &faces[n]
				f.add(corner[j])
				f.add(cross(j))
				f.add(cross((j + 3) % 4))
				n++
			}
		}
		return
	}
	f := &faces[0]
	for j := range 4 {
		if wet(j) {
			f.add(corner[j])
		}
		if wet(j) != wet((j+1)%4) {
			f.add(cross(j))
		}
	}
	if f.N != 0 {
		n = 1
	}
	return
}

type lineKey struct{ axis, c int }
type edgeEvent struct{ v, delta int }
type edgeIndex map[lineKey][]edgeEvent

func (idx edgeIndex) add(a, b image.Point) {
	if a == b {
		return
	}
	k := lineKey{}
	u, v := a.X, b.X
	switch {
	case a.Y == b.Y:
		k.c = a.Y
	case a.X == b.X:
		k.axis = 1
		k.c = a.X
		u, v = a.Y, b.Y
	case b.X-a.X == b.Y-a.Y:
		k.axis = 2
		k.c = a.Y - a.X
	default:
		k.axis = 3
		k.c = a.X + a.Y
	}
	sign := 1
	if v < u {
		u, v = v, u
		sign = -1
	}
	idx[k] = append(idx[k], edgeEvent{u, sign}, edgeEvent{v, -sign})
}
func (k lineKey) pt(n int) image.Point {
	switch k.axis {
	case 0:
		return image.Pt(n, k.c)
	case 1:
		return image.Pt(k.c, n)
	case 2:
		return image.Pt(n, k.c+n)
	default:
		return image.Pt(n, k.c-n)
	}
}
func (m *coastMesh) addEdge(a, b image.Point) {
	e := coastEdge{a: a, b: b, bounds: image.Rect(min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X)+1, max(a.Y, b.Y)+1)}
	id := len(m.edges)
	m.edges = append(m.edges, e)
	for y := max(0, e.bounds.Min.Y/coastBucket); y <= min(coastRows-1, (e.bounds.Max.Y-1)/coastBucket); y++ {
		for x := max(0, e.bounds.Min.X/coastBucket); x <= min(coastCols-1, (e.bounds.Max.X-1)/coastBucket); x++ {
			j := y*coastCols + x
			m.bins[j] = append(m.bins[j], id)
		}
	}
}

// Opposing signed spans cancel (even when split differently at a dock).
// Adjacent visible intervals on the same line are fused into one long chord.
func (idx edgeIndex) finish(addEdge func(image.Point, image.Point)) {
	keys := make([]lineKey, 0, len(idx))
	for k := range idx {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { a, b := keys[i], keys[j]; return a.axis < b.axis || a.axis == b.axis && a.c < b.c })
	for _, k := range keys {
		e := idx[k]
		sort.Slice(e, func(i, j int) bool { return e[i].v < e[j].v })
		winding, start := 0, 0
		for i := 0; i < len(e); {
			x := e[i].v
			next := winding
			for i < len(e) && e[i].v == x {
				next += e[i].delta
				i++
			}
			if winding == 0 && next != 0 {
				start = x
			}
			if winding != 0 && next == 0 {
				addEdge(k.pt(start), k.pt(x))
			}
			winding = next
		}
	}
}

// Shared dual-grid emission: only the callers' wet-neighbour maps differ.
func emitBankFaces(p Cell, full bool, inset int, wet func(Cell) bool, add func(ShoreFace)) {
	minX, minY := p.Col*Tile, p.Row*Tile
	if full {
		add(rectFace(minX, minY, minX+Tile, minY+Tile))
		return
	}
	for q := range 4 {
		vx, vy := p.Col+q%2, p.Row+q/2
		var mask uint8
		for j, c := range [4]Cell{At(vy-1, vx-1), At(vy-1, vx), At(vy, vx), At(vy, vx-1)} {
			if wet(c) {
				mask |= 1 << j
			}
		}
		faces, n := marchCoast(image.Pt(vx*Tile-Tile/2, vy*Tile-Tile/2), mask, inset)
		x, y := minX+q%2*Tile/2, minY+q/2*Tile/2
		for j := range n {
			add(clipShoreFace(faces[j], image.Rect(x, y, x+Tile/2, y+Tile/2)))
		}
	}
}
func makeCoastMesh(spec *rivercontent.TerrainSpec) *coastMesh {
	m := &coastMesh{spec: spec}
	idx := make(edgeIndex)
	inset := spec.Shore.ContactInset()
	add := func(f ShoreFace) {
		if f.N < 3 {
			return
		}
		m.faces = append(m.faces, f)
		for i := 0; i < f.N; i++ {
			idx.add(f.Points[i], f.Points[(i+1)%f.N])
		}
	}
	for i := range Size {
		p := From(i)
		typ := Land(p)
		if typ != Water && typ != Falls {
			continue
		}
		start := len(m.faces)
		emitBankFaces(p, typ == Falls || shoreMask(p) == 255, inset, func(c Cell) bool {
			switch Land(c) {
			case Water, Falls, Dock, Bridge:
				return true
			}
			return false
		}, add)
		m.cells[i] = shoreRange{start, uint8(len(m.faces) - start)}
	}
	idx.finish(m.addEdge)
	return m
}

// ShoreFaces yields only this cell's true convex blocked areas in world space.
func ShoreFaces(p Cell, yield func(ShoreFace) bool) {
	if !p.Valid() {
		return
	}
	m := currentCoast()
	s := m.cells[p.ID()]
	for _, f := range m.faces[s.start : s.start+int(s.n)] {
		if !yield(f) {
			return
		}
	}
}

// ShoreSegments enumerates exposed contour chords in the native view box.
// Each is returned once. There are no internal fill-cell or triangle seams.
func ShoreSegments(view image.Rectangle, yield func(a, b image.Point) bool) {
	view = view.Intersect(image.Rect(0, 0, Cols*Tile+1, Rows*Tile+1))
	if view.Empty() {
		return
	}
	m := currentCoast()
	x0, y0 := view.Min.X/coastBucket, view.Min.Y/coastBucket
	for y := y0; y <= min(coastRows-1, (view.Max.Y-1)/coastBucket); y++ {
		for x := x0; x <= min(coastCols-1, (view.Max.X-1)/coastBucket); x++ {
			for _, j := range m.bins[y*coastCols+x] {
				e := m.edges[j]
				if x != max(x0, e.bounds.Min.X/coastBucket) || y != max(y0, e.bounds.Min.Y/coastBucket) || !view.Overlaps(e.bounds) {
					continue
				}
				if !yield(e.a, e.b) {
					return
				}
			}
		}
	}
}

// Broad-phase along the same tile index as construction; narrow-phase is a
// separating-axis test between the fractional swept sole and a convex face.
// Max-exclusive rectangle sides match the previous movement contact policy.
func (f *ShoreFace) overlap(l, t, rr, bb float64) bool {
	a := f.Points[0]
	x0, y0, x1, y1 := a.X, a.Y, a.X, a.Y
	for i := 0; i < f.N; i++ {
		b := f.Points[(i+1)%f.N]
		dx, dy := b.X-a.X, b.Y-a.Y
		px, py := rr, bb
		if dy > 0 {
			px = l
		}
		if dx < 0 {
			py = t
		}
		if float64(dx)*(py-float64(a.Y))-float64(dy)*(px-float64(a.X)) < 0 {
			return false
		}
		x0 = min(x0, b.X)
		x1 = max(x1, b.X)
		y0 = min(y0, b.Y)
		y1 = max(y1, b.Y)
		a = b
	}
	return l < float64(x1) && rr >= float64(x0) && t < float64(y1) && bb >= float64(y0)
}
func shoreShapeOverlap(p Cell, l, t, rr, bb float64) bool {
	if !p.Valid() {
		return false
	}
	m := currentCoast()
	s := m.cells[p.ID()]
	for i := s.start; i < s.start+int(s.n); i++ {
		if m.faces[i].overlap(l, t, rr, bb) {
			return true
		}
	}
	return false
}

// Only the 86441f8 load witness may test the selected pack's old raster.
func previousPixelShoreRows(p Cell) [Tile]uint16 { return ShoreRows(p) }
