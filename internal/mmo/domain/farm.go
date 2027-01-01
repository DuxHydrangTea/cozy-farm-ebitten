// Package domain is the server-side adapter for River's existing gameplay.
// It owns no storage, HTTP, renderer, credentials or client-side clock.
package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	SchemaVersion    = r.UnitEconomySaveVersion
	MaxSnapshotBytes = 16 << 20
	// A single transaction may settle at most 12 hours. A larger backlog
	// is checkpointed by the server in bounded Sync steps before gameplay.
	MaxSyncMinutes  = 720
	MaxPayloadBytes = protocol.MaxCommandPayloadBytes
)

var (
	ErrSnapshot        = errors.New("invalid farm snapshot")
	ErrInvalidAction   = errors.New("invalid farm action")
	ErrBagFull         = errors.New("bag full")
	ErrCatchupRequired = errors.New("farm catch-up required")
	ErrClockBackwards  = errors.New("server clock behind settled cursor")
)

// Farm is a detached snapshot DTO. Identity/revision/receipt are stored
// exclusively by the repository; this is its gameplay portion.
type Farm struct {
	SchemaVersion   int
	LastSimulatedAt time.Time
	Data            []byte
}

type Command struct {
	Type    string
	Payload json.RawMessage
}
type Result struct {
	Affected  int                      `json:"affected"`
	ItemID    *int                     `json:"item_id,omitempty"`
	Quantity  int                      `json:"quantity,omitempty"`
	Building  *BuildingResult          `json:"building,omitempty"`
	Tree      *TreeResult              `json:"tree,omitempty"`
	Inventory *InventoryResult         `json:"inventory,omitempty"`
	Livestock *LivestockResult         `json:"livestock,omitempty"`
	Pen       *PenMutationResult       `json:"pen,omitempty"`
	Hive      *HiveMutationResult      `json:"hive,omitempty"`
	Commerce  *TownCommerceResult      `json:"commerce,omitempty"`
	Social    *SocialResult            `json:"social,omitempty"`
	Forge     *ForgeMutationResult     `json:"forge,omitempty"`
	Furniture *FurnitureMutationResult `json:"furniture,omitempty"`
	Kitchen   *KitchenMutationResult   `json:"kitchen,omitempty"`
	Service   *ServiceResult           `json:"service,omitempty"`
}
type SyncResult struct {
	Farm             Farm
	RemainingMinutes int
	Changed          bool
}

func NewFarm(ctx context.Context, observed time.Time) (Farm, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, err
	}
	s := r.New()
	a, err := s.StageRealtimeMigration(observed.UTC(), realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		return Farm{}, err
	}
	b, err := a.StageLivestockMigration()
	if err != nil {
		return Farm{}, err
	}
	c, err := b.StageUnitEconomyMigration()
	if err != nil {
		return Farm{}, err
	}
	return encode(ctx, c)
}

// Decode is only for a trusted repository read. The player must never be able
// to replace this snapshot. Validate both persisted schema and UTC cursor.
func Decode(f Farm) (*r.State, error) { return decode(f, nil, false) }

// DecodeWithRouteWitness accepts only an opaque River validation hint.
// Full schema, cursor, JSON, gameplay and load normalization checks remain.
func DecodeWithRouteWitness(f Farm, w *r.RouteValidationWitness) (*r.State, error) {
	return decode(f, w, true)
}

func decode(f Farm, w *r.RouteValidationWitness, memo bool) (*r.State, error) {
	if f.SchemaVersion != SchemaVersion || len(f.Data) == 0 || len(f.Data) > MaxSnapshotBytes || f.LastSimulatedAt.IsZero() {
		return nil, ErrSnapshot
	}
	var s r.State
	if err := json.Unmarshal(f.Data, &s); err != nil {
		return nil, fmt.Errorf("%w: JSON", ErrSnapshot)
	}
	if !validSnapshotXP(f.Data) {
		return nil, fmt.Errorf("%w: total_xp", ErrSnapshot)
	}
	if s.Version != SchemaVersion || !s.UnitEconomyActive() || s.Realtime == nil ||
		!f.LastSimulatedAt.Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		return nil, fmt.Errorf("%w: version/cursor", ErrSnapshot)
	}
	var err error
	if memo {
		err = s.ValidateLoadedWithRouteWitness(w)
	} else {
		err = s.ValidateLoaded()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSnapshot, err)
	}
	return &s, nil
}

func encode(ctx context.Context, s *r.State) (Farm, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, err
	}
	if s == nil || s.Version != SchemaVersion || s.Realtime == nil || !s.UnitEconomyActive() {
		return Farm{}, ErrSnapshot
	}
	if err := s.Validate(); err != nil {
		return Farm{}, fmt.Errorf("%w: %v", ErrSnapshot, err)
	}
	data, err := json.Marshal(s)
	if err != nil || len(data) > MaxSnapshotBytes {
		return Farm{}, ErrSnapshot
	}
	return Farm{SchemaVersion: s.Version, LastSimulatedAt: time.Unix(s.Realtime.AppliedUnix, 0).UTC(), Data: data}, nil
}

// Sync plans and validates a single bounded step. It must be persisted with
// its economic effects under repository revision/CAS. On retry use the
// previous committed snapshot, not the candidate. observed is a server-owned
// UTC observation captured once per transaction, never a payload field.
func Sync(ctx context.Context, f Farm, observed time.Time) (SyncResult, error) {
	return syncAt(ctx, f, observed, nil)
}

