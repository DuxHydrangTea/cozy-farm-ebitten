package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type clientPenNode struct {
	pos       world.Vec
	neighbors [4]int
	deg       int
	grazeable bool
}

type clientPenTerritory struct {
	objectIndex int
	kind        r.Kind
	foot        r.Cell
	penID       uint64
	custom      bool
	visible     int
	nodes       []clientPenNode
	anchors     []int
}

type clientAnimalSlot struct {
	objectIndex int
	slot        int
	animalID    int
	kind        r.Kind
	foot        r.Cell
	penID       uint64
	custom      bool

	home        world.Vec
	pos         world.Vec
	from        world.Vec
	to          world.Vec
	node        int
	prevNode    int
	path        [6]int
	pathLen     int
	pathIdx     int
	legLen      float64
	legDist     float64
	walkDist    float64
	speed       float64
	facing      string
	action      r.LivestockAction
	timer       float64
	elapsed     float64
	rng         uint64
	initialized bool
}

// riverClientLivestock drives purely cosmetic, client-side autonomous roaming
// and grazing for farm livestock in MMO mode. Updated only on the Ebitengine
// Update thread; Draw performs O(1) read-only pose lookups with zero world or
// save mutation.
type riverClientLivestock struct {
	account, farm string
	owner         *r.State
	geomOwner     *r.State
	geomRevision  r.PenVisualRevision
	mmoProjection bool
	lastAt        time.Time
	haveTime      bool

	territories []clientPenTerritory
	penOffset   []int
	penSlots    []int
	animals     []clientAnimalSlot
	prevAnimals []clientAnimalSlot
	cellIndex   map[int]int
}

func (c *riverClientLivestock) resetAll(account, farm string) {
	c.account = account
	c.farm = farm
	c.settle()
	c.geomOwner = nil
	c.territories = c.territories[:0]
	c.prevAnimals = c.prevAnimals[:0]
}

func (c *riverClientLivestock) settle() {
	c.owner = nil
	c.mmoProjection = false
	c.haveTime = false
	c.lastAt = time.Time{}
	c.animals = c.animals[:0]
	c.penOffset = c.penOffset[:0]
	c.penSlots = c.penSlots[:0]
}

func (c *riverClientLivestock) sameAccountFarm(account, farm string) bool {
	return account != "" && farm != "" && c.account == account && c.farm == farm
}

func (c *riverClientLivestock) sameMMOProjection(owner *r.State) bool {
	return c.mmoProjection && c.owner != nil && owner != nil && !owner.InTown() && !owner.InInterior() &&
		owner.Realtime != nil && owner.Realtime == c.owner.Realtime &&
		len(owner.Objects) > 0 && len(owner.Objects) == len(c.owner.Objects) &&
		&owner.Objects[0] == &c.owner.Objects[0]
}

func clientAnimalMix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func clientAnimalNextUnit(rng *uint64) float64 {
	*rng = clientAnimalMix(*rng)
	return float64(*rng>>11) * (1. / (1 << 53))
}

func clientAnimalNextInt(rng *uint64, n int) int {
	if n <= 1 {
		return 0
	}
	*rng = clientAnimalMix(*rng)
	return int(*rng % uint64(n))
}

func clientLivestockFacingVec(from, to world.Vec, fallback string) string {
	dx, dy := to.X-from.X, to.Y-from.Y
	if math.Abs(dx) < 1e-4 && math.Abs(dy) < 1e-4 {
		if fallback != "" {
			return fallback
		}
		return "south"
	}
	if math.Abs(dx) >= math.Abs(dy) {
		if dx >= 0 {
			return "east"
		}
		return "west"
	}
	if dy < 0 {
		return "north"
	}
	return "south"
}

