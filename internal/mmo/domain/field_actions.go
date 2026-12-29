package domain

import (
	"math"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// fieldAim mirrors M1's cardinal choice and reach without accepting an
// authoritative facing or position from a client. There is no persisted
// facing in River V12; derive orientation from the actual player-to-aim delta.
func fieldAim(s *r.State, p protocol.TilePayload, radius float64) (r.Cell, r.Cell, bool) {
	q := r.At(p.Row, p.Col)
	if s == nil || s.InTown() || s.InInterior() || !q.Valid() {
		return q, r.Cell{}, false
	}
	v := q.Center()
	dx, dy := v.X-s.Player.X, v.Y-s.Player.Y
	if math.IsNaN(dx) || math.IsNaN(dy) || math.IsInf(dx, 0) || math.IsInf(dy, 0) || dx*dx+dy*dy > radius*radius {
		return q, r.Cell{}, false
	}
	dir := r.At(1, 0)
	if math.Abs(dx) > math.Abs(dy) {
		if dx < 0 {
			dir = r.At(0, -1)
		} else {
			dir = r.At(0, 1)
		}
	} else if dy < 0 {
		dir = r.At(-1, 0)
	}
	return q, dir, true
}

func applyHoe(s *r.State, p protocol.TilePayload) (Result, error) {
	q, dir, ok := fieldAim(s, p, 64)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	targets := s.EquippedHoeTargets(q, dir)
	n := 0
	for _, t := range targets {
		if t.Status != r.Ready {
			continue
		}
		// Use only the initially eligible footprint, as the offline release
		// locks the upgrade swing's ready cells. Revalidate each on impact.
		n += s.Use(r.Hoe, t.Cell, dir, 0)
	}
	if n == 0 {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: n}, nil
}

func applyClear(s *r.State, p protocol.TilePayload) (Result, error) {
	q, dir, ok := fieldAim(s, p, 64)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	if _, ok := s.SurfaceResourceAt(q); ok {
		return Result{}, ErrInvalidAction
	} // explicit strike_surface
	field, hasField := s.Fields[q.ID()]
	i := s.Index(q)
	var obj r.Object
	if i >= 0 {
		obj = s.Objects[i]
		if !obj.Kind.Natural() && !obj.IsTree() {
			return Result{}, ErrInvalidAction
		}
	}
	if !hasField && i < 0 {
		return Result{}, ErrInvalidAction
	}
	// Remove internally grants two wood for natural non-trees; guard the
	// portable wallet before calling the shared clear path, even for weeds.
	if i >= 0 && obj.Kind.Natural() && !obj.IsTree() && s.Wood > math.MaxInt32-2 {
		return Result{}, ErrInvalidAction
	}
	targets := s.Targets(r.Clear, q, dir, 0)
	if len(targets) != 1 || targets[0].Cell != q {
		return Result{}, ErrInvalidAction
	}
	if targets[0].Status == r.BagFull {
		return Result{}, ErrBagFull
	}
	if targets[0].Status != r.Ready {
		return Result{}, ErrInvalidAction
	}
	bag := s.BagQty(r.RationItem)
	objects := len(s.Objects)
	drops := len(s.WoodDrops)
	wood := s.Wood
	if s.Use(r.Clear, q, dir, 0) != 1 {
		return Result{}, ErrInvalidAction
	}
	// Verify the actual domain result without relying on translated copy.
	nextField, stillField := s.Fields[q.ID()]
	changed := hasField != stillField || hasField && field != nextField || len(s.Objects) != objects || len(s.WoodDrops) != drops || s.Wood != wood
	if i >= 0 && obj.IsTree() && i < len(s.Objects) && s.Objects[i].ChopDamage != obj.ChopDamage {
		changed = true
	}
	if !changed {
		return Result{}, ErrInvalidAction
	}
	res := Result{Affected: 1}
	if delta := s.BagQty(r.RationItem) - bag; delta > 0 {
		id := int(r.RationItem)
		res.ItemID = &id
		res.Quantity = delta
	}
	return res, nil
}

func applyRefill(s *r.State, p protocol.TilePayload) (Result, error) {
	q, _, ok := fieldAim(s, p, 76)
	if !ok || s.Can >= s.Capacity() {
		return Result{}, ErrInvalidAction
	}
	valid := s.CanRefillAt(q)
	if !valid {
		// Unlike generic Nearby/Interact, this can never fall back to a
		// different building, transfer materials, sleep, or initiate a batch.
		for _, o := range s.Objects {
			if o.Kind == r.Well && o.Door() == q && world.Dist2(s.Player, q.Center()) <= 25*25 && s.Fits(q.Center()) {
				valid = true
				break
			}
		}
	}
	if !valid {
		return Result{}, ErrInvalidAction
	}
	delta := s.Capacity() - s.Can
	s.Can = s.Capacity()
	return Result{Affected: 1, Quantity: delta}, nil
}

func applyWaterPattern(s *r.State, p protocol.WaterPatternPayload) (Result, error) {
	q, dir, ok := fieldAim(s, protocol.TilePayload{Row: p.Row, Col: p.Col}, 64)
	if !ok || p.Charge < 1 || p.Charge > 4 || int(p.Charge) > s.Level {
		return Result{}, ErrInvalidAction
	}
	// The owned charge fixes the footprint; the domain chooses nearest
	// eligible cells first and consumes one tank unit per actual wet tile.
	targets := s.Targets(r.Pour, q, dir, int(p.Charge))
	ready := 0
	for _, t := range targets {
		if t.Status == r.Ready {
			ready++
		}
	}
	if ready == 0 {
		return Result{}, ErrInvalidAction
	}
	n := s.Use(r.Pour, q, dir, int(p.Charge))
	// The domain Use applies only Ready targets; partial dry-can success is
	// intentionally accepted, with Affected equal to consumed tank units.
	if n == 0 {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: n}, nil
}

func applyStrikeSurface(s *r.State, p protocol.TilePayload) (Result, error) {
	q, _, ok := fieldAim(s, p, 32)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	n, ok := s.SurfaceResourceAt(q)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	status := s.SurfaceTarget(n)
	if status == r.BagFull {
		return Result{}, ErrBagFull
	}
	if status != r.Ready {
		return Result{}, ErrInvalidAction
	}
	before := s.BagQty(n.Item)
	hit, _ := s.StrikeSurface(n)
	switch hit {
	case r.ResourceHitDamaged:
		return Result{Affected: 1}, nil
	case r.ResourceHitDepleted:
		id := int(n.Item)
		return Result{Affected: 1, ItemID: &id, Quantity: s.BagQty(n.Item) - before}, nil
	case r.ResourceHitRewardBlocked:
		if !s.CanCarry(n.Item, n.Quantity) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	default:
		return Result{}, ErrInvalidAction
	}
}
