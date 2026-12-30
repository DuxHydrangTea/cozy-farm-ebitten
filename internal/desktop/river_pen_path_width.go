package desktop

import (
	rivercontent "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
)

type penPathPlan struct {
	cells      map[r.Cell]bool
	wide       map[r.Cell]bool
	gates      map[r.Cell]bool
	gateGround map[r.Cell]bool
	order      []r.Cell
}

func (p penPathPlan) dirt(c r.Cell) bool   { return p.cells[c] }
func (p penPathPlan) narrow(c r.Cell) bool { return p.cells[c] && !p.wide[c] }
func (p penPathPlan) gateContact(c, q r.Cell) bool {
	return p.gates[q] && (c.Row == q.Row && (c.Col == q.Col-1 || c.Col == q.Col+1) ||
		c.Col == q.Col && (c.Row == q.Row-1 || c.Row == q.Row+1))
}

var penWidthDirs = [2][2]r.Cell{
	{{Row: -1}, {Row: 1}},
	{{Col: -1}, {Col: 1}},
}

func penPathCosmeticKind(k r.Kind) bool {
	switch k {
	case r.Bloom, r.Lamp, r.Bench, r.Hay, r.Barrel, r.Planter:
		return true
	}
	return false
}

func (g *riverGame) makePenPathPlan(o r.Object, owner int, status r.PenRenderStatus) penPathPlan {
	p := penPathPlan{cells: make(map[r.Cell]bool), wide: make(map[r.Cell]bool)}
	add := func(c r.Cell) {
		if !p.cells[c] {
			p.cells[c] = true
			p.order = append(p.order, c)
		}
	}
	if o.IsCustomPen() {
		if status.Reason != r.PenReady {
			return p
		}
		for _, c := range status.ServiceLane {
			if g.customPenPathCell(status, owner, c) {
				add(c)
			}
		}
	} else {
		for dr := -3; dr <= 1; dr++ {
			for dc := -2; dc <= 2; dc++ {
				c := o.Foot.Add(dr, dc)
				if g.standardPenPathCell(o, owner, c) {
					add(c)
				}
			}
		}
	}
	if len(p.order) == 0 {
		return p
	}
	// Decorative objects and the explicit feed-trough tiles may rest on
	// dirt: only the ground pass changes, never the sprite or blockers.
	region := map[r.Cell]bool{}
	trough := map[r.Cell]bool{}
	if o.IsCustomPen() {
		full, ok := g.s.PenStatusAt(owner)
		if !ok || full.Reason != r.PenReady {
			return p
		}
		p.gates = make(map[r.Cell]bool, len(full.Gates))
		for _, c := range full.Gates {
			p.gates[c] = true
		}
		for _, c := range full.Region {
			region[c] = true
		}
		for _, c := range status.TroughCells {
			trough[c] = true
		}
	}
	eligible := func(c r.Cell) bool {
		if !c.Valid() || r.Land(c) != r.Grass {
			return false
		}
		if _, field := g.s.Fields[c.ID()]; field {
			return false
		}
		i := g.s.Index(c)
		decor := i >= 0 && i != owner && penPathCosmeticKind(g.s.Objects[i].Kind)
		if i >= 0 && i != owner && !decor {
			return false
		}
		if o.IsCustomPen() {
			return region[c] && i != owner && (decor || trough[c] || g.s.Fits(c.Center()))
		}
		// Standard props are drawn after terrain and are not domain
		// objects. Keeping Fits protects the actual barn/coop footprint.
		if c.Row == o.Foot.Row+1 && (c.Col == o.Foot.Col-1 || c.Col == o.Foot.Col+1) {
			// Exterior ground immediately beside the one-cell gate outlet.
			// Never widen through either real gate post/rail.
			return i < 0 && g.s.Fits(c.Center())
		}
		return o.Covers(c) && !r.PenRailPresent(o, c) && (decor || g.s.Fits(c.Center()))
	}

	// Three native ground cells across: keep the original 16px path
	// center and place full authored shoulder cells on either side.
	// Dilation is computed from original path topology, not newly
	// added cells, so a bend cannot grow into unrelated land.
	center := append([]r.Cell(nil), p.order...)
	base := make(map[r.Cell]bool, len(center))
	for _, c := range center {
		base[c] = true
	}
	join := func(c r.Cell) bool { return base[c] || penRoadCell(c) }
	shoulder := func(c r.Cell) {
		if base[c] || eligible(c) {
			add(c)
			p.wide[c] = true
		}
	}
	threshold := penHouseThreshold(o)
	pairedRoad := o.IsCustomPen() && base[threshold] && penRoadCell(threshold.Add(1, 0)) &&
		(base[threshold.Add(0, -1)] && penRoadCell(threshold.Add(1, -1)) || base[threshold.Add(0, 1)] && penRoadCell(threshold.Add(1, 1)))
	for _, c := range center {
		v := join(c.Add(-1, 0)) || join(c.Add(1, 0))
		h := join(c.Add(0, -1)) || join(c.Add(0, 1))
		p.wide[c] = true
		// A pre-existing two-cell doorstep against a road already
		// supplies one shoulder. Center the three-cell width on
		// its actual door rather than widening both base cells.
		if pairedRoad && c.Row == threshold.Row && (c.Col == threshold.Col || c.Col == threshold.Col-1 || c.Col == threshold.Col+1) {
			shoulder(threshold.Add(0, -1))
			shoulder(threshold.Add(0, 1))
			continue
		}
		if v && !h {
			shoulder(c.Add(0, -1))
			shoulder(c.Add(0, 1))
		} else if h && !v {
			shoulder(c.Add(-1, 0))
			shoulder(c.Add(1, 0))
		} else if v && h {
			// A centerline corner needs a 3x3 local union of the
			// two cross-sections to retain the untouched center.
			for dr := -1; dr <= 1; dr++ {
				for dc := -1; dc <= 1; dc++ {
					if dr != 0 || dc != 0 {
						shoulder(c.Add(dr, dc))
					}
				}
			}
		}
	}

	// Continue three native ground tiles beneath the two
	// actual gate-adjacent rail/fence cells. Colliders and sprite layers remain
	// the original ones. No water, crops or foreign object is touched.
	if !o.IsCustomPen() && p.cells[o.Foot] {
		delete(p.wide, o.Foot)
		for _, side := range penWidthDirs[1] {
			flank := o.Foot.Add(side.Row, side.Col)
			inside := flank.Add(-1, 0)
			outside := flank.Add(1, 0)
			if p.cells[inside] && p.cells[outside] &&
				r.PenRailPresent(o, flank) && r.Land(flank) == r.Grass &&
				g.s.Index(flank) == owner {
				if _, field := g.s.Fields[flank.ID()]; field {
					continue
				}
				add(flank)
				if p.gateGround == nil {
					p.gateGround = make(map[r.Cell]bool)
				}
				p.gateGround[flank] = true
				p.wide[o.Foot], p.wide[flank] = true, true
			}
		}
	}
	if o.IsCustomPen() {
		for _, c := range center {
			for axis, dirs := range penWidthDirs {
				for _, d := range dirs {
					gate := c.Add(d.Row, d.Col)
					if !p.gates[gate] || p.cells[gate] || r.Land(gate) != r.Grass {
						continue
					}
					delete(p.wide, c)
					gi := g.s.Index(gate)
					if gi < 0 || g.s.Objects[gi].Kind != r.Gate {
						continue
					}
					if _, field := g.s.Fields[gate.ID()]; field {
						continue
					}
					for _, side := range penWidthDirs[axis^1] {
						inside := c.Add(side.Row, side.Col)
						flank := gate.Add(side.Row, side.Col)
						if !p.cells[inside] || r.Land(flank) != r.Grass {
							continue
						}
						fi := g.s.Index(flank)
						if fi < 0 || g.s.Objects[fi].Kind != r.Fence {
							continue
						}
						if _, field := g.s.Fields[flank.ID()]; field {
							continue
						}
						add(gate)
						add(flank)
						if p.gateGround == nil {
							p.gateGround = make(map[r.Cell]bool)
						}
						p.gateGround[gate], p.gateGround[flank] = true, true
						p.wide[c], p.wide[gate], p.wide[flank] = true, true, true
					}
				}
			}
		}
	}

	return p
}