func (c *riverClientLivestock) rebuildTerritories(s *r.State) {
	s.PreparePenLayouts()
	c.territories = c.territories[:0]
	if c.cellIndex == nil {
		c.cellIndex = make(map[int]int, 128)
	}
	for i, o := range s.Objects {
		if !o.Kind.Pen() || len(o.Herd) == 0 {
			continue
		}
		var penID uint64
		if o.Pen != nil {
			penID = o.Pen.ID
		}
		ter := clientPenTerritory{
			objectIndex: i,
			kind:        o.Kind,
			foot:        o.Foot,
			penID:       penID,
			custom:      o.IsCustomPen(),
		}
		if ter.custom {
			v, ok := s.PenStatusAt(i)
			if !ok || v.Reason != r.PenReady {
				c.territories = append(c.territories, ter)
				continue
			}
			ter.visible = min(len(o.Herd), min(v.AnchorCapacity, v.Capacity))
			if ter.visible <= 0 {
				c.territories = append(c.territories, ter)
				continue
			}
			clear(c.cellIndex)
			addCell := func(cell r.Cell, grazeable bool) {
				if !cell.Valid() {
					return
				}
				id := cell.ID()
				if idx, exists := c.cellIndex[id]; exists {
					if grazeable {
						ter.nodes[idx].grazeable = true
					}
					return
				}
				pos := cell.Center()
				if !s.LivestockStepClear(o.Kind, pos, pos) {
					return
				}
				c.cellIndex[id] = len(ter.nodes)
				ter.nodes = append(ter.nodes, clientPenNode{pos: pos, grazeable: grazeable})
			}
			for _, cell := range v.Usable {
				addCell(cell, true)
			}
			for _, cell := range v.ServiceLane {
				addCell(cell, false)
			}
			dirs := [...]r.Cell{r.At(-1, 0), r.At(0, 1), r.At(1, 0), r.At(0, -1)}
			for id, idx := range c.cellIndex {
				p := r.From(id)
				node := &ter.nodes[idx]
				for _, d := range dirs {
					q := p.Add(d.Row, d.Col)
					if !q.Valid() {
						continue
					}
					nIdx, ok := c.cellIndex[q.ID()]
					if !ok || node.deg >= len(node.neighbors) {
						continue
					}
					if s.LivestockStepClear(o.Kind, node.pos, ter.nodes[nIdx].pos) {
						node.neighbors[node.deg] = nIdx
						node.deg++
					}
				}
			}
			for _, anchor := range v.Anchors {
				if idx, ok := c.cellIndex[anchor.ID()]; ok {
					ter.anchors = append(ter.anchors, idx)
				}
			}
			c.territories = append(c.territories, ter)
			continue
		}

		// Standard Coop / Barn: build verified multi-waypoint yard loops around
		// the 4 collision-free yard lanes (avoiding decorative troughs/rails).
		ter.visible = min(len(o.Herd), 4)
		for slot := 0; slot < 4; slot++ {
			base := o.Foot.Add(-1-slot/2*2, -2+slot%2*3).Center()
			if !s.LivestockStepClear(o.Kind, base, base) {
				ter.anchors = append(ter.anchors, -1)
				continue
			}
			startIdx := len(ter.nodes)
			candidates := [6]world.Vec{
				base,
				base.Add(world.Vec{X: 8}),
				base.Add(world.Vec{X: 16}),
			}
			candCount := 3
			if slot < 2 {
				candidates[3] = base.Add(world.Vec{Y: 8})
				candidates[4] = base.Add(world.Vec{X: 8, Y: 8})
				candidates[5] = base.Add(world.Vec{X: 16, Y: 8})
				candCount = 6
			}
			localIdx := [6]int{-1, -1, -1, -1, -1, -1}
			for k := 0; k < candCount; k++ {
				pt := candidates[k]
				if s.LivestockStepClear(o.Kind, pt, pt) {
					localIdx[k] = len(ter.nodes)
					ter.nodes = append(ter.nodes, clientPenNode{pos: pt, grazeable: true})
				}
			}
			edges := [][2]int{{0, 1}, {1, 2}, {0, 3}, {1, 4}, {2, 5}, {3, 4}, {4, 5}}
			for _, e := range edges {
				a, b := localIdx[e[0]], localIdx[e[1]]
				if a < 0 || b < 0 {
					continue
				}
				if s.LivestockStepClear(o.Kind, ter.nodes[a].pos, ter.nodes[b].pos) {
					if ter.nodes[a].deg < 4 {
						ter.nodes[a].neighbors[ter.nodes[a].deg] = b
						ter.nodes[a].deg++
					}
					if ter.nodes[b].deg < 4 {
						ter.nodes[b].neighbors[ter.nodes[b].deg] = a
						ter.nodes[b].deg++
					}
				}
			}
			ter.anchors = append(ter.anchors, startIdx)
		}
		c.territories = append(c.territories, ter)
	}
	c.geomOwner = s
	c.geomRevision = s.PenVisualRevision()
}

