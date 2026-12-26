// Package pasture provides deterministic, renderer-independent pasture topology
// and capacity. World adapters supply real fence/door and swept movement evidence;
// it never reads or changes a farm save or treats scenery as a fence.
package pasture

import "sort"

const MaxCells = 200 * 128
const MaxRegion = 1024
const MaxAnimals = 12

type Boundary uint8

const (
	Open Boundary = iota
	Fence
	Gate
)

type Reason uint8

const (
	Ready Reason = iota
	BadInput
	SeedBlocked
	OpenBoundary
	DiagonalGap
	SharedRegion
	StandardConflict
	ProtectedConflict
	TooLarge
	NoGate
	NoSafePath
)

type Tile struct {
	Boundary Boundary
	// GateAccess is true only if the actual player sweep can use this gate
	// from its interior and outside and reach the required farm approaches.
	GateAccess bool
	// Usable excludes structures, terrain, prepared plots, resources and
	// reserved service lanes. None of these flags form a topology wall.
	Usable, StandardFootprint, Protected bool
}

type Grid struct {
	Width, Height int
	Tiles         []Tile
}

type Region struct {
	Reason Reason
	// Bounded previews: invalid open regions never return the entire map.
	Cells, Gates, Gaps []int
}

type Reach struct {
	// Safe is a full animal-sole witness for the cell center, not player fits.
	// Edges includes a bit only for an independently validated animal sweep.
	Safe bool
	// Anchor is an additional stationary sprite/sole clearance witness.
	Anchor bool
	Edges  uint8
}

const (
	North uint8 = 1 << iota
	East
	South
	West
)

type Capacity struct {
	Reason                                              Reason
	Usable, Excluded, Anchors                           []int
	AreaCapacity, AnchorCapacity, LevelCapacity, Actual int
}

type step struct {
	dx, dy   int
	bit, rev uint8
}

var steps = [...]step{{0, -1, North, South}, {1, 0, East, West}, {0, 1, South, North}, {-1, 0, West, East}}

func (g Grid) valid() bool {
	if g.Width <= 0 || g.Height <= 0 || g.Width > MaxCells || g.Height > MaxCells/g.Width {
		return false
	}
	if len(g.Tiles) != g.Width*g.Height {
		return false
	}
	for _, t := range g.Tiles {
		if t.Boundary > Gate {
			return false
		}
	}
	return true
}

func (g Grid) at(x, y int) int {
	if x < 0 || y < 0 || x >= g.Width || y >= g.Height {
		return -1
	}
	return y*g.Width + x
}
func (g Grid) adjacent(i int, d step) int { return g.at(i%g.Width+d.dx, i/g.Width+d.dy) }
func (g Grid) edge(i int) bool {
	x, y := i%g.Width, i/g.Width
	return x == 0 || y == 0 || x == g.Width-1 || y == g.Height-1
}
func (g Grid) fence(i int) bool { return i >= 0 && g.Tiles[i].Boundary == Fence }

// gateAxis is 1 for east-west wall (north-south passage), 2 for
// north-south wall. A corner, adjacent gate, or T-junction is not a wall.
func (g Grid) gateAxis(i int) int {
	n, e, s, w := g.adjacent(i, steps[0]), g.adjacent(i, steps[1]), g.adjacent(i, steps[2]), g.adjacent(i, steps[3])
	isGate := func(j int) bool { return j >= 0 && g.Tiles[j].Boundary == Gate }
	if isGate(n) || isGate(e) || isGate(s) || isGate(w) {
		return 0
	}
	if g.fence(e) && g.fence(w) && !g.fence(n) && !g.fence(s) {
		return 1
	}
	if g.fence(n) && g.fence(s) && !g.fence(e) && !g.fence(w) {
		return 2
	}
	return 0
}

type component struct {
	cells                                   []int
	exterior, standard, protected, diagonal bool
	seeds                                   int
	gates, gaps, openings                   []int
}

