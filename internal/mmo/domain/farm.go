// Package domain is the server-side adapter for River's existing gameplay.
// It owns no storage, HTTP, renderer, credentials or client-side clock.
package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	SchemaVersion    = r.UnitEconomySaveVersion
	MaxSnapshotBytes = 16 << 20
	// A single transaction may settle at most 12 hours. A larger backlog
	// is checkpointed by the server in bounded Sync steps before gameplay.
	MaxSyncMinutes  = 720
	MaxPayloadBytes = 4096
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
	Affected int  `json:"affected"`
	ItemID   *int `json:"item_id,omitempty"`
	Quantity int  `json:"quantity,omitempty"`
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
func Decode(f Farm) (*r.State, error) { return DecodeContext(context.Background(), f) }

// DecodeContext preserves Decode semantics while permitting opt-in timings.
func DecodeContext(ctx context.Context, f Farm) (*r.State, error) {
	defer perf.Start(ctx, perf.DomainDecode)()
	if f.SchemaVersion != SchemaVersion || len(f.Data) == 0 || len(f.Data) > MaxSnapshotBytes || f.LastSimulatedAt.IsZero() {
		return nil, ErrSnapshot
	}
	var s r.State
	finish := perf.Start(ctx, perf.DomainJSONDecode)
	err := json.Unmarshal(f.Data, &s)
	finish()
	if err != nil {
		return nil, fmt.Errorf("%w: JSON", ErrSnapshot)
	}
	if s.Version != SchemaVersion || !s.UnitEconomyActive() || s.Realtime == nil ||
		!f.LastSimulatedAt.Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		return nil, fmt.Errorf("%w: version/cursor", ErrSnapshot)
	}
	finish = perf.Start(ctx, perf.DomainValidateLoaded)
	err = s.ValidateLoaded()
	finish()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSnapshot, err)
	}
	return &s, nil
}

func encode(ctx context.Context, s *r.State) (Farm, error) {
	defer perf.Start(ctx, perf.DomainEncode)()
	if err := ctx.Err(); err != nil {
		return Farm{}, err
	}
	if s == nil || s.Version != SchemaVersion || s.Realtime == nil || !s.UnitEconomyActive() {
		return Farm{}, ErrSnapshot
	}
	finish := perf.Start(ctx, perf.DomainValidate)
	err := s.Validate()
	finish()
	if err != nil {
		return Farm{}, fmt.Errorf("%w: %v", ErrSnapshot, err)
	}
	finish = perf.Start(ctx, perf.DomainJSONEncode)
	data, err := json.Marshal(s)
	finish()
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
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	s, err := DecodeContext(ctx, f)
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
	return syncDecodedPlan(ctx, f, s, plan)
}

// syncDecodedPlan is internal: its State and plan must originate from this
// request's validated DecodeContext and Cursor.Plan, never caller fields.
func syncDecodedPlan(ctx context.Context, f Farm, s *r.State, plan realtime.Chunk) (SyncResult, error) {
	if plan.After == plan.Before {
		// Defensive copy: caller cannot mutate the repository's input buffer.
		f.Data = bytes.Clone(f.Data)
		return SyncResult{Farm: f}, nil
	}
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	finish := perf.Start(ctx, perf.DomainCatchup)
	candidate, err := s.StageRealtimeChunk(plan)
	finish()
	if err != nil {
		return SyncResult{}, err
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
	payload, err := decodeCommand(cmd)
	if err != nil {
		return Farm{}, Result{}, err
	}
	s, err := DecodeContext(ctx, f)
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
	if plan.After != plan.Before {
		// State is newly decoded and owned exclusively by this transaction.
		// StageRealtimeChunk preserves the exact offline production semantics.
		finish := perf.Start(ctx, perf.DomainCatchup)
		s, err = s.StageRealtimeChunk(plan)
		finish()
		if err != nil {
			return Farm{}, Result{}, err
		}
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	result, err := applyCommand(s, cmd.Type, payload)
	if err != nil {
		return Farm{}, Result{}, err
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

// Reject unknown, repeated, missing, non-integer and out-of-range fields.
// In particular no payload can include a clock, coin, yield, level, or
// client-assigned player position. Zero is a legitimate row/col/crop ID.
func decodeCommand(cmd Command) (targetPayload, error) {
	var p targetPayload
	if cmd.Type != "sow" && cmd.Type != "water" && cmd.Type != "harvest" {
		return p, ErrInvalidAction
	}
	if len(cmd.Payload) == 0 || len(cmd.Payload) > MaxPayloadBytes {
		return p, ErrInvalidAction
	}
	d := json.NewDecoder(bytes.NewReader(cmd.Payload))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return p, ErrInvalidAction
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return p, ErrInvalidAction
		}
		k, ok := key.(string)
		if !ok || seen[k] {
			return p, ErrInvalidAction
		}
		seen[k] = true
		var v *int
		if err := d.Decode(&v); err != nil || v == nil {
			return p, ErrInvalidAction
		}
		switch k {
		case "row":
			p.Row = *v
		case "col":
			p.Col = *v
		case "crop_id":
			if cmd.Type != "sow" {
				return p, ErrInvalidAction
			}
			p.CropID = *v
		default:
			return p, ErrInvalidAction
		}
	}
	tok, err = d.Token()
	if err != nil || tok != json.Delim('}') {
		return p, ErrInvalidAction
	}
	if _, err = d.Token(); err != io.EOF {
		return p, ErrInvalidAction
	}
	if !seen["row"] || !seen["col"] || cmd.Type == "sow" && !seen["crop_id"] || !r.At(p.Row, p.Col).Valid() {
		return p, ErrInvalidAction
	}
	if cmd.Type == "sow" && (p.CropID < 0 || p.CropID > 255 || !r.Crop(p.CropID).Valid()) {
		return p, ErrInvalidAction
	}
	return p, nil
}

func applyCommand(s *r.State, kind string, p targetPayload) (Result, error) {
	q := r.At(p.Row, p.Col)
	if s.InTown() || s.InInterior() {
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