// Read an existing revision key without issuing PenRefAt: painting a new
// Standard-only farm must never create a transaction session.
type riverPenPathCache struct {
	owner    *r.State
	revision r.PenVisualRevision
	plans    map[int]penPathPlan
	registry *rivercontent.Registry
	// Scene data is detached visual geometry only (no PenRef).
	statuses   map[int]r.PenRenderStatus
	joins      map[r.Cell]bool
	sceneReady bool
	livestock  *r.LivestockVisualLayout // MMO render-only detached slot territories
}

func (g *riverGame) penPathPlans(statuses map[int]r.PenRenderStatus) map[int]penPathPlan {
	cache := &g.penPathCache
	revision := g.s.PenVisualRevision()
	if cache.owner == g.s && cache.plans != nil && cache.revision == revision && cache.registry == rivercontent.Active() {
		return cache.plans
	}
	out := make(map[int]penPathPlan)
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		status, ok := statuses[i]
		if o.IsCustomPen() && !ok {
			continue
		}
		out[i] = g.makePenPathPlan(o, i, status)
	}
	// Custom status projection may already have warmed its existing layout;
	// sample the read-only revision after planning, not a transactional ref.
	*cache = riverPenPathCache{owner: g.s, revision: g.s.PenVisualRevision(), plans: out, registry: rivercontent.Active()}
	return out
}