// Analyze labels every non-wall connected component once. Each seed receives
// its own independent result in input order. Two seeds sharing one component
// invalidate both. Gates form a topological wall only with two real supports;
// a gate may be a valid wall but inaccessible to the player.
func Analyze(g Grid, seeds []int) []Region {
	results := make([]Region, len(seeds))
	for i := range results {
		results[i].Reason = BadInput
	}
	if !g.valid() {
		return results
	}
	n := len(g.Tiles)
	walls := make([]bool, n)
	gates := make([]int, n)
	for i, t := range g.Tiles {
		switch t.Boundary {
		case Fence:
			walls[i] = true
		case Gate:
			gates[i] = g.gateAxis(i)
			walls[i] = gates[i] != 0
		}
	}
	labels := make([]int, n) // 0 untouched, -1 wall, positive component index +1
	for i, v := range walls {
		if v {
			labels[i] = -1
		}
	}
	var comps []component
	// Reuse bounded queue; never recurse.
	queue := make([]int, 0, n)
	for i := range labels {
		if labels[i] != 0 {
			continue
		}
		c := component{}
		id := len(comps) + 1
		queue = append(queue[:0], i)
		labels[i] = id
		for h := 0; h < len(queue); h++ {
			p := queue[h]
			t := g.Tiles[p]
			c.exterior = c.exterior || g.edge(p)
			c.standard = c.standard || t.StandardFootprint
			c.protected = c.protected || t.Protected
			if len(c.cells) <= MaxRegion {
				c.cells = append(c.cells, p)
			}
			for _, d := range steps {
				q := g.adjacent(p, d)
				if q >= 0 && labels[q] == 0 {
					labels[q] = id
					queue = append(queue, q)
				}
			}
		}
		comps = append(comps, c)
	}
	// Corner contact is not a real connected fence. If two non-wall
	// components meet diagonally, both borders are suspect.
	for p, id := range labels {
		if id <= 0 {
			continue
		}
		for _, dy := range []int{-1, 1} {
			for _, dx := range []int{-1, 1} {
				q := g.at(p%g.Width+dx, p/g.Width+dy)
				if q >= 0 && labels[q] > 0 && labels[q] != id {
					c := &comps[id-1]
					c.diagonal = true
					if len(c.gaps) < 32 {
						c.gaps = append(c.gaps, p)
					}
				}
			}
		}
	}
	// UI hints for open regions: a missing tile between opposite real
	// supports, or a malformed gate. These are candidates, never proof of
	// which edit will seal a region. Rank a bounded handful near the seed.
	for p, id := range labels {
		if id <= 0 || !comps[id-1].exterior {
			continue
		}
		n, e, so, w := g.adjacent(p, steps[0]), g.adjacent(p, steps[1]), g.adjacent(p, steps[2]), g.adjacent(p, steps[3])
		if g.Tiles[p].Boundary == Gate || g.fence(n) && g.fence(so) || g.fence(e) && g.fence(w) {
			comps[id-1].openings = append(comps[id-1].openings, p)
		}
	}
	// A straight gate must separate different regions across the passage
	// axis and have the physical player-sweep witness. A series of enclosed
	// regions is not accessible merely because there is a gate between two
	// of them: prove a graph connection to map exterior through validated gates.
	type gateArc struct{ cell, a, b int }
	var arcs []gateArc
	adj := make([][]int, len(comps))
	for p, axis := range gates {
		if axis == 0 || !g.Tiles[p].GateAccess {
			continue
		}
		a, b := g.adjacent(p, steps[0]), g.adjacent(p, steps[2])
		if axis == 2 {
			a, b = g.adjacent(p, steps[1]), g.adjacent(p, steps[3])
		}
		if a < 0 || b < 0 || labels[a] <= 0 || labels[b] <= 0 || labels[a] == labels[b] {
			continue
		}
		a, b = labels[a]-1, labels[b]-1
		arcs = append(arcs, gateArc{p, a, b})
		adj[a] = append(adj[a], b)
		adj[b] = append(adj[b], a)
	}
	reachable := make([]bool, len(comps))
	queue = queue[:0]
	for i, c := range comps {
		if c.exterior {
			reachable[i] = true
			queue = append(queue, i)
		}
	}
	for h := 0; h < len(queue); h++ {
		for _, j := range adj[queue[h]] {
			if !reachable[j] {
				reachable[j] = true
				queue = append(queue, j)
			}
		}
	}
	for _, arc := range arcs {
		if !reachable[arc.a] || !reachable[arc.b] {
			continue
		}
		comps[arc.a].gates = append(comps[arc.a].gates, arc.cell)
		comps[arc.b].gates = append(comps[arc.b].gates, arc.cell)
	}
	for _, seed := range seeds {
		if seed >= 0 && seed < n && labels[seed] > 0 {
			comps[labels[seed]-1].seeds++
		}
	}
	for i, seed := range seeds {
		if seed < 0 || seed >= n {
			continue
		}
		id := labels[seed]
		if id <= 0 {
			results[i].Reason = SeedBlocked
			continue
		}
		c := comps[id-1]
		reason := Ready
		switch {
		case c.exterior:
			reason = OpenBoundary
		case c.diagonal:
			reason = DiagonalGap
		case c.seeds > 1:
			reason = SharedRegion
		case c.standard:
			reason = StandardConflict
		case c.protected:
			reason = ProtectedConflict
		case len(c.cells) > MaxRegion:
			reason = TooLarge
		case len(c.gates) == 0:
			reason = NoGate
		}
		r := Region{Reason: reason}
		// Sort result for stable UI/fixtures regardless of flood-fill seed.
		if reason != OpenBoundary && len(c.cells) <= MaxRegion {
			r.Cells = append([]int(nil), c.cells...)
			sort.Ints(r.Cells)
		}
		if reason != OpenBoundary && len(c.cells) <= MaxRegion {
			r.Gates = append([]int(nil), c.gates...)
		}
		if len(c.gaps) > 0 {
			sort.Ints(c.gaps)
			for _, p := range c.gaps {
				if len(r.Gaps) == 0 || r.Gaps[len(r.Gaps)-1] != p {
					r.Gaps = append(r.Gaps, p)
				}
			}
		}
		if reason == OpenBoundary {
			// Do not highlight every opening in the whole exterior component:
			// even a farm-sized exterior gets at most 16 nearby candidates.
			distance := func(p int) int {
				dx, dy := p%g.Width-seed%g.Width, p/g.Width-seed/g.Width
				return dx*dx + dy*dy
			}
			var hints []int
			for _, p := range c.openings {
				d := distance(p)
				if d > 48*48 {
					continue
				}
				k := sort.Search(len(hints), func(i int) bool {
					v := distance(hints[i])
					return v > d || v == d && hints[i] >= p
				})
				if k >= 16 {
					continue
				}
				hints = append(hints, 0)
				copy(hints[k+1:], hints[k:])
				hints[k] = p
				if len(hints) > 16 {
					hints = hints[:16]
				}
			}
			r.Gaps = hints
		}
		results[i] = r
	}
	return results
}

