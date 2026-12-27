package river

import (
	"image"
	"math"
	"slices"
	"sync/atomic"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/internal/world/river/pasture"
)

func (o Object) PenModeLevel() (PenMode, int) {
	if o.Pen == nil {
		return PenStandard, 1
	}
	return o.Pen.Mode, o.Pen.Level
}
func (o Object) IsCustomPen() bool     { return o.Kind.Pen() && o.Pen != nil && o.Pen.Mode == PenCustom }
func (o Object) penLevelCapacity() int { m, l := o.PenModeLevel(); return PenLevelCapacity(m, l) }
func (o Object) validPenMeta() bool {
	if o.Pen == nil {
		return true
	}
	return o.Kind.Pen() && o.Pen.ID != 0 && o.Pen.Schema == PenMetaSchema && o.penLevelCapacity() != 0
}

// FootprintSpec is per instance. Custom Foot is the house anchor (old A-64px),
// with compact reservation covering the verified authored ground boxes.
func (o Object) FootprintSpec() Spec {
	if o.Kind < 0 || o.Kind >= Count {
		return Spec{}
	}
	s := Catalog[o.Kind]
	if o.IsCustomPen() {
		s.Depth = 2
		if o.Kind == Barn {
			s.Width = 7
		} else {
			s.Width = 3
		}
	}
	return s
}
func (o Object) placementMinRow() int {
	if o.IsCustomPen() {
		return 1
	}
	return height(o.Kind)
}

// A new Custom building never qualifies as historical walkable geometry.
// Legacy repair elsewhere in the same farm stays eligible.
func (s *State) customPenContactCollision(v world.Vec) bool {
	sole := currentSole()
	for i, o := range s.Objects {
		if !o.IsCustomPen() {
			continue
		}
		hit := false
		s.CollisionRects(i, func(q image.Rectangle) bool {
			hit = surfaceBoundsHits(v.X+float64(sole.Left), v.Y+float64(sole.Top), v.X+float64(sole.Right), v.Y+float64(sole.Bottom), q)
			return !hit
		})
		if hit {
			return true
		}
	}
	return false
}

type penLayoutCache struct {
	epoch, revision, session uint64
	statuses                 map[int]PenStatus
	roams                    map[int][]pasture.Roam
	livestock                map[int][]pasture.LifeRoam
	standardLivestock        map[int][4]livestockTerritory
}

// InvalidatePenLayout is also the L2 hook after a successful level/mode change.
// Structural mutation uses structureEpoch, and field occupancy calls this hook.
func (s *State) InvalidatePenLayout() {
	s.penLayout.revision++
	s.clearPenLayoutProjections()
}

// Validation and structural invalidation clear every derived projection.
// Transaction identity and layout revision remain independently managed.
func (s *State) clearPenLayoutProjections() {
	s.penLayout.statuses = nil
	s.penLayout.roams = nil
	s.penLayout.livestock = nil
	s.penLayout.standardLivestock = nil
}

var penSessions atomic.Uint64

// Called on every ValidateLoaded even when a restore reuses the same *State.
func (s *State) resetPenSession() {
	s.penLayout = penLayoutCache{epoch: s.structureEpoch, session: penSessions.Add(1)}
}
func (s *State) syncPenEpoch() {
	if s.penLayout.session == 0 {
		s.penLayout.session = penSessions.Add(1)
	}
	s.syncPenStructure()
}

