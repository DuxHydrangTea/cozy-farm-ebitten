package river

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"

	"cozyfarm.local/golang/internal/world"
)

//go:embed resource-nodes.v1.json
var surfaceNodeJSON []byte
var surfaceCatalog = loadSurfaceCatalog()

func loadSurfaceCatalog() *ResourceNodes {
	var doc struct {
		Version int                `json:"version"`
		Nodes   []ResourceNodeSpec `json:"nodes"`
	}
	d := json.NewDecoder(bytes.NewReader(surfaceNodeJSON))
	d.DisallowUnknownFields()
	if err := d.Decode(&doc); err != nil {
		panic(fmt.Errorf("River resource nodes: %w", err))
	}
	if doc.Version != 1 || len(doc.Nodes) == 0 || d.Decode(new(any)) != io.EOF {
		panic("invalid River resource node catalog")
	}
	for _, spec := range doc.Nodes {
		if _, ok := surfaceMaterial(spec.MaterialKey); !ok {
			panic("unknown River node material " + spec.MaterialKey)
		}
	}
	n, err := NewResourceNodes(doc.Nodes, nil)
	if err != nil {
		panic(err)
	}
	return n
}

func surfaceMaterial(key string) (FarmItem, bool) {
	switch key {
	case "material.stone":
		return StoneItem, true
	case "material.ore":
		return OreItem, true
	default:
		return FarmItemCount, false
	}
}

// SurfaceResource is a detached gameplay/render view. Ground is the exact
// physical footprint used by movement, authored occupancy and debug overlays.
type SurfaceResource struct {
	ID                        string
	Anchor                    Cell
	Ground                    image.Rectangle
	Item                      FarmItem
	Hits, Remaining, Quantity int
}

func (s *State) surfaceResource(id string) (SurfaceResource, bool) {
	spec, exists := surfaceCatalog.spec[id]
	if !s.surfaceNodesEnabled || !exists {
		return SurfaceResource{}, false
	}
	remaining := spec.Hits
	for _, delta := range s.ResourceNodeDeltas {
		if delta.ID == id {
			remaining = delta.Remaining
			break
		}
	}
	item, _ := surfaceMaterial(spec.MaterialKey)
	return SurfaceResource{id, spec.Anchor, surfaceCatalog.ground[id], item, spec.Hits, remaining, spec.Yield}, true
}

func (s *State) SurfaceResources(yield func(SurfaceResource) bool) {
	for _, id := range surfaceCatalog.order {
		if node, ok := s.surfaceResource(id); ok && node.Remaining > 0 && !yield(node) {
			return
		}
	}
}

func (s *State) SurfaceResourceAt(p Cell) (SurfaceResource, bool) {
	if !s.InTown() {
		for n := range s.SurfaceResources {
			if n.Anchor == p {
				return n, true
			}
		}
	}
	return SurfaceResource{}, false
}

func surfaceBoundsHits(l, t, r, b float64, q image.Rectangle) bool {
	// Identical edge behavior to the ordinary solid-object sole checks.
	return l < float64(q.Max.X) && r >= float64(q.Min.X) && t < float64(q.Max.Y) && b >= float64(q.Min.Y)
}

func (s *State) surfaceCollision(l, t, r, b float64, except string) bool {
	if !s.surfaceNodesEnabled {
		return false
	}
	for _, id := range surfaceCatalog.order {
		if id == except || !surfaceBoundsHits(l, t, r, b, surfaceCatalog.ground[id]) {
			continue
		}
		if n, ok := s.surfaceResource(id); ok && n.Remaining > 0 {
			return true
		}
	}
	return false
}

func surfaceCellRect(p Cell) image.Rectangle {
	return image.Rect(p.Col*Tile, p.Row*Tile, (p.Col+1)*Tile, (p.Row+1)*Tile)
}

func (s *State) surfaceCovers(q image.Rectangle) bool {
	for n := range s.SurfaceResources {
		if n.Ground.Overlaps(q) {
			return true
		}
	}
	return false
}

func (s *State) surfaceOverlapsObject(q image.Rectangle, i int) bool {
	o := s.Objects[i]
	for p := range o.Cells {
		// Reservations matter even for non-solid decorative props. Their
		// visual footprint shifts with quarter-tile placement, especially
		// at the right/bottom edge of a neighboring anchor.
		cell := surfaceCellRect(p)
		if q.Overlaps(cell) || q.Overlaps(cell.Add(image.Pt(o.SubCol*4, o.SubRow*4))) {
			return true
		}
	}
	hit := false
	s.CollisionRects(i, func(rect image.Rectangle) bool {
		hit = q.Overlaps(rect)
		return !hit
	})
	return hit
}

func (s *State) surfaceObjectBlocksResource(i int) bool {
	for n := range s.SurfaceResources {
		if s.surfaceOverlapsObject(n.Ground, i) {
			return true
		}
	}
	return false
}

func (s *State) surfaceOccupied(q image.Rectangle) bool {
	// Away saves use town-local coordinates, not a second avatar on the farm.
	if !s.InTown() {
		a := PlayerContactPoints(s.Player)
		if surfaceBoundsHits(a[0].X, a[0].Y, a[2].X, a[2].Y, q) {
			return true
		}
	} else if s.TownVisit != nil {
		// Keep the declared return destination traversable while away.
		a := PlayerContactPoints(s.TownVisit.FarmReturn)
		if surfaceBoundsHits(a[0].X, a[0].Y, a[2].X, a[2].Y, q) {
			return true
		}
	}
	for row := q.Min.Y / Tile; row <= (q.Max.Y-1)/Tile; row++ {
		for col := q.Min.X / Tile; col <= (q.Max.X-1)/Tile; col++ {
			p := At(row, col)
			if farmPortalReserved(p) {
				return true
			}
			if _, ok := s.Fields[p.ID()]; ok {
				return true
			}
		}
	}
	for i := range s.Objects {
		if s.surfaceOverlapsObject(q, i) {
			return true
		}
	}
	return false
}