// Evaluate restricts usable land to cells accessible to this species from the
// shelter seed over real, bidirectional swept edges. A service lane can be
// traversable but not usable. Spacing is squared tile-center distance; 4 means
// at least two tiles. Only 12 anchors are needed for the supported ceiling.
func Evaluate(g Grid, region Region, seed int, motion []Reach, tilesPerAnimal, level, spacingSquared int) Capacity {
	c := Capacity{Reason: region.Reason}
	if !g.valid() || len(motion) != len(g.Tiles) || tilesPerAnimal <= 0 || level < 1 || level > 3 || spacingSquared < 1 {
		c.Reason = BadInput
		return c
	}
	c.LevelCapacity = level * 4
	if region.Reason != Ready {
		return c
	}
	n := len(g.Tiles)
	if seed < 0 || seed >= n || len(region.Cells) > MaxRegion {
		c.Reason = BadInput
		return c
	}
	member := make([]bool, n)
	for _, p := range region.Cells {
		if p < 0 || p >= n || member[p] {
			c.Reason = BadInput
			return c
		}
		member[p] = true
	}
	if !member[seed] || !motion[seed].Safe {
		c.Reason = NoSafePath
		return c
	}
	seen := make([]bool, n)
	queue := make([]int, 1, len(region.Cells))
	queue[0] = seed
	seen[seed] = true
	for h := 0; h < len(queue); h++ {
		p := queue[h]
		for _, d := range steps {
			if motion[p].Edges&d.bit == 0 {
				continue
			}
			q := g.adjacent(p, d)
			if q < 0 || !member[q] || seen[q] || !motion[q].Safe || motion[q].Edges&d.rev == 0 {
				continue
			}
			seen[q] = true
			queue = append(queue, q)
		}
	}
	// Sorted cells make deterministic greedy anchor selection.
	cells := append([]int(nil), region.Cells...)
	sort.Ints(cells)
	for _, p := range cells {
		if !seen[p] || !g.Tiles[p].Usable || g.Tiles[p].Boundary != Open {
			c.Excluded = append(c.Excluded, p)
			continue
		}
		c.Usable = append(c.Usable, p)
		if !motion[p].Anchor || len(c.Anchors) >= MaxAnimals {
			continue
		}
		ok := true
		for _, a := range c.Anchors {
			dx, dy := p%g.Width-a%g.Width, p/g.Width-a/g.Width
			if dx*dx+dy*dy < spacingSquared {
				ok = false
				break
			}
		}
		if ok {
			c.Anchors = append(c.Anchors, p)
		}
	}
	c.AreaCapacity = len(c.Usable) / tilesPerAnimal
	c.AnchorCapacity = len(c.Anchors)
	c.Actual = min(c.AreaCapacity, c.AnchorCapacity, c.LevelCapacity)
	return c
}
