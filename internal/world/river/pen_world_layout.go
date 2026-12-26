package river

import (
	"math"
	"slices"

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
func (s *State) hasCustomPens() bool {
	for _, o := range s.Objects {
		if o.IsCustomPen() {
			return true
		}
	}
	return false
}

type penLayoutCache struct {
	epoch, revision uint64
	statuses        map[int]PenStatus
	roams           map[int][]pasture.Roam
}

// InvalidatePenLayout is also the L2 hook after a successful level/mode change.
// Structural mutation uses structureEpoch, and field occupancy calls this hook.
func (s *State) InvalidatePenLayout() {
	s.penLayout.revision++
	s.penLayout.statuses = nil
	s.penLayout.roams = nil
}
func (s *State) syncPenEpoch() {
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
	return PenRef{ID: id, Kind: o.Kind, Foot: o.Foot, LayoutRevision: s.penLayout.revision, owner: s, structure: s.structureEpoch}, true
}
func (s *State) ResolvePenRef(ref PenRef) (int, bool) {
	if s == nil || ref.owner != s || ref.structure != s.structureEpoch {
		return -1, false
	}
	s.syncPenEpoch()
	if ref.LayoutRevision != s.penLayout.revision {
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
	return v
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
func cellList(ids []int) []Cell {
	c := make([]Cell, 0, len(ids))
	for _, id := range ids {
		c = append(c, From(id))
	}
	return c
}
func (s *State) ensurePenLayouts() {
	s.syncPenEpoch()
	if s.penLayout.statuses != nil {
		return
	}
	s.penLayout.statuses = make(map[int]PenStatus)
	s.penLayout.roams = make(map[int][]pasture.Roam)
	var indices, seeds []int
	for i, o := range s.Objects {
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
	for j, i := range indices {
		o := s.Objects[i]
		mode, lvl := o.PenModeLevel()
		reg := regions[j]
		status := PenStatus{Mode: mode, Level: lvl, LevelCapacity: o.penLevelCapacity(), Reason: reg.Reason, Region: cellList(reg.Cells), Gates: cellList(reg.Gates), Gaps: cellList(reg.Gaps)}
		if reg.Reason == pasture.Ready && seeds[j] >= 0 && access[seeds[j]] {
			// Motion evidence is evaluated only for actual interior tiles.
			motion := make([]pasture.Reach, Size)
			usable := slices.Clone(g.Tiles)
			for _, id := range reg.Cells {
				p := From(id)
				if !walk[id] || !s.penAnimalSweep(o.Kind, p, p) {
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
					if q.Valid() && motion[q.ID()].Safe && s.penAnimalSweep(o.Kind, p, q) {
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
				// Keep next clear interior tile reserved for the trough.
				for _, d := range penDirs {
					q := From(seeds[j]).Add(d.Row, d.Col)
					if q.Valid() && usable[q.ID()].Usable && motion[q.ID()].Safe {
						usable[q.ID()].Usable = false
						motion[q.ID()].Anchor = false
						break
					}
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
	if seed < 0 || !motion[seed].Safe {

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
			if !q.Valid() || motion[id].Edges&penBits[k] == 0 || !motion[q.ID()].Safe {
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