func (s *State) surfaceRuntime() *ResourceNodes {
	// Catalog maps and order are immutable; each command gets its own state.
	n := *surfaceCatalog
	n.state = make(map[string]ResourceNodeState, len(s.ResourceNodeDeltas)+1)
	for _, d := range s.ResourceNodeDeltas {
		n.state[d.ID] = d
	}
	return &n
}

func (s *State) hydrateSurfaceResources(loading bool) error {
	if _, err := NewResourceNodes(surfaceSpecs(), s.ResourceNodeDeltas); err != nil {
		return err
	}
	for _, d := range s.ResourceNodeDeltas {
		if d.RespawnDay > max(0, careDay(s.Minutes))+maxResourceNodeRespawnDays {
			return fmt.Errorf("ngày hồi điểm khai thác không hợp lệ: %s", d.ID)
		}
	}
	s.surfaceNodesEnabled = true
	for n := range s.SurfaceResources {
		if !s.surfaceOccupied(n.Ground) {
			continue
		}
		if !loading || n.Remaining != n.Hits {
			return fmt.Errorf("điểm khai thác bị chặn: %s", n.ID)
		}
		// An existing farm can have built here before this catalog shipped.
		// Keep that player's position, crop or prop and defer the new node.
		s.ResourceNodeDeltas = append(s.ResourceNodeDeltas, ResourceNodeState{ID: n.ID, RespawnDay: max(1, careDay(s.Minutes))})
	}
	if loading && len(s.ResourceNodeDeltas) != 0 {
		s.ResourceNodeDeltas = s.surfaceRuntime().Snapshot()
	}
	return nil
}

func surfaceSpecs() []ResourceNodeSpec {
	specs := make([]ResourceNodeSpec, 0, len(surfaceCatalog.order))
	for _, id := range surfaceCatalog.order {
		specs = append(specs, surfaceCatalog.spec[id])
	}
	return specs
}

func (s *State) respawnSurfaceResources() {
	if !s.surfaceNodesEnabled {
		return
	}
	day := careDay(s.Minutes)
	for _, d := range s.ResourceNodeDeltas {
		if d.Remaining == 0 && d.RespawnDay <= day {
			n := s.surfaceRuntime()
			if len(n.Respawn(day, s.surfaceOccupied)) > 0 {
				s.ResourceNodeDeltas = n.Snapshot()
				s.structureEpoch++
			}
			return
		}
	}
}

func (s *State) settleRiverDawn() {
	s.settleFarm()
	s.respawnSurfaceResources()
}

const surfaceReach = 32

func (s *State) canReachSurface(n SurfaceResource) bool {
	target := n.Anchor.Center()
	distance := math.Sqrt(world.Dist2(s.Player, target))
	if s.InTown() || !(distance <= surfaceReach) {
		return false
	}
	// Validate the actual line of contact, not a wide rectangular sweep
	// across a diagonal. The targeted deposit is excluded, not other props.
	// Sample at native pixel resolution so narrow solid fence posts block it.
	for steps, i := max(1, int(math.Ceil(distance))), 0; i <= steps; i++ {
		v := s.Player.Add(target.Sub(s.Player).Scale(float64(i) / float64(steps)))
		a := PlayerContactPoints(v)
		if !s.freeBoundsExceptSurface(a[0].X, a[2].X, a[0].Y, a[2].Y, currentGround, n.ID) {
			return false
		}
	}
	return true
}

func (s *State) SurfaceTarget(n SurfaceResource) Status {
	if !s.canReachSurface(n) {
		return Invalid
	}
	if n.Remaining == 1 && !s.CanCarry(n.Item, n.Quantity) {
		return BagFull
	}
	return Ready
}

// StrikeSurface commits an explicitly named, still-current target. One call
// corresponds to one committed input edge at animation impact. No event is
// exposed before inventory and the persisted node delta are both updated.
func (s *State) StrikeSurface(want SurfaceResource) (ResourceHit, EconomyEvent) {
	n, ok := s.SurfaceResourceAt(want.Anchor)
	if !ok || n != want || !s.canReachSurface(n) {
		return ResourceHitInvalid, EconomyEvent{}
	}
	var event EconomyEvent
	nodes := s.surfaceRuntime()
	hit := nodes.Strike(n.ID, Clear, careDay(s.Minutes), func(reward ResourceNodeReward) bool {
		item, ok := surfaceMaterial(reward.MaterialKey)
		if !ok {
			return false
		}
		ticket, err := s.PreviewEconomyTransaction(EconomyTransaction{
			Outputs:   []ItemAmount{{Item: item, Quantity: reward.Quantity}},
			EventKind: EventItemObtained, SourceID: n.ID,
		})
		if err != nil {
			return false
		}
		event, err = s.CommitEconomyTransaction(ticket)
		return err == nil
	})
	if hit == ResourceHitDamaged || hit == ResourceHitDepleted {
		s.ResourceNodeDeltas = nodes.Snapshot()
	}
	if hit == ResourceHitDepleted {
		s.structureEpoch++
	}
	return hit, event
}
