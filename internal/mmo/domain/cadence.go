package domain

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

const ToolSwingDuration = 400 * time.Millisecond
const ToolChargeStep = 400 * time.Millisecond

// ToolIntent is the immutable, canonical client intent. The fingerprint
// excludes server-derived time, position, charge, tool upgrades and yield.
type ToolIntent struct {
	id, kind string
	rev      int64
	target   r.Cell
	crop     r.Crop
	hash     [32]byte
}

func PrepareToolIntent(req protocol.ToolActionRequest) (ToolIntent, error) {
	p, hash, err := protocol.DecodeToolIntentHash(req)
	if err != nil || !r.At(p.Row, p.Col).Valid() || string(req.Type) == "sow" && !r.Crop(p.CropID).Valid() {
		return ToolIntent{}, ErrInvalidAction
	}
	return ToolIntent{req.RequestID, string(req.Type), req.ExpectedRevision, r.At(p.Row, p.Col), r.Crop(p.CropID), hash}, nil
}
func (i ToolIntent) ID() string      { return i.id }
func (i ToolIntent) Revision() int64 { return i.rev }
func (i ToolIntent) Hash() [32]byte  { return i.hash }
func (i ToolIntent) Kind() string    { return i.kind }
func (i ToolIntent) ImpactDelay() time.Duration {
	ticks := 4
	switch i.kind {
	case "water", "harvest":
		ticks = 8
	case "sow":
		ticks = 16
	}
	// Round up the native 60Hz boundary; never schedule early.
	return (time.Duration(ticks)*time.Second + 59) / 60
}
func (i ToolIntent) Recovery() time.Duration { return ToolSwingDuration - i.ImpactDelay() }

// ToolLock captures a server-selected pose and target witness at arm. Its
// fields cannot be provided by the transport. A gate in storage binds the
// lock to the exact base revision before applying.
type ToolLock struct {
	intent     ToolIntent
	pose       world.Vec
	dir        r.Cell
	waterLevel int
	upgrades   r.ToolProgress
	plot       r.Plot
	hasPlot    bool
	objectHash [32]byte
	hasObject  bool
	surface    r.SurfaceResource
	hoeReady   []r.Cell
}

func (l ToolLock) Pose() world.Vec { return l.pose }
func (l ToolLock) Charge(held time.Duration) int {
	if l.intent.kind != "water" || held <= 0 {
		return 0
	}
	return min(l.waterLevel, int(held/ToolChargeStep))
}
func directionTo(p, q world.Vec) r.Cell {
	dx, dy := q.X-p.X, q.Y-p.Y
	if math.Abs(dx) > math.Abs(dy) {
		if dx < 0 {
			return r.At(0, -1)
		}
		return r.At(0, 1)
	}
	if dy < 0 {
		return r.At(-1, 0)
	}
	return r.At(1, 0)
}
func objectWitness(s *r.State, at r.Cell) ([32]byte, bool, error) {
	idx := s.Index(at)
	if idx < 0 {
		return [32]byte{}, false, nil
	}
	b, err := json.Marshal(s.Objects[idx])
	if err != nil {
		return [32]byte{}, false, err
	}
	return sha256.Sum256(b), true, nil
}
func statusError(st r.Status) error {
	if st == r.BagFull {
		return ErrBagFull
	}
	return ErrInvalidAction
}
func readySingle(s *r.State, t r.Tool, q, dir r.Cell) error {
	ts := s.Targets(t, q, dir, 0)
	if len(ts) != 1 || ts[0].Cell != q {
		return ErrInvalidAction
	}
	if ts[0].Status != r.Ready {
		return statusError(ts[0].Status)
	}
	return nil
}
func toolReach(s *r.State, pose world.Vec, i ToolIntent) bool {
	if i.id == "" || s == nil || s.InTown() || s.InInterior() || !s.FarmSweepClear(pose, pose) {
		return false
	}
	limit := 64.0
	if i.kind == "strike_surface" {
		limit = 32
	}
	return world.Dist2(pose, i.target.Center()) <= limit*limit
}

