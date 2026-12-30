package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// StateOutcome describes a validated in-memory gameplay mutation together with
// its directly recorded tile/object dirty set and whether non-scalar core JSON
// metadata changed.
type StateOutcome struct {
	State           *r.State
	Dirty           r.StateDirtySet
	HasDirty        bool
	WriteCore       bool
	LastSimulatedAt time.Time
}

func validateStateCandidate(ctx context.Context, s *r.State) (time.Time, error) {
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	if s == nil || s.Version != SchemaVersion || s.Realtime == nil || !s.UnitEconomyActive() {
		return time.Time{}, ErrSnapshot
	}
	if err := s.Validate(); err != nil {
		return time.Time{}, fmt.Errorf("%w: %v", ErrSnapshot, err)
	}
	return time.Unix(s.Realtime.AppliedUnix, 0).UTC(), nil
}

// CheckpointPoseState updates only the authoritative farm pose (plus any due
// surface resource respawn) on a cloned State without marshaling Fields/Objects.
func CheckpointPoseState(ctx context.Context, base *r.State, pose world.Vec) (StateOutcome, error) {
	if err := ctx.Err(); err != nil {
		return StateOutcome{}, err
	}
	if base == nil {
		return StateOutcome{}, ErrSnapshot
	}
	s, err := base.CloneForTransaction()
	if err != nil {
		return StateOutcome{}, ErrSnapshot
	}
	s.BeginDirtyTracking()
	beforeNodes := len(s.ResourceNodeDeltas)
	beforeStructure := s.Scalars()
	_ = beforeStructure
	if !s.CommitFarmPose(pose) {
		return StateOutcome{}, ErrInvalidAction
	}
	lastSim, err := validateStateCandidate(ctx, s)
	if err != nil {
		return StateOutcome{}, err
	}
	dirty, ok := s.DrainDirty()
	// CommitFarmPose touches only s.Player (stored as scalar player_x/player_y)
	// unless respawnSurfaceResources modified ResourceNodeDeltas in core JSON.
	writeCore := len(s.ResourceNodeDeltas) != beforeNodes || !sameResourceNodes(base.ResourceNodeDeltas, s.ResourceNodeDeltas)
	return StateOutcome{
		State:           s,
		Dirty:           dirty,
		HasDirty:        ok,
		WriteCore:       writeCore,
		LastSimulatedAt: lastSim,
	}, nil
}

func sameResourceNodes(a, b []r.ResourceNodeState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SyncState advances up to MaxSyncMinutes on a cloned State and returns the
// directly recorded dirty tile/object mutations.
func SyncState(ctx context.Context, base *r.State, observed time.Time, pose *world.Vec) (StateOutcome, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return StateOutcome{}, 0, false, err
	}
	if base == nil || base.Realtime == nil {
		return StateOutcome{}, 0, false, ErrSnapshot
	}
	plan, err := base.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return StateOutcome{}, 0, false, err
	}
	if plan.ClockBackwards {
		return StateOutcome{}, 0, false, ErrClockBackwards
	}
	if plan.After == plan.Before && pose == nil {
		return StateOutcome{
			State:           base,
			LastSimulatedAt: time.Unix(base.Realtime.AppliedUnix, 0).UTC(),
		}, 0, false, nil
	}
	s, err := base.CloneForTransaction()
	if err != nil {
		return StateOutcome{}, 0, false, ErrSnapshot
	}
	s.BeginDirtyTracking()
	beforeNodes := len(s.ResourceNodeDeltas)
	if pose != nil && !s.CommitFarmPose(*pose) {
		return StateOutcome{}, 0, false, ErrInvalidAction
	}
	writeCore := len(s.ResourceNodeDeltas) != beforeNodes || !sameResourceNodes(base.ResourceNodeDeltas, s.ResourceNodeDeltas)
	if plan.After != plan.Before {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return StateOutcome{}, 0, false, err
		}
		writeCore = true
	}
	lastSim, err := validateStateCandidate(ctx, s)
	if err != nil {
		return StateOutcome{}, 0, false, err
	}
	dirty, ok := s.DrainDirty()
	return StateOutcome{
		State:           s,
		Dirty:           dirty,
		HasDirty:        ok,
		WriteCore:       writeCore,
		LastSimulatedAt: lastSim,
	}, plan.RemainingMinutes, true, nil
}