func (c *riverClientLivestock) ensureTerritories(s *r.State) {
	rev := s.PenVisualRevision()
	if c.geomOwner != nil {
		if c.geomOwner == s && c.geomRevision == rev {
			return
		}
		if samePenSceneGeometry(c.geomOwner, s) {
			s.PreparePenLayouts()
			// Herd counts can grow/shrink via buy/retire without changing pen
			// fences; check visible counts quickly before reusing territories.
			countsMatch := true
			tIdx := 0
			for i, o := range s.Objects {
				if !o.Kind.Pen() || len(o.Herd) == 0 {
					continue
				}
				if tIdx >= len(c.territories) || c.territories[tIdx].objectIndex != i ||
					len(o.Herd) > c.territories[tIdx].visible && (!o.IsCustomPen() && c.territories[tIdx].visible < min(4, len(o.Herd)) || o.IsCustomPen()) {
					countsMatch = false
					break
				}
				tIdx++
			}
			if countsMatch && tIdx == len(c.territories) {
				c.geomOwner = s
				c.geomRevision = s.PenVisualRevision()
				return
			}
		}
	}
	c.rebuildTerritories(s)
}

func (c *riverClientLivestock) rebindOwner(next *r.State) {
	if next == nil {
		return
	}
	if c.geomOwner == c.owner {
		c.geomOwner = next
		c.geomRevision = next.PenVisualRevision()
	}
	c.owner = next
}

func findPriorAnimal(prev []clientAnimalSlot, kind r.Kind, foot r.Cell, penID uint64, custom bool, animalID int) (clientAnimalSlot, bool) {
	for i := range prev {
		a := &prev[i]
		if a.animalID == animalID && a.kind == kind && a.foot == foot && a.penID == penID && a.custom == custom && a.initialized {
			return *a, true
		}
	}
	return clientAnimalSlot{}, false
}