// LockTool reads the actor's validated geometry without changing the
// original State. For water the player can arm on an anchor whose charged
// footprint contains ready tiles; the actual charge is selected on release.
func LockTool(view *r.State, pose world.Vec, i ToolIntent) (ToolLock, error) {
	if !toolReach(view, pose, i) {
		return ToolLock{}, ErrInvalidAction
	}
	q := i.target
	// Only read gameplay projections. Override the value copy's pose/crop;
	// do not invoke Use or movement side effects during arming.
	v := *view
	v.Player = pose
	l := ToolLock{intent: i, pose: pose, dir: directionTo(pose, q.Center()), waterLevel: v.Level, upgrades: v.ToolUpgrades}
	l.plot, l.hasPlot = v.Fields[q.ID()]
	var err error
	switch i.kind {
	case "sow":
		v.SelectedCrop = i.crop
		err = readySingle(&v, r.Sow, q, l.dir)
	case "harvest":
		err = readySingle(&v, r.Reap, q, l.dir)
	case "water":
		anyReady := false
		for _, t := range v.Targets(r.Pour, q, l.dir, v.Level) {
			if t.Status == r.Ready {
				anyReady = true
				break
			}
		}
		// A smaller pattern is a subset of the largest native pattern.
		if !anyReady {
			err = ErrInvalidAction
		}
	case "hoe":
		for _, t := range v.EquippedHoeTargets(q, l.dir) {
			if t.Status == r.Ready {
				l.hoeReady = append(l.hoeReady, t.Cell)
			}
		}
		if len(l.hoeReady) == 0 {
			err = ErrInvalidAction
		}
	case "clear":
		if _, ok := v.SurfaceResourceAt(q); ok {
			return ToolLock{}, ErrInvalidAction
		}
		idx := v.Index(q)
		if idx >= 0 && !v.Objects[idx].Kind.Natural() && !v.Objects[idx].IsTree() {
			return ToolLock{}, ErrInvalidAction
		}
		l.objectHash, l.hasObject, err = objectWitness(&v, q)
		if err == nil {
			err = readySingle(&v, r.Clear, q, l.dir)
		}
	case "strike_surface":
		n, ok := v.SurfaceResourceAt(q)
		if !ok {
			return ToolLock{}, ErrInvalidAction
		}
		if st := v.SurfaceTarget(n); st != r.Ready {
			return ToolLock{}, statusError(st)
		}
		l.surface = n
	default:
		err = ErrInvalidAction
	}
	if err != nil {
		return ToolLock{}, err
	}
	return l, nil
}

// ExecuteToolImpact is invoked only in a new durable action transaction,
// after the service verifies session, scheduled monotonic deadline and CAS.
// It revalidates River world/target/owned tool and writes exactly one swing.
func ExecuteToolImpact(ctx context.Context, f Farm, observed time.Time, l ToolLock, held time.Duration) (Farm, Result, error) {
	f, result, _, err := ExecuteToolImpactWithRouteWitness(ctx, f, observed, l, held, nil)
	return f, result, err
}