// Rendering a prepared layout must not allocate a transaction session.
func (s *State) syncPenStructure() {
	if s.penLayout.epoch != s.structureEpoch {
		s.penLayout.epoch = s.structureEpoch
		s.InvalidatePenLayout()
	}
}
func (s *State) PenRefAt(index int) (PenRef, bool) {
	if s == nil || index < 0 || index >= len(s.Objects) || !s.Objects[index].Kind.Pen() {
		return PenRef{}, false
	}
	s.syncPenEpoch()
	o := s.Objects[index]
	var id uint64
	if o.Pen != nil {
		id = o.Pen.ID
	}
	return PenRef{ID: id, Kind: o.Kind, Foot: o.Foot, LayoutRevision: s.penLayout.revision, owner: s, session: s.penLayout.session, structure: s.structureEpoch}, true
}
func (s *State) ResolvePenRef(ref PenRef) (int, bool) {
	if s == nil || ref.owner != s || ref.structure != s.structureEpoch {
		return -1, false
	}
	s.syncPenEpoch()
	if ref.session != s.penLayout.session || ref.LayoutRevision != s.penLayout.revision {
		return -1, false
	}
	i := s.Index(ref.Foot)
	actual, ok := s.PenRefAt(i)
	if !ok || actual != ref {
		return -1, false
	}
	return i, true
}
func copyPenStatus(v PenStatus) PenStatus {
	v.Region = slices.Clone(v.Region)
	v.Usable = slices.Clone(v.Usable)
	v.Excluded = slices.Clone(v.Excluded)
	v.Gates = slices.Clone(v.Gates)
	v.Gaps = slices.Clone(v.Gaps)
	v.Anchors = slices.Clone(v.Anchors)
	v.ServiceLane = slices.Clone(v.ServiceLane)
	v.TroughCells = slices.Clone(v.TroughCells)
	return v
}

// PenRenderStatusAt returns only the layout cells used to paint a pen.
// Update must warm PreparePenLayouts after mutations. The accessor does not
// expose the internal projection and never copies field/anchor/overlay lists.
func (s *State) PenRenderStatusAt(index int) (PenRenderStatus, bool) {
	ref, ok := s.PenRefAt(index)
	if !ok {
		return PenRenderStatus{}, false
	}
	o := s.Objects[index]
	mode, _ := o.PenModeLevel()
	out := PenRenderStatus{Ref: ref, Mode: mode, Reason: PenReady}
	if !o.IsCustomPen() {
		return out, true
	}
	s.ensurePenLayouts()
	v, ok := s.penLayout.statuses[index]
	if !ok {
		out.Reason = PenBadInput
		return out, true
	}
	out.Reason = v.Reason
	out.ServiceLane = slices.Clone(v.ServiceLane)
	out.TroughCells = slices.Clone(v.TroughCells)
	out.TroughAnchor = v.TroughAnchor
	out.HasTrough = v.HasTrough
	return out, true
}

func (s *State) PenStatusAt(index int) (PenStatus, bool) {
	ref, ok := s.PenRefAt(index)
	if !ok {
		return PenStatus{}, false
	}
	o := s.Objects[index]
	mode, level := o.PenModeLevel()
	if !o.IsCustomPen() {
		return PenStatus{Ref: ref, Mode: mode, Level: level, HerdCount: len(o.Herd), LevelCapacity: 4, AreaCapacity: 4, AnchorCapacity: 4, Capacity: 4, Reason: PenReady}, true
	}
	s.ensurePenLayouts()
	v, ok := s.penLayout.statuses[index]
	if !ok {
		return PenStatus{Ref: ref, Mode: mode, Level: level, HerdCount: len(o.Herd), LevelCapacity: o.penLevelCapacity(), Reason: PenBadInput}, true
	}
	v.Ref = ref
	v.HerdCount = len(o.Herd)
	return copyPenStatus(v), true
}

var penDirs = [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}}
var penBits = [...]uint8{pasture.North, pasture.East, pasture.South, pasture.West}

func (s *State) penFence(p Cell) bool {
	i := s.Index(p)
	return i >= 0 && s.Objects[i].Kind == Fence
}
func (s *State) penGateSides(p Cell) (Cell, Cell, bool) {
	n, e, so, w := p.Add(-1, 0), p.Add(0, 1), p.Add(1, 0), p.Add(0, -1)
	if s.penFence(e) && s.penFence(w) && !s.penFence(n) && !s.penFence(so) {
		return n, so, n.Valid() && so.Valid()
	}
	if s.penFence(n) && s.penFence(so) && !s.penFence(e) && !s.penFence(w) {
		return w, e, w.Valid() && e.Valid()
	}
	return Cell{}, Cell{}, false
}