// SyncAt attaches the already-swept farm pose before realtime settlement.
func SyncAt(ctx context.Context, f Farm, observed time.Time, pose world.Vec) (SyncResult, error) {
	return syncAt(ctx, f, observed, &pose)
}
func syncAt(ctx context.Context, f Farm, observed time.Time, pose *world.Vec) (SyncResult, error) {
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	s, err := Decode(f)
	if err != nil {
		return SyncResult{}, err
	}
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return SyncResult{}, err
	}
	if plan.ClockBackwards {
		return SyncResult{}, ErrClockBackwards
	}
	if plan.After == plan.Before && pose == nil {
		// Defensive copy: caller cannot mutate the repository's input buffer.
		f.Data = bytes.Clone(f.Data)
		return SyncResult{Farm: f}, nil
	}
	if pose != nil && !s.CommitFarmPose(*pose) {
		return SyncResult{}, ErrInvalidAction
	}
	candidate := s
	if plan.After != plan.Before {
		candidate, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return SyncResult{}, err
		}
	}
	next, err := encode(ctx, candidate)
	if err != nil {
		return SyncResult{}, err
	}
	return SyncResult{Farm: next, RemainingMinutes: plan.RemainingMinutes, Changed: true}, nil
}

// Execute runs one of the M0 sample commands. A successful output must be
// committed together with the immutable request receipt. All failures return
// no candidate, including invalid gameplay after a tentative catch-up.
func Execute(ctx context.Context, f Farm, observed time.Time, cmd Command) (Farm, Result, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, Result{}, err
	}
	prepared, err := compileCommand(cmd)
	if err != nil {
		return Farm{}, Result{}, err
	}
	return executePrepared(ctx, f, observed, prepared)
}

// executePrepared is the single transaction boundary for all registry actions.
// The request has already been strictly decoded and normalized; retries never
// re-read an untrusted RawMessage.
func executePrepared(ctx context.Context, f Farm, observed time.Time, prepared compiledCommand) (Farm, Result, error) {
	return executePreparedWithPose(ctx, f, observed, prepared, nil, nil, nil)
}

func executePreparedWithPose(ctx context.Context, f Farm, observed time.Time, prepared compiledCommand, farm *world.Vec, town *TownCommandPose, indoor *IndoorCommandPose) (Farm, Result, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, Result{}, err
	}

	s, err := Decode(f)
	if err != nil {
		return Farm{}, Result{}, err
	}
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return Farm{}, Result{}, err
	}
	if plan.ClockBackwards {
		return Farm{}, Result{}, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return Farm{}, Result{}, ErrCatchupRequired
	}
	if (farm != nil && (town != nil || indoor != nil)) || (town != nil && indoor != nil) {
		return Farm{}, Result{}, ErrInvalidAction
	}
	if farm != nil && !s.CommitFarmPose(*farm) {
		return Farm{}, Result{}, ErrInvalidAction
	}
	if plan.After != plan.Before {
		// State is newly decoded and owned exclusively by this transaction.
		// StageRealtimeChunk preserves the exact offline production semantics.
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return Farm{}, Result{}, err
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
		return Farm{}, Result{}, err
	}

	result, err := prepared.apply(s)
	if err != nil {
		return Farm{}, Result{}, err
	}
	if restore != nil {
		if err = restore(); err != nil {
			return Farm{}, Result{}, err
		}
	}

	next, err := encode(ctx, s)
	if err != nil {
		return Farm{}, Result{}, err
	}
	return next, result, nil
}

type targetPayload struct {
	Row, Col int
	CropID   int
}

func applyCommand(s *r.State, kind string, p targetPayload) (Result, error) {
	q := r.At(p.Row, p.Col)
	if !q.Valid() || kind == string(protocol.CommandSow) && !r.Crop(p.CropID).Valid() || s.InTown() || s.InInterior() {
		return Result{}, ErrInvalidAction
	}
	// Same 64 native px pointer reach as offline, but the authoritative
	// persisted player position is used, not a position in the request.
	pos := q.Center()
	dx, dy := pos.X-s.Player.X, pos.Y-s.Player.Y
	const radius = 64
	if math.IsNaN(dx) || math.IsNaN(dy) || dx*dx+dy*dy > radius*radius {
		return Result{}, ErrInvalidAction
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
	var tool r.Tool
	var item r.FarmItem
	var before int
	switch kind {
	case "sow":
		tool = r.Sow
		s.SelectedCrop = r.Crop(p.CropID)
	case "water":
		tool = r.Pour
	case "harvest":
		tool = r.Reap
		item = r.ProduceItem(s.Fields[q.ID()].Crop)
		before = s.BagQty(item)
	default:
		return Result{}, ErrInvalidAction
	}
	// M0 single-tile commands only; upgrades/charged spray are M2.
	targets := s.Targets(tool, q, dir, 0)
	if len(targets) != 1 || targets[0].Cell != q {
		return Result{}, ErrInvalidAction
	}
	if targets[0].Status == r.BagFull {
		return Result{}, ErrBagFull
	}
	if targets[0].Status != r.Ready {
		return Result{}, ErrInvalidAction
	}
	if s.Use(tool, q, dir, 0) != 1 {
		return Result{}, ErrInvalidAction
	}
	res := Result{Affected: 1}
	if kind == "harvest" {
		id := int(item)
		res.ItemID = &id
		res.Quantity = s.BagQty(item) - before
		if res.Quantity <= 0 || res.Quantity != s.ItemYield(item) {
			return Result{}, ErrInvalidAction
		}
	}
	return res, nil
}
