// Package navigation ports the R25 walking lines and reachable chore visits.
// Paths are advisory; nothing here moves a player or performs an interaction.
package navigation

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

type Vec = world.Vec
type Area = world.Area

const (
	inset    = 36
	step     = 24
	connect  = 56
	approach = 42
	cols     = 1 + (world.WorldW-2*inset)/step
	rows     = 1 + (world.WorldH-2*inset)/step
	cells    = rows * cols
)

type Route struct {
	Points   []Vec
	Found    bool
	Expanded int
}

func areaOK(a Area) bool { return a == world.Farm || a == world.Town }
func bounded(p Vec, in float64) bool {
	return p.X >= in && p.Y >= in && p.X <= world.WorldW-in && p.Y <= world.WorldH-in
}
func open(a Area, p Vec) bool {
	return areaOK(a) && bounded(p, inset) && !world.Blocks(a, Vec{X: -1, Y: -1}, p)
}
func length(a, b Vec) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// Clear checks both the drawn straight and actual X-then-Y movement sweeps.
func Clear(a Area, from, to Vec) bool {
	if !areaOK(a) || !bounded(from, inset) || !bounded(to, inset) {
		return false
	}
	n := int(length(from, to)/7) + 1
	prev := from
	for j := 1; j <= n; j++ {
		v := to
		if j < n {
			v = from.Add(to.Sub(from).Scale(float64(j) / float64(n)))
		}
		x := Vec{X: v.X, Y: prev.Y}
		if world.Blocks(a, prev, v) || world.Blocks(a, prev, x) || world.Blocks(a, x, v) {
			return false
		}
		prev = v
	}
	return true
}
func goals(a Area, p Vec) []Vec {
	if open(a, p) {
		return []Vec{p}
	}
	q := make([]Vec, 0, 41)
	add := func(v Vec) {
		if world.Dist2(p, v) > approach*approach || !open(a, v) {
			return
		}
		for _, w := range q {
			if world.Dist2(w, v) < 0.01 {
				return
			}
		}
		q = append(q, v)
	}
	add(Vec{X: max(inset, min(world.WorldW-inset, p.X)), Y: max(inset, min(world.WorldH-inset, p.Y))})
	const diag = .70710677
	for _, r := range [...]float64{9, 18, 27, 36, 42} {
		for _, d := range [...]Vec{{Y: 1}, {Y: -1}, {X: -1}, {X: 1}, {X: diag, Y: diag}, {X: -diag, Y: diag}, {X: diag, Y: -diag}, {X: -diag, Y: -diag}} {
			add(p.Add(d.Scale(r)))
		}
	}
	return q
}
func bestLink(a Area, origin Vec, targets []Vec, limit float64) (Vec, bool) {
	best := limit * limit
	var out Vec
	ok := false
	for _, p := range targets {
		d := world.Dist2(origin, p)
		if d > best || (ok && d == best) || !Clear(a, origin, p) {
			continue
		}
		ok, best, out = true, d, p
	}
	return out, ok
}
func node(i int) Vec {
	return Vec{X: float64(inset + (i%cols)*step), Y: float64(inset + (i/cols)*step)}
}
func search(a Area, start Vec, targets []Vec) Route {
	if !areaOK(a) || !bounded(start, inset) || len(targets) == 0 {
		return Route{}
	}
	if p, ok := bestLink(a, start, targets, world.WorldW+world.WorldH); ok {
		return Route{Found: true, Points: []Vec{p}}
	}
	var parent [cells]int16
	var queue [cells]int16
	tail := 0
	add := func(i int, prev int16) { parent[i] = prev; queue[tail] = int16(i); tail++ }
	for y := max(0, int(math.Ceil((start.Y-connect-inset)/step))); y <= min(rows-1, int(math.Floor((start.Y+connect-inset)/step))); y++ {
		for x := max(0, int(math.Ceil((start.X-connect-inset)/step))); x <= min(cols-1, int(math.Floor((start.X+connect-inset)/step))); x++ {
			i := y*cols + x
			p := node(i)
			if world.Dist2(start, p) > connect*connect {
				continue
			}
			if !open(a, p) {
				parent[i] = -2
			} else if Clear(a, start, p) {
				add(i, -1)
			}
		}
	}
	for head := 0; head < tail; head++ {
		i := int(queue[head])
		at := node(i)
		if end, ok := bestLink(a, at, targets, connect); ok {
			var reverse [192]Vec
			reverse[0] = end
			n := 1
			for j := i; ; {
				if n >= len(reverse) {
					return Route{Expanded: head + 1}
				}
				reverse[n] = node(j)
				n++
				if parent[j] == -1 {
					break
				}
				j = int(parent[j]) - 1
				if j < 0 {
					return Route{Expanded: head + 1}
				}
			}
			from := start
			out := Route{Found: true, Expanded: head + 1}
			for limit := n - 1; limit >= 0; {
				pick := -1
				for j := 0; j <= limit; j++ {
					if Clear(a, from, reverse[j]) {
						pick = j
						break
					}
				}
				if pick < 0 || len(out.Points) >= 96 {
					return Route{Expanded: head + 1}
				}
				from = reverse[pick]
				out.Points = append(out.Points, from)
				limit = pick - 1
			}
			return out
		}
		for _, v := range [...][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}, {1, 1}, {-1, 1}, {-1, -1}, {1, -1}} {
			x, y := i%cols+v[0], i/cols+v[1]
			if x < 0 || y < 0 || x >= cols || y >= rows {
				continue
			}
			j := y*cols + x
			if parent[j] != 0 {
				continue
			}
			p := node(j)
			if !open(a, p) {
				parent[j] = -2
			} else if Clear(a, at, p) {
				add(j, int16(i+1))
			}
		}
	}
	return Route{Expanded: tail}
}
func Find(a Area, from, to Vec) Route {
	if !areaOK(a) || !bounded(from, inset) || !bounded(to, 0) {
		return Route{}
	}
	exact := open(a, to)
	if open(a, from) && ((exact && from == to) || (!exact && world.Dist2(from, to) <= approach*approach)) {
		return Route{Found: true}
	}
	return search(a, from, goals(a, to))
}
func (r Route) Estimate(a Area, from Vec) (seconds int, reached, ok bool) {
	if !r.Found {
		return
	}
	if len(r.Points) == 0 {
		return 0, true, true
	}
	if !Clear(a, from, r.Points[0]) {
		return
	}
	d := 0.
	for _, p := range r.Points {
		d += length(from, p)
		from = p
	}
	return int(math.Ceil(d / world.WalkingSpeed)), d < 4, true
}