// penSceneGeometry avoids clone/scans every Draw. Only the render pass uses
// these detached read-only maps; never feed them to a transactional pen UI.
func (g *riverGame) penSceneGeometry() (map[int]r.PenRenderStatus, map[int]penPathPlan, map[r.Cell]bool) {
	c := &g.penPathCache
	if c.sceneReady && c.owner == g.s && c.revision == g.s.PenVisualRevision() && c.registry == rivercontent.Active() {
		return c.statuses, c.plans, c.joins
	}
	statuses := g.customPenRenderStatus()
	plans := g.penPathPlans(statuses)
	for i, status := range statuses {
		status.Ref = r.PenRef{} // never retain a ref to borrowed scratch or old DTO
		statuses[i] = status
	}
	c.statuses, c.joins, c.sceneReady = statuses, g.penRoadJoins(statuses, plans), true
	return c.statuses, c.plans, c.joins
}

// Compare all inputs to pen path/layout geometry exactly, rather than a
// lossy fence-only hash. Object order matters (map keys are object indices).
// Fields are occupancy only, not crop/moisture. Surface ground is physical.
// Call only at a verified same-owner snapshot replacement, not per frame.
func samePenSceneGeometry(a, b *r.State) bool {
	if a == nil || b == nil || a.InTown() || b.InTown() || a.InInterior() || b.InInterior() ||
		len(a.Objects) != len(b.Objects) || len(a.Fields) != len(b.Fields) {
		return false
	}
	for i, o := range a.Objects {
		q := b.Objects[i]
		if o.Kind != q.Kind || o.Foot != q.Foot || o.SubRow != q.SubRow || o.SubCol != q.SubCol || o.TypeID != q.TypeID ||
			(o.Pen == nil) != (q.Pen == nil) || o.Pen != nil && *o.Pen != *q.Pen {
			return false
		}
	}
	for id := range a.Fields {
		if _, ok := b.Fields[id]; !ok {
			return false
		}
	}
	// Surface catalog order is stable; compare the actual present collision
	// rectangles, excluding damage while a rock is still present.
	type surfaceGround struct {
		id     string
		ground image.Rectangle
	}
	var old []surfaceGround
	for n := range a.SurfaceResources {
		old = append(old, surfaceGround{n.ID, n.Ground})
	}
	i := 0
	for n := range b.SurfaceResources {
		if i >= len(old) || old[i] != (surfaceGround{n.ID, n.Ground}) {
			return false
		}
		i++
	}
	return i == len(old)
}

// Rebind only a current cache to the new validated owner, or drop it. This
// transfers render plans, not the domain layout session, pen references, or
// any action proof. Subsequent local geometry revision checks remain intact.
func (g *riverGame) rebindPenSceneSnapshot(next *r.State, sameOwner bool) {
	c := &g.penPathCache
	if !sameOwner || c.plans == nil || c.owner != g.s || c.revision != g.s.PenVisualRevision() ||
		c.registry != rivercontent.Active() || !samePenSceneGeometry(g.s, next) {
		*c = riverPenPathCache{}
		return
	}
	c.owner, c.revision = next, next.PenVisualRevision()
}

// prepareMMOPenVisualLayout runs only after installing a verified farm state.
// Same-geometry rebind keeps the detached visual layout; a genuinely changed
// topology is built once on its new owner. No extra worker decode/GC load.
// The cold topology-changing install still has a one-time cost.
func (g *riverGame) prepareMMOPenVisualLayout() {
	if g.s == nil || g.s.InTown() || g.s.InInterior() {
		return
	}
	c := &g.penPathCache
	if c.livestock != nil && c.owner == g.s && c.revision == g.s.PenVisualRevision() && c.registry == rivercontent.Active() {
		return
	}
	// Warm the new original only on the cold path. This is not a transfer of
	// a domain cache and the existing revision/session rules remain intact.
	g.s.PreparePenLayouts()
	g.penSceneGeometry()
	c.livestock = g.s.CaptureLivestockVisualLayout()
}

func (g *riverGame) mmoLivestockVisualLayout() *r.LivestockVisualLayout {
	c := &g.penPathCache
	if g.treeRenderExport || c.owner != g.s || c.revision != g.s.PenVisualRevision() || c.registry != rivercontent.Active() {
		return nil
	}
	return c.livestock
}