func nearestTerritoryNode(nodes []clientPenNode, pos world.Vec) int {
	best := -1
	bestDist := math.MaxFloat64
	for i := range nodes {
		d := world.Dist2(nodes[i].pos, pos)
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	return best
}

func (c *riverClientLivestock) nodeCrowded(penStart, penEnd, selfIdx int, target world.Vec, minSep2 float64) bool {
	for i := penStart; i < penEnd; i++ {
		if i == selfIdx {
			continue
		}
		other := &c.animals[i]
		if !other.initialized {
			continue
		}
		if world.Dist2(other.pos, target) < minSep2 || (other.action == r.LivestockWalk && world.Dist2(other.to, target) < minSep2) {
			return true
		}
	}
	return false
}

func (c *riverClientLivestock) planStroll(a *clientAnimalSlot, ter *clientPenTerritory, penStart, penEnd, selfIdx int, paceScale float64) bool {
	if a.node < 0 || a.node >= len(ter.nodes) || ter.nodes[a.node].deg == 0 {
		return false
	}
	maxSteps := 2
	if ter.custom && len(ter.nodes) >= 12 {
		maxSteps = 4
	} else if len(ter.nodes) >= 5 {
		maxSteps = 3
	}
	steps := 1 + clientAnimalNextInt(&a.rng, maxSteps)
	minSep := 15.0
	if a.kind == r.Barn {
		minSep = 20.0
	}
	minSep2 := minSep * minSep

	cur := a.node
	prev := a.prevNode
	a.pathLen = 0
	for step := 0; step < steps && a.pathLen < len(a.path); step++ {
		nd := &ter.nodes[cur]
		if nd.deg == 0 {
			break
		}
		startPick := clientAnimalNextInt(&a.rng, nd.deg)
		chosen := -1
		fallback := -1
		for k := 0; k < nd.deg; k++ {
			cand := nd.neighbors[(startPick+k)%nd.deg]
			if cand < 0 || cand >= len(ter.nodes) {
				continue
			}
			if fallback < 0 && (cand != prev || nd.deg == 1) {
				fallback = cand
			}
			if cand == prev && nd.deg > 1 {
				continue
			}
			if !c.nodeCrowded(penStart, penEnd, selfIdx, ter.nodes[cand].pos, minSep2) {
				chosen = cand
				break
			}
		}
		if chosen < 0 {
			if step == 0 && fallback >= 0 && !c.nodeCrowded(penStart, penEnd, selfIdx, ter.nodes[fallback].pos, minSep2*0.45) {
				chosen = fallback
			} else {
				break
			}
		}
		a.path[a.pathLen] = chosen
		a.pathLen++
		prev = cur
		cur = chosen
	}
	if a.pathLen == 0 {
		return false
	}
	nextNode := a.path[0]
	a.pathIdx = 0
	a.prevNode = a.node
	a.from = a.pos
	a.to = ter.nodes[nextNode].pos
	a.legLen = math.Hypot(a.to.X-a.from.X, a.to.Y-a.from.Y)
	if a.legLen <= 0.05 {
		a.node = nextNode
		a.pos = a.to
		a.pathLen = 0
		return false
	}
	a.legDist = 0
	a.walkDist = 0
	a.elapsed = 0
	baseSpeed := 19.0 + 5.5*clientAnimalNextUnit(&a.rng)
	if a.kind == r.Barn {
		baseSpeed = 13.5 + 4.8*clientAnimalNextUnit(&a.rng)
	}
	a.speed = baseSpeed * paceScale
	a.facing = clientLivestockFacingVec(a.from, a.to, a.facing)
	a.action = r.LivestockWalk
	return true
}

func startAnimalDwell(a *clientAnimalSlot, ter *clientPenTerritory, calm bool) {
	graze := a.node >= 0 && a.node < len(ter.nodes) && ter.nodes[a.node].grazeable
	a.legDist = 0
	a.walkDist = 0
	a.elapsed = 0
	a.pathLen = 0
	a.pathIdx = 0
	if graze && clientAnimalNextUnit(&a.rng) < 0.65 {
		a.action = r.LivestockForage
		a.timer = 1.3 + 1.9*clientAnimalNextUnit(&a.rng)
	} else {
		a.action = r.LivestockIdle
		a.timer = 0.9 + 1.6*clientAnimalNextUnit(&a.rng)
	}
	if calm {
		a.timer *= 1.3
	}
}

func (c *riverClientLivestock) initAnimal(a *clientAnimalSlot, ter *clientPenTerritory, penStart, penEnd, selfIdx int, paceScale float64, calm bool) {
	a.rng = clientAnimalMix(uint64(a.animalID)*0x9e3779b97f4a7c15 ^ uint64(a.foot.ID()+1)*0xbf58476d1ce4e5b9 ^ a.penID)
	anchorNode := -1
	if a.slot >= 0 && a.slot < len(ter.anchors) {
		anchorNode = ter.anchors[a.slot]
	}
	if (anchorNode < 0 || anchorNode >= len(ter.nodes)) && len(ter.nodes) > 0 {
		anchorNode = a.slot % len(ter.nodes)
	}
	if anchorNode < 0 || anchorNode >= len(ter.nodes) {
		return
	}
	a.node = anchorNode
	a.prevNode = -1
	a.home = ter.nodes[anchorNode].pos
	a.pos = a.home
	a.from = a.home
	a.to = a.home
	dirs := [...]string{"south", "east", "west", "north"}
	a.facing = dirs[clientAnimalNextInt(&a.rng, len(dirs))]
	a.initialized = true

	// Stagger initial phases so pastures are immediately lively on login.
	roll := clientAnimalNextUnit(&a.rng)
	if roll < 0.48 && c.planStroll(a, ter, penStart, penEnd, selfIdx, paceScale) {
		frac := 0.15 + 0.70*clientAnimalNextUnit(&a.rng)
		a.legDist = a.legLen * frac
		a.walkDist = a.legDist
		if a.speed > 0 {
			a.elapsed = a.legDist / a.speed
		}
		a.pos = world.Vec{
			X: a.from.X + (a.to.X-a.from.X)*frac,
			Y: a.from.Y + (a.to.Y-a.from.Y)*frac,
		}
		return
	}
	startAnimalDwell(a, ter, calm)
	a.elapsed = a.timer * (0.2 + 0.65*clientAnimalNextUnit(&a.rng))
}

func (c *riverClientLivestock) stepAnimal(a *clientAnimalSlot, ter *clientPenTerritory, penStart, penEnd, selfIdx int, dt, paceScale float64, calm bool) {
	if !a.initialized || dt <= 0 {
		return
	}
	remaining := dt
	for guard := 0; guard < 4 && remaining > 1e-6; guard++ {
		if a.action == r.LivestockWalk {
			if a.speed <= 0 || a.legLen <= 1e-5 {
				a.pos = a.to
				startAnimalDwell(a, ter, calm)
				continue
			}
			need := (a.legLen - a.legDist) / a.speed
			if remaining < need {
				step := remaining * a.speed
				a.legDist += step
				a.walkDist += step
				a.elapsed += remaining
				w := min(1, max(0, a.legDist/a.legLen))
				a.pos = world.Vec{
					X: a.from.X + (a.to.X-a.from.X)*w,
					Y: a.from.Y + (a.to.Y-a.from.Y)*w,
				}
				return
			}
			// Reached current waypoint.
			remaining -= max(0, need)
			a.walkDist += max(0, a.legLen-a.legDist)
			a.elapsed += max(0, need)
			a.pos = a.to
			if a.pathIdx >= 0 && a.pathIdx < a.pathLen {
				a.node = a.path[a.pathIdx]
			}
			a.pathIdx++
			if a.pathIdx < a.pathLen {
				nextNode := a.path[a.pathIdx]
				if nextNode >= 0 && nextNode < len(ter.nodes) {
					a.prevNode = a.node
					a.from = a.pos
					a.to = ter.nodes[nextNode].pos
					a.legLen = math.Hypot(a.to.X-a.from.X, a.to.Y-a.from.Y)
					a.legDist = 0
					if a.legLen > 0.05 {
						a.facing = clientLivestockFacingVec(a.from, a.to, a.facing)
						continue
					}
				}
			}
			startAnimalDwell(a, ter, calm)
			continue
		}

		// Resting or grazing dwell.
		left := a.timer - a.elapsed
		if remaining < left {
			a.elapsed += remaining
			return
		}
		remaining -= max(0, left)
		if !c.planStroll(a, ter, penStart, penEnd, selfIdx, paceScale) {
			// Single-point or temporarily crowded node: occasionally glance
			// left/right and alternate grazing/idling cozily.
			if clientAnimalNextUnit(&a.rng) < 0.45 {
				if a.facing == "east" {
					a.facing = "west"
				} else {
					a.facing = "east"
				}
			}
			startAnimalDwell(a, ter, calm)
		}
	}
}

func (c *riverClientLivestock) update(account, farm string, s *r.State, now time.Time, active, farmScene, reduced bool) {
	if !c.sameAccountFarm(account, farm) {
		c.resetAll(account, farm)
	}
	if !active || !farmScene || s == nil || s.InTown() || s.InInterior() {
		c.settle()
		return
	}
	dt := 0.0
	if c.haveTime && !now.IsZero() && now.After(c.lastAt) {
		dt = min(0.05, now.Sub(c.lastAt).Seconds())
	}
	if !now.IsZero() {
		c.lastAt = now
		c.haveTime = true
	}

	calm := s.Hour() < 6 || s.Hour() >= 19 || s.Rain() >= 0.5
	paceScale := 1.0
	if calm {
		paceScale = 0.75
	}

	if c.owner != s {
		c.ensureTerritories(s)
		c.prevAnimals, c.animals = c.animals, c.prevAnimals[:0]
		if cap(c.penOffset) < len(s.Objects) {
			c.penOffset = make([]int, len(s.Objects))
			c.penSlots = make([]int, len(s.Objects))
		} else {
			c.penOffset = c.penOffset[:len(s.Objects)]
			c.penSlots = c.penSlots[:len(s.Objects)]
		}
		for i := range c.penOffset {
			c.penOffset[i] = -1
			c.penSlots[i] = 0
		}

		for tIdx := range c.territories {
			ter := &c.territories[tIdx]
			objIdx := ter.objectIndex
			if objIdx < 0 || objIdx >= len(s.Objects) || ter.visible <= 0 || len(ter.nodes) == 0 {
				continue
			}
			o := s.Objects[objIdx]
			penStart := len(c.animals)
			c.penOffset[objIdx] = penStart
			limit := min(ter.visible, len(o.Herd))
			c.penSlots[objIdx] = limit
			for slot := 0; slot < limit; slot++ {
				animalID := o.Herd[slot].ID
				entry := clientAnimalSlot{
					objectIndex: objIdx,
					slot:        slot,
					animalID:    animalID,
					kind:        ter.kind,
					foot:        ter.foot,
					penID:       ter.penID,
					custom:      ter.custom,
				}
				if prior, ok := findPriorAnimal(c.prevAnimals, ter.kind, ter.foot, ter.penID, ter.custom, animalID); ok &&
					s.LivestockStepClear(ter.kind, prior.pos, prior.pos) {
					prior.objectIndex = objIdx
					prior.slot = slot
					if slot >= 0 && slot < len(ter.anchors) && ter.anchors[slot] >= 0 && ter.anchors[slot] < len(ter.nodes) {
						prior.home = ter.nodes[ter.anchors[slot]].pos
					}
					if prior.node < 0 || prior.node >= len(ter.nodes) || world.Dist2(ter.nodes[prior.node].pos, prior.pos) > 36*36 {
						prior.node = nearestTerritoryNode(ter.nodes, prior.pos)
						prior.pathLen = 0
					}
					if prior.action == r.LivestockWalk && !s.LivestockStepClear(ter.kind, prior.pos, prior.to) {
						prior.to = prior.pos
						startAnimalDwell(&prior, ter, calm)
					}
					entry = prior
				}
				c.animals = append(c.animals, entry)
			}
			penEnd := len(c.animals)
			for idx := penStart; idx < penEnd; idx++ {
				if !c.animals[idx].initialized {
					c.initAnimal(&c.animals[idx], ter, penStart, penEnd, idx, paceScale, calm)
				}
			}
		}
		c.owner = s
	}

	c.mmoProjection = true
	if reduced || dt <= 0 {
		return
	}
	for tIdx := range c.territories {
		ter := &c.territories[tIdx]
		if ter.objectIndex < 0 || ter.objectIndex >= len(c.penOffset) {
			continue
		}
		penStart := c.penOffset[ter.objectIndex]
		count := c.penSlots[ter.objectIndex]
		if penStart < 0 || count <= 0 {
			continue
		}
		penEnd := penStart + count
		for idx := penStart; idx < penEnd; idx++ {
			c.stepAnimal(&c.animals[idx], ter, penStart, penEnd, idx, dt, paceScale, calm)
		}
	}
}

func (c *riverClientLivestock) pose(s *r.State, index, slot int, reduced bool) (r.LivestockPose, bool) {
	if s == nil || (c.owner != s && !c.sameMMOProjection(s)) {
		return r.LivestockPose{}, false
	}
	if index < 0 || index >= len(c.penOffset) || slot < 0 {
		return r.LivestockPose{}, false
	}
	start := c.penOffset[index]
	count := c.penSlots[index]
	if start < 0 || slot >= count || start+slot >= len(c.animals) {
		return r.LivestockPose{}, false
	}
	a := &c.animals[start+slot]
	if !a.initialized {
		return r.LivestockPose{}, false
	}
	if reduced {
		return r.LivestockPose{
			Position: a.home,
			Facing:   "south",
			Action:   r.LivestockIdle,
		}, true
	}
	dist := 0.0
	if a.action == r.LivestockWalk {
		dist = a.walkDist
	}
	return r.LivestockPose{
		Position: a.pos,
		Facing:   a.facing,
		Action:   a.action,
		Distance: dist,
		Elapsed:  a.elapsed,
	}, true
}

func (c *riverClientLivestock) activeFor(s *r.State) bool {
	return s != nil && (c.owner == s || c.sameMMOProjection(s))
}