// Try genuine continuous crossings, including a narrow offset around the post.
func (s *State) penGateSweep(a, b Cell) bool {
	if !a.Valid() || !b.Valid() {
		return false
	}
	from, to := a.Center(), b.Center()
	for d := -6; d <= 6; d++ {
		shift := world.Vec{X: float64(d)}
		if a.Row == b.Row {
			shift = world.Vec{Y: float64(d)}
		}
		l, r := from.Add(shift), to.Add(shift)
		if s.contactsFree(from, l) && s.contactsFree(l, r) && s.contactsFree(r, to) {
			return true
		}
	}
	return false
}

// Public-access graph uses actual farm player sole sweeps, independent of the
// active avatar being in town. Gate crossings use audited offset witness.
func (s *State) penPlayerReachable(gates map[int][2]Cell) []bool {
	seen := make([]bool, Size)
	queue := make([]int, 0, Size)
	start := s.Objects[0].Door()
	v := s.doorApproach(start)
	if !start.Valid() || !s.contactsFree(v, v) {
		return seen
	}
	seen[start.ID()] = true
	queue = append(queue, start.ID())
	for h := 0; h < len(queue); h++ {
		p := From(queue[h])
		from := p.Center()
		if p == start {
			from = v
		}
		for _, d := range penDirs {
			q := p.Add(d.Row, d.Col)
			if !q.Valid() {
				continue
			}
			if sides, ok := gates[q.ID()]; ok {
				var next Cell
				switch p {
				case sides[0]:
					next = sides[1]
				case sides[1]:
					next = sides[0]
				default:
					continue
				}
				if !seen[next.ID()] {
					seen[next.ID()] = true
					queue = append(queue, next.ID())
				}
				continue
			}
			if seen[q.ID()] || !s.routeEdge(from, q.Center()) {
				continue
			}
			seen[q.ID()] = true
			queue = append(queue, q.ID())
		}
	}
	return seen
}
func (s *State) penAnimalSweep(kind Kind, a, b Cell) bool {
	if !a.Valid() || !b.Valid() {
		return false
	}
	// Ground contact envelope (not full sprite) used conservatively until
	// native atlas walk-cycle validation. Cows wider than chickens.
	half, top, bottom := 4., -2., 3.
	if kind == Barn {
		half, top, bottom = 6, -3, 4
	}
	from, to := a.Center(), b.Center()
	return s.freeBounds(min(from.X, to.X)-half, max(from.X, to.X)+half, min(from.Y, to.Y)+top, max(from.Y, to.Y)+bottom, currentGround)
}

// Pen visual projection is separate from ground collision. A house's
// native source dimensions and y-sort registration come from the same object
// registry the renderer uses; Custom reanchors from A to H=A-64.
type penOccluder struct {
	bounds image.Rectangle
	sortY  float64
}

func penVisualOccluders(objects []Object) []penOccluder {
	sizes := make(map[string][2]int)
	for _, sp := range rivercontent.Active().Objects.Sprites {
		sizes[sp.ID] = [2]int{sp.Source[2], sp.Source[3]}
	}
	var out []penOccluder
	for _, o := range objects {
		if !o.Kind.Interactive() {
			continue
		}
		sp := ObjectSpecFor(o.Kind)
		size, ok := sizes[sp.Sprite]
		if !ok || size[0] <= 0 || size[1] <= 0 {
			continue
		}
		v := o.Anchor()
		dy, sortY := sp.DrawShift[1], sp.SortY
		if o.IsCustomPen() {
			dy = 0
			sortY = Tile / 2
		}
		left := int(v.X) + sp.DrawShift[0] - size[0]/2
		bottom := int(v.Y) + Tile/2 + dy
		out = append(out, penOccluder{image.Rect(left, bottom-size[1], left+size[0], bottom), v.Y + float64(sortY)})
	}
	return out
}