// ExecuteToolImpactState runs one authoritative cadence tool impact directly on
// a cloned State without full-snapshot JSON decode/encode.
func ExecuteToolImpactState(ctx context.Context, base *r.State, observed time.Time, l ToolLock, held time.Duration) (StateOutcome, Result, error) {
	if err := ctx.Err(); err != nil {
		return StateOutcome{}, Result{}, err
	}
	if base == nil || base.Realtime == nil {
		return StateOutcome{}, Result{}, ErrSnapshot
	}
	s, err := base.CloneForTransaction()
	if err != nil {
		return StateOutcome{}, Result{}, ErrSnapshot
	}
	s.BeginDirtyTracking()
	if !toolReach(s, l.pose, l.intent) || !s.CommitFarmPose(l.pose) {
		return StateOutcome{}, Result{}, ErrInvalidAction
	}
	respawned := !sameResourceNodes(base.ResourceNodeDeltas, s.ResourceNodeDeltas)
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	if plan.ClockBackwards {
		return StateOutcome{}, Result{}, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return StateOutcome{}, Result{}, ErrCatchupRequired
	}
	caughtUp := plan.After != plan.Before
	if caughtUp {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return StateOutcome{}, Result{}, err
		}
	}
	if s.Player != l.pose || !toolReach(s, l.pose, l.intent) || s.Level != l.waterLevel || s.ToolUpgrades != l.upgrades {
		return StateOutcome{}, Result{}, ErrInvalidAction
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	result, err := applyToolImpact(s, l, l.Charge(held))
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	lastSim, err := validateStateCandidate(ctx, s)
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	dirty, ok := s.DrainDirty()
	// Hoe and Water touch only farm_tiles and farms.can_water scalar when no
	// realtime minute or surface node respawned, avoiding even the 12 KB core write.
	writeCore := caughtUp || respawned || (l.intent.kind != "hoe" && l.intent.kind != "water")
	return StateOutcome{
		State:           s,
		Dirty:           dirty,
		HasDirty:        ok,
		WriteCore:       writeCore,
		LastSimulatedAt: lastSim,
	}, result, nil
}

func executePreparedOnState(ctx context.Context, base *r.State, observed time.Time, prepared compiledCommand, farm *world.Vec, town *TownCommandPose, indoor *IndoorCommandPose) (StateOutcome, Result, error) {
	if err := ctx.Err(); err != nil {
		return StateOutcome{}, Result{}, err
	}
	if base == nil || base.Realtime == nil {
		return StateOutcome{}, Result{}, ErrSnapshot
	}
	s, err := base.CloneForTransaction()
	if err != nil {
		return StateOutcome{}, Result{}, ErrSnapshot
	}
	s.BeginDirtyTracking()
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	if plan.ClockBackwards {
		return StateOutcome{}, Result{}, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return StateOutcome{}, Result{}, ErrCatchupRequired
	}
	if (farm != nil && (town != nil || indoor != nil)) || (town != nil && indoor != nil) {
		return StateOutcome{}, Result{}, ErrInvalidAction
	}
	if farm != nil && !s.CommitFarmPose(*farm) {
		return StateOutcome{}, Result{}, ErrInvalidAction
	}
	if plan.After != plan.Before {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return StateOutcome{}, Result{}, err
		}
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	var restore func() error
	if town != nil {
		restore, err = projectTown(s, *town)
	} else if indoor != nil {
		restore, err = projectIndoor(s, *indoor)
	}
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	result, err := prepared.apply(s)
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	if restore != nil {
		if err = restore(); err != nil {
			return StateOutcome{}, Result{}, err
		}
	}
	lastSim, err := validateStateCandidate(ctx, s)
	if err != nil {
		return StateOutcome{}, Result{}, err
	}
	dirty, ok := s.DrainDirty()
	return StateOutcome{
		State:           s,
		Dirty:           dirty,
		HasDirty:        ok,
		WriteCore:       true,
		LastSimulatedAt: lastSim,
	}, result, nil
}

// MutateState applies a prepared command directly on a validated State.
func (p PreparedCommand) MutateState(base *r.State) (StateOutcome, []byte, error) {
	if p.mutateState == nil {
		return StateOutcome{}, nil, ErrInvalidAction
	}
	return p.mutateState(base, nil, nil, nil)
}

// MutateStateAt applies a farm/journal command with an authoritative farm pose.
func (p PreparedCommand) MutateStateAt(base *r.State, pose world.Vec) (StateOutcome, []byte, error) {
	if p.mutateState == nil || p.location != LocationFarm && p.location != LocationJournal {
		return StateOutcome{}, nil, ErrInvalidAction
	}
	return p.mutateState(base, &pose, nil, nil)
}

// MutateTownStateAt applies a town/journal command with a town lease projection.
func (p PreparedCommand) MutateTownStateAt(base *r.State, pose TownCommandPose) (StateOutcome, []byte, error) {
	if p.mutateState == nil || p.location != LocationTown && p.location != LocationJournal {
		return StateOutcome{}, nil, ErrInvalidAction
	}
	return p.mutateState(base, nil, &pose, nil)
}

// MutateInteriorStateAt applies an interior furniture command with an indoor pose.
func (p PreparedCommand) MutateInteriorStateAt(base *r.State, pose IndoorCommandPose) (StateOutcome, []byte, error) {
	if p.mutateState == nil || p.location != LocationInterior {
		return StateOutcome{}, nil, ErrInvalidAction
	}
	return p.mutateState(base, nil, nil, &pose)
}

func bindPreparedStateMutator(ctx context.Context, observed time.Time, cmd Command, prepared compiledCommand) func(*r.State, *world.Vec, *TownCommandPose, *IndoorCommandPose) (StateOutcome, []byte, error) {
	return func(base *r.State, farm *world.Vec, town *TownCommandPose, indoor *IndoorCommandPose) (StateOutcome, []byte, error) {
		if protocol.CommandType(cmd.Type) == protocol.CommandCollectionObserve && town == nil {
			return StateOutcome{}, nil, ErrInvalidAction
		}
		out, result, err := executePreparedOnState(ctx, base, observed, prepared, farm, town, indoor)
		if err != nil {
			return StateOutcome{}, nil, err
		}
		response, err := json.Marshal(result)
		if err != nil {
			return StateOutcome{}, nil, err
		}
		return out, response, nil
	}
}