// ExecuteToolImpactWithRouteWitness returns a route-only hint after the exact
// candidate has passed validation and serialization. The caller may use it only
// for a fresh decode of a known committed snapshot; no mutable State is shared.
func ExecuteToolImpactWithRouteWitness(ctx context.Context, f Farm, observed time.Time, l ToolLock, held time.Duration, w *r.RouteValidationWitness) (Farm, Result, *r.RouteValidationWitness, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, Result{}, nil, err
	}
	s, err := DecodeWithRouteWitness(f, w)
	if err != nil {
		return Farm{}, Result{}, nil, err
	}
	if !toolReach(s, l.pose, l.intent) || !s.CommitFarmPose(l.pose) {
		return Farm{}, Result{}, nil, ErrInvalidAction
	}
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return Farm{}, Result{}, nil, err
	}
	if plan.ClockBackwards {
		return Farm{}, Result{}, nil, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return Farm{}, Result{}, nil, ErrCatchupRequired
	}
	if plan.After != plan.Before {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return Farm{}, Result{}, nil, err
		}
	}
	if s.Player != l.pose || !toolReach(s, l.pose, l.intent) || s.Level != l.waterLevel || s.ToolUpgrades != l.upgrades {
		return Farm{}, Result{}, nil, ErrInvalidAction
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	result, err := applyToolImpact(s, l, l.Charge(held))
	if err != nil {
		return Farm{}, Result{}, nil, err
	}
	next, err := encode(ctx, s)
	if err != nil {
		return Farm{}, Result{}, nil, err
	}
	return next, result, s.RouteWitness(), nil
}
func applyToolImpact(s *r.State, l ToolLock, charge int) (Result, error) {
	q, dir := l.intent.target, l.dir
	field, has := s.Fields[q.ID()]
	switch l.intent.kind {
	case "sow":
		if has != l.hasPlot || field.Planted != l.plot.Planted || field.Bare != l.plot.Bare {
			return Result{}, ErrInvalidAction
		}
		s.SelectedCrop = l.intent.crop
		if err := readySingle(s, r.Sow, q, dir); err != nil {
			return Result{}, err
		}
		if s.Use(r.Sow, q, dir, 0) != 1 {
			return Result{}, ErrInvalidAction
		}
		return Result{Affected: 1}, nil
	case "harvest":
		if !has || !field.Planted || field.Crop != l.plot.Crop {
			return Result{}, ErrInvalidAction
		}
		if err := readySingle(s, r.Reap, q, dir); err != nil {
			return Result{}, err
		}
		item := r.ProduceItem(field.Crop)
		before := s.BagQty(item)
		if s.Use(r.Reap, q, dir, 0) != 1 {
			return Result{}, ErrInvalidAction
		}
		id, delta := int(item), s.BagQty(item)-before
		if delta <= 0 || delta != s.ItemYield(item) {
			return Result{}, ErrInvalidAction
		}
		return Result{Affected: 1, ItemID: &id, Quantity: delta}, nil
	case "water":
		before := s.Can
		n := s.Use(r.Pour, q, dir, charge)
		if n <= 0 || before-s.Can != n {
			return Result{}, ErrInvalidAction
		}
		return Result{Affected: n}, nil
	case "hoe":
		ready := map[r.Cell]bool{}
		for _, p := range l.hoeReady {
			ready[p] = true
		}
		n := 0
		for _, t := range s.EquippedHoeTargets(q, dir) {
			if ready[t.Cell] && t.Status == r.Ready {
				n += s.Use(r.Hoe, t.Cell, dir, 0)
			}
		}
		if n <= 0 {
			return Result{}, ErrInvalidAction
		}
		return Result{Affected: n}, nil
	case "clear":
		if _, ok := s.SurfaceResourceAt(q); ok {
			return Result{}, ErrInvalidAction
		}
		witness, ok, err := objectWitness(s, q)
		if err != nil || ok != l.hasObject || witness != l.objectHash || has != l.hasPlot || field.Planted != l.plot.Planted || field.Crop != l.plot.Crop {
			return Result{}, ErrInvalidAction
		}
		idx := s.Index(q)
		var obj r.Object
		if idx >= 0 {
			obj = s.Objects[idx]
			if !obj.Kind.Natural() && !obj.IsTree() {
				return Result{}, ErrInvalidAction
			}
			if obj.Kind.Natural() && !obj.IsTree() && s.Wood > math.MaxInt32-2 {
				return Result{}, ErrInvalidAction
			}
		}
		if err = readySingle(s, r.Clear, q, dir); err != nil {
			return Result{}, err
		}
		bag, objects, drops, wood := s.BagQty(r.RationItem), len(s.Objects), len(s.WoodDrops), s.Wood
		if s.Use(r.Clear, q, dir, 0) != 1 {
			return Result{}, ErrInvalidAction
		}
		nextField, still := s.Fields[q.ID()]
		changed := has != still || has && field != nextField || len(s.Objects) != objects || len(s.WoodDrops) != drops || s.Wood != wood
		if idx >= 0 && obj.IsTree() && idx < len(s.Objects) && s.Objects[idx].ChopDamage != obj.ChopDamage {
			changed = true
		}
		if !changed {
			return Result{}, ErrInvalidAction
		}
		result := Result{Affected: 1}
		if delta := s.BagQty(r.RationItem) - bag; delta > 0 {
			id := int(r.RationItem)
			result.ItemID = &id
			result.Quantity = delta
		}
		return result, nil
	case "strike_surface":
		n, ok := s.SurfaceResourceAt(q)
		if !ok || n != l.surface {
			return Result{}, ErrInvalidAction
		}
		if st := s.SurfaceTarget(n); st != r.Ready {
			return Result{}, statusError(st)
		}
		before := s.BagQty(n.Item)
		hit, _ := s.StrikeSurface(n)
		switch hit {
		case r.ResourceHitDamaged:
			return Result{Affected: 1}, nil
		case r.ResourceHitDepleted:
			id, qty := int(n.Item), s.BagQty(n.Item)-before
			if qty <= 0 || qty != n.Quantity {
				return Result{}, ErrInvalidAction
			}
			return Result{Affected: 1, ItemID: &id, Quantity: qty}, nil
		case r.ResourceHitRewardBlocked:
			if !s.CanCarry(n.Item, n.Quantity) {
				return Result{}, ErrBagFull
			}
		}
		return Result{}, ErrInvalidAction
	}
	return Result{}, ErrInvalidAction
}