// Conservative full 32x32 animal frame registration from animalart: cow
// pivot (16,27), chicken (16,24). For a segment drawn behind a house, every
// possible interpolated frame must miss its projected image. If the feet are
// in front of the house, y-sort draws the animal on top, so overlap is fine.
func penAnimalVisible(kind Kind, a, b world.Vec, occluders []penOccluder) bool {
	footY := 24.
	if kind == Barn {
		footY = 27
	}
	minY, maxY := min(a.Y, b.Y), max(a.Y, b.Y)
	for _, h := range occluders {
		if minY >= h.sortY {
			continue
		}
		left, right := min(a.X, b.X)-16, max(a.X, b.X)+16
		top, bottom := minY-footY, min(maxY, h.sortY)-footY+32
		if left < float64(h.bounds.Max.X) && right > float64(h.bounds.Min.X) && top < float64(h.bounds.Max.Y) && bottom > float64(h.bounds.Min.Y) {
			return false
		}
	}
	return true
}

func cellList(ids []int) []Cell {
	c := make([]Cell, 0, len(ids))
	for _, id := range ids {
		c = append(c, From(id))
	}
	return c
}
func (s *State) ensurePenLayouts() {
	s.syncPenStructure()
	if s.penLayout.statuses != nil {
		return
	}
	s.penLayout.statuses = make(map[int]PenStatus)
	s.penLayout.roams = make(map[int][]pasture.Roam)
	s.penLayout.livestock = make(map[int][]pasture.LifeRoam)
	s.penLayout.standardLivestock = make(map[int][4]livestockTerritory)
	var indices, seeds []int
	for i, o := range s.Objects {
		if o.Kind.Pen() && !o.IsCustomPen() {
			s.penLayout.standardLivestock[i] = s.standardLivestockTerritories(o)
		}
		if o.IsCustomPen() {
			indices = append(indices, i)
			if o.Door().Valid() {
				seeds = append(seeds, o.Door().ID())
			} else {
				seeds = append(seeds, -1)
			}
		}
	}
	if len(indices) == 0 {
		return
	}
	g := pasture.Grid{Width: Cols, Height: Rows, Tiles: make([]pasture.Tile, Size)}
	gateSides := make(map[int][2]Cell)
	walk := make([]bool, Size)
	for id := 0; id < Size; id++ {
		p := From(id)
		tile := &g.Tiles[id]
		idx := s.Index(p)
		_, field := s.Fields[id]
		tile.Protected = farmPortalReserved(p)
		tile.Usable = Land(p) == Grass && idx < 0 && !field && !tile.Protected
		walk[id] = (Land(p) == Grass || Land(p) == Road) && idx < 0 && !field && !tile.Protected
		if idx >= 0 {
			o := s.Objects[idx]
			switch o.Kind {
			case Fence:
				tile.Boundary = pasture.Fence
			case Gate:
				tile.Boundary = pasture.Gate
				if a, b, ok := s.penGateSides(p); ok && s.penGateSweep(a, b) {
					gateSides[id] = [2]Cell{a, b}
				}
			default:
				tile.StandardFootprint = o.Kind.Pen() && !o.IsCustomPen()
			}
		}
	}
	// Stamp actual resource ground, not 25,600 resource registry scans.
	for n := range s.SurfaceResources {
		for y := max(0, n.Ground.Min.Y/Tile); y <= min(Rows-1, (n.Ground.Max.Y-1)/Tile); y++ {
			for x := max(0, n.Ground.Min.X/Tile); x <= min(Cols-1, (n.Ground.Max.X-1)/Tile); x++ {
				g.Tiles[At(y, x).ID()].Usable = false
				walk[At(y, x).ID()] = false
			}
		}
	}
	access := s.penPlayerReachable(gateSides)
	for id, sides := range gateSides {
		g.Tiles[id].GateAccess = access[sides[0].ID()] && access[sides[1].ID()]
	}
	regions := pasture.Analyze(g, seeds)
	occluders := penVisualOccluders(s.Objects)
	for j, i := range indices {
		o := s.Objects[i]
		mode, lvl := o.PenModeLevel()
		reg := regions[j]
		// A second Custom house with its seed outside/on the boundary is
		// not caught by shared-seed counting. Its physical footprint still
		// belongs to that other pen and cannot be absorbed in this region.
		if len(reg.Cells) > 0 {
			for _, id := range reg.Cells {
				other := s.Index(From(id))
				if other >= 0 && other != i && s.Objects[other].Kind.Pen() {
					reg.Reason = pasture.SharedRegion
					if !s.Objects[other].IsCustomPen() {
						reg.Reason = pasture.StandardConflict
					}
					break
				}
			}
		}
		status := PenStatus{Mode: mode, Level: lvl, LevelCapacity: o.penLevelCapacity(), Reason: reg.Reason, Region: cellList(reg.Cells), Gates: cellList(reg.Gates), Gaps: cellList(reg.Gaps)}
		if reg.Reason == pasture.Ready && seeds[j] >= 0 && access[seeds[j]] {
			// Motion evidence is evaluated only for actual interior tiles.
			motion := make([]pasture.Reach, Size)
			usable := slices.Clone(g.Tiles)
			for _, id := range reg.Cells {
				p := From(id)
				if !walk[id] || !s.penAnimalSweep(o.Kind, p, p) || !penAnimalVisible(o.Kind, p.Center(), p.Center(), occluders) {
					usable[id].Usable = false
					continue
				}
				motion[id] = pasture.Reach{Safe: true, Anchor: g.Tiles[id].Usable}
			}
			for _, id := range reg.Cells {
				if !motion[id].Safe {
					continue
				}
				p := From(id)
				for k, d := range penDirs {
					q := p.Add(d.Row, d.Col)
					if q.Valid() && motion[q.ID()].Safe && s.penAnimalSweep(o.Kind, p, q) && penAnimalVisible(o.Kind, p.Center(), q.Center(), occluders) {
						motion[id].Edges |= penBits[k]
					}
				}
			}
			// The seeded player service lane is excluded from stocking but
			// remains traversable for animal movement. Reserve a shortest
			// path to the first reachable gate-side via safe ground.
			if lane := s.penServiceLane(reg, seeds[j], motion, gateSides); len(lane) > 0 {
				for _, id := range lane {
					usable[id].Usable = false
					motion[id].Anchor = false
				}
				status.ShelterSeed = From(seeds[j])
				status.ServiceLane = cellList(lane)
				// Use the verified 32x16 trough, footY=14. Both occupied
				// horizontal cells are excluded; the art lane can use the
				// exact world anchor without inventing an overlay position.
				trough, anchor, ok := s.penTrough(lane, motion, usable)
				if !ok {
					status.Reason = PenNoSafePath
					s.penLayout.statuses[i] = status
					continue
				}
				status.HasTrough = true
				status.TroughAnchor = anchor
				status.TroughCells = cellList(trough[:])
				for _, id := range trough {
					usable[id].Usable = false
					motion[id] = pasture.Reach{}
				}
				density := 4
				if o.Kind == Barn {
					density = 6
				}
				local := pasture.Grid{Width: Cols, Height: Rows, Tiles: usable}
				c := pasture.Evaluate(local, reg, seeds[j], motion, density, lvl, 4)
				status.Reason = c.Reason
				status.UsableTiles = len(c.Usable)
				status.AreaCapacity = c.AreaCapacity
				status.AnchorCapacity = c.AnchorCapacity
				status.Capacity = c.Actual
				status.Usable = cellList(c.Usable)
				status.Excluded = cellList(c.Excluded)
				status.Anchors = cellList(c.Anchors)
				if roams, ok := pasture.AssignRoams(local, reg, motion, c.Anchors, 4); ok {
					s.penLayout.roams[i] = roams
					s.penLayout.livestock[i] = pasture.AssignLifeRoams(local, reg, motion, roams, 4)
				} else {
					status.Capacity = 0
					status.Reason = PenNoSafePath
				}
			} else {
				status.Reason = PenNoSafePath
			}
		} else if reg.Reason == pasture.Ready {
			status.Reason = PenNoGate
		}
		s.penLayout.statuses[i] = status
	}
}
func (s *State) penServiceLane(reg pasture.Region, seed int, motion []pasture.Reach, sides map[int][2]Cell) []int {
	if seed < 0 || !motion[seed].Safe || !s.contactsFree(From(seed).Center(), From(seed).Center()) {

		return nil
	}
	target := make(map[int]bool)
	for _, gate := range reg.Gates {
		if ab, ok := sides[gate]; ok {
			for _, p := range ab {
				if motion[p.ID()].Safe {
					target[p.ID()] = true
				}
			}
		}
	}

	parent := make(map[int]int)
	parent[seed] = -1
	queue := []int{seed}
	for h := 0; h < len(queue); h++ {
		id := queue[h]
		if target[id] {
			var path []int
			for p := id; p >= 0; p = parent[p] {
				path = append(path, p)
			}
			return path
		}
		for k, d := range penDirs {
			q := From(id).Add(d.Row, d.Col)
			if !q.Valid() || motion[id].Edges&penBits[k] == 0 || !motion[q.ID()].Safe || !s.routeEdge(From(id).Center(), q.Center()) {
				continue
			}
			if _, seen := parent[q.ID()]; seen {
				continue
			}
			parent[q.ID()] = id
			queue = append(queue, q.ID())
		}
	}

	return nil
}

// penTrough finds a two-tile reserved horizontal sprite footprint beside
// the actual player-swept service lane, preferring the house end.
func (s *State) penTrough(lane []int, motion []pasture.Reach, usable []pasture.Tile) ([2]int, world.Vec, bool) {
	for k := len(lane) - 1; k >= 0; k-- {
		p := From(lane[k])
		for _, d := range penDirs {
			q := p.Add(d.Row, d.Col)
			if !q.Valid() || !s.routeEdge(p.Center(), q.Center()) {
				continue
			}
			for _, left := range []Cell{q, q.Add(0, -1)} {
				right := left.Add(0, 1)
				if !left.Valid() || !right.Valid() {
					continue
				}
				a, b := left.ID(), right.ID()
				if !usable[a].Usable || !usable[b].Usable || !motion[a].Safe || !motion[b].Safe {
					continue
				}
				return [2]int{a, b}, world.Vec{X: float64(right.Col * Tile), Y: float64(left.Row*Tile + 14)}, true
			}
		}
	}
	return [2]int{}, world.Vec{}, false
}

// PenAnimalPose is a presentation-only safe position. False means sheltered;
// renderer must not draw an animal at a guessed location. Standard unchanged.
func (s *State) PenAnimalPose(index, slot int, frac float64) (world.Vec, bool) {
	if index < 0 || index >= len(s.Objects) {
		return world.Vec{}, false
	}
	o := s.Objects[index]
	if !o.Kind.Pen() || slot < 0 || slot >= len(o.Herd) {
		return world.Vec{}, false
	}
	if !o.IsCustomPen() {
		return s.AnimalPos(o, slot, frac), true
	}
	s.ensurePenLayouts()
	v := s.penLayout.statuses[index]
	paths := s.penLayout.roams[index]
	if v.Reason != PenReady || slot >= v.AnchorCapacity || slot >= v.Capacity || slot >= len(paths) {
		return world.Vec{}, false
	}
	p := paths[slot]
	a, b := From(p.Start).Center(), From(p.End).Center()
	t := (float64(s.Minutes)+frac)/4 + float64(o.Herd[slot].ID)
	blend := (.5 - .5*math.Cos(math.Pi*t)) * (1 - max(s.Rain(), max(min(1, (s.Hour()-18)/2), min(1, (6-s.Hour())/2))))
	return world.Vec{X: a.X + (b.X-a.X)*blend, Y: a.Y + (b.Y-a.Y)*blend}, true
}

// PreparePenLayouts is the Update-side warmup. Call once after committed
// structure/field/upgrade changes and before drawing animal poses. With an
// unchanged revision it is constant time; Draw reads the prepared cache.
func (s *State) PreparePenLayouts() {
	if s != nil {
		s.ensurePenLayouts()
	}
}
