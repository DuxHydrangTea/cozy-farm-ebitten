package domain

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

// Online fishing is intentionally not registered as a generic farm command.
// The transport must hold the authenticated farm/town movement lease and
// serialize these operations with all other farm writes. Only committed
// candidates may be exposed. See docs/mmo-fishing-authority.md.
var ErrFishingLease = errors.New("fishing attempt is no longer active")

type FishingAction uint8

const (
	FishingIntroduce FishingAction = iota + 1
	FishingClaim
	FishingRelease
)

// FishingIntent is a server-side typed command intent, not a wire DTO.
// Introduce/release require explicit confirmation; claim identifies an
// already-landed cast, never a client-supplied species or quantity.
type FishingIntent struct {
	Action  FishingAction
	CastID  uint64
	Confirm bool
}
type FishingOutcome struct {
	Rod      bool   `json:"rod"`
	CastID   uint64 `json:"cast_id,omitempty"`
	ItemID   *int   `json:"item_id,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	Released bool   `json:"released,omitempty"`
}

func validFishingIntent(v FishingIntent) bool {
	switch v.Action {
	case FishingIntroduce:
		return v.Confirm && v.CastID == 0
	case FishingClaim:
		return !v.Confirm && v.CastID != 0
	case FishingRelease:
		return v.Confirm && v.CastID != 0
	default:
		return false
	}
}

// FishingFingerprint is stable over intent+revision; local lease, RNG and
// authoritative time/pose never enter the client idempotency fingerprint.
func FishingFingerprint(revision int64, intent FishingIntent) ([32]byte, error) {
	if revision < 0 || revision == math.MaxInt64 || !validFishingIntent(intent) {
		return [32]byte{}, ErrInvalidAction
	}
	encoded, err := json.Marshal(struct {
		Version  int           `json:"version"`
		Revision int64         `json:"revision"`
		Intent   FishingIntent `json:"fishing"`
	}{1, revision, intent})
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(encoded), nil
}

// FishingStartFingerprint includes only the stable user-selected mode and
// expected revision; no authoritative pose or secret seed.
func FishingStartFingerprint(revision int64, mode r.FishingMode) ([32]byte, error) {
	if revision < 0 || revision >= math.MaxInt64-2 || mode > r.FishingEasy {
		return [32]byte{}, ErrInvalidAction
	}
	b, e := json.Marshal(struct {
		Version  int           `json:"version"`
		Revision int64         `json:"revision"`
		Mode     r.FishingMode `json:"fishing_start_mode"`
	}{1, revision, mode})
	if e != nil {
		return [32]byte{}, e
	}
	return sha256.Sum256(b), nil
}

func fishingSeed() (uint64, error) {
	for {
		var seed [8]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return 0, err
		}
		if n := binary.LittleEndian.Uint64(seed[:]); n != 0 {
			return n, nil
		}
	}
}

func fishState(ctx context.Context, f Farm, observed time.Time) (*r.State, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s, err := Decode(f)
	if err != nil {
		return nil, err
	}
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return nil, err
	}
	if plan.ClockBackwards {
		return nil, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return nil, ErrCatchupRequired
	}
	if plan.After != plan.Before {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return nil, err
		}
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	return s, nil
}

// StageFishingAction works on a detached State inside the owner's repository
// mutation callback. The intro writer serializes a private staged candidate
// only; it is not a successful durable transaction until storage.Apply
// commits snapshot AND immutable receipt. No output is published otherwise.
// Claim/release consume an already-durable pending result against a private
// farm snapshot. Introduction is exclusively StageFishingTownIntroduce;
// no generic action may persist a town or interior projection.
func StageFishingAction(ctx context.Context, f Farm, observed time.Time, _ r.FishingFacing, intent FishingIntent) (Farm, FishingOutcome, error) {
	if !validFishingIntent(intent) || intent.Action == FishingIntroduce {
		return Farm{}, FishingOutcome{}, ErrInvalidAction
	}
	s, err := fishState(ctx, f, observed)
	if err != nil {
		return Farm{}, FishingOutcome{}, err
	}
	if s.InTown() || s.InInterior() {
		return Farm{}, FishingOutcome{}, ErrInvalidAction
	}
	var out FishingOutcome
	switch intent.Action {
	case FishingClaim:
		v, rod, err := s.FishingStatus()
		if err != nil || !rod || v.Pending == nil || v.Pending.CastID != intent.CastID {
			return Farm{}, out, ErrInvalidAction
		}
		item, ok := r.FishingItemForSpecies(v.Pending.Species)
		if !ok || v.Pending.Quantity != 1 {
			return Farm{}, out, ErrInvalidAction
		}
		if !s.CanCarry(item, v.Pending.Quantity) {
			return Farm{}, out, ErrBagFull
		}
		qty := s.BagQty(item)
		coins, wood := s.Coins, s.Wood
		event, err := s.FishingClaim(intent.CastID)
		if err != nil || event.Transaction.EventKind != r.EventFishCaught || s.BagQty(item)-qty != 1 || s.Coins != coins || s.Wood != wood {
			return Farm{}, out, ErrInvalidAction
		}
		id := int(item)
		out = FishingOutcome{Rod: true, CastID: intent.CastID, ItemID: &id, Quantity: 1}
	case FishingRelease:
		ok, err := s.FishingRelease(intent.CastID, true)
		if err != nil || !ok {
			return Farm{}, out, ErrInvalidAction
		}
		out = FishingOutcome{Rod: true, CastID: intent.CastID, Released: true}
	}
	next, err := encode(ctx, s)
	if err != nil {
		return Farm{}, FishingOutcome{}, err
	}
	return next, out, nil
}

// stageFishingIntroduction serializes only a detached candidate. A town
// projection supplies its restoration callback, which runs inside the
// staged River writer before encode, never after publishing projected bytes.
func stageFishingIntroduction(ctx context.Context, s *r.State, facing r.FishingFacing, restore func() error) (Farm, FishingOutcome, error) {
	var staged Farm
	ok, err := s.FishingIntroduce(true, r.FishingInput{Facing: facing}, fishingSeed, func(candidate *r.State) error {
		if restore != nil {
			if e := restore(); e != nil {
				return e
			}
		}
		var e error
		staged, e = encode(ctx, candidate)
		return e
	})
	if err != nil || !ok || len(staged.Data) == 0 {
		return Farm{}, FishingOutcome{}, ErrInvalidAction
	}
	return staged, FishingOutcome{Rod: true}, nil
}

type fishingRuntimePhase uint8

const (
	fishStaged fishingRuntimePhase = iota + 1
	fishLive
	fishLanded
	fishDone
)

// FishingRuntime owns the one detached canonical State binding for an
// unlanded attempt. It is single-threaded under the authoritative per-farm
// actor lock. A client never holds this handle or controls Tick calls.
type FishingRuntime struct {
	state         *r.State
	gen, seq      uint64
	facing        r.FishingFacing
	down          bool
	tick          int64
	phase         fishingRuntimePhase
	candidate     Farm
	startRevision int64
	town          *townFishingProjection // transient only; never serialized
}

func cloneFishingFarm(f Farm) Farm { f.Data = bytes.Clone(f.Data); return f }
func sameFishingFarm(a, b Farm) bool {
	return a.SchemaVersion == b.SchemaVersion && a.LastSimulatedAt.Equal(b.LastSimulatedAt) && bytes.Equal(a.Data, b.Data)
}

// StageFishingStart derives the actual authored spot and target from the
// authoritative private-farm position and facing. Town casts must use
// StageFishingTownStart. The cast serial is consumed in
// the candidate. CAS this snapshot before Activate; replay must return the
// saved receipt without creating a new runtime.
func StageFishingStart(ctx context.Context, f Farm, observed time.Time, facing r.FishingFacing, mode r.FishingMode, generation uint64, expectedRevision int64) (Farm, *FishingRuntime, error) {
	if !validFishingStart(mode, generation, expectedRevision) {
		return Farm{}, nil, ErrInvalidAction
	}
	s, err := fishState(ctx, f, observed)
	if err != nil {
		return Farm{}, nil, err
	}
	if s.InTown() || s.InInterior() {
		return Farm{}, nil, ErrInvalidAction
	}
	return stageFishingStartState(ctx, s, facing, mode, generation, expectedRevision, nil)
}

func validFishingStart(mode r.FishingMode, generation uint64, expectedRevision int64) bool {
	return generation != 0 && mode <= r.FishingEasy && expectedRevision >= 0 && expectedRevision < math.MaxInt64-2
}

// The same State pointer owns the River fishing binding for the entire cast.
// For a town attempt, restore the private farm before encoding the consumed
// serial, then reinstall the temporary town view on that same State.
func stageFishingStartState(ctx context.Context, s *r.State, facing r.FishingFacing, mode r.FishingMode, generation uint64, expectedRevision int64, town *townFishingProjection) (Farm, *FishingRuntime, error) {
	spot, ok := s.FishingSpotAt(facing)
	if !ok || len(spot.Targets) == 0 {
		return Farm{}, nil, ErrInvalidAction
	}
	if err := s.FishingCast(spot.ID, spot.Targets[0], r.FishingInput{Facing: facing, ActionDown: true}, mode, 0, true); err != nil {
		return Farm{}, nil, ErrInvalidAction
	}
	if town != nil {
		if err := town.restoreFarm(); err != nil {
			return Farm{}, nil, err
		}
	}
	candidate, err := encode(ctx, s)
	if err != nil {
		return Farm{}, nil, err
	}
	if town != nil {
		if err := town.project(s); err != nil {
			return Farm{}, nil, err
		}
	}
	runtime := &FishingRuntime{state: s, gen: generation, facing: facing, down: true, phase: fishStaged, candidate: cloneFishingFarm(candidate), startRevision: expectedRevision + 1, town: town}
	return candidate, runtime, nil
}

// Activate must receive the exact snapshot verified committed by storage;
// it cannot be invoked on replay or an ambiguous/failed write.
func (a *FishingRuntime) Activate(revision int64, committed Farm) error {
	if a == nil || a.phase != fishStaged || revision != a.startRevision || !sameFishingFarm(committed, a.candidate) {
		return ErrFishingLease
	}
	a.phase = fishLive
	a.candidate = Farm{}
	return nil
}

// Input retains only the latest held state; packets cannot advance time or
// accrue action edges. A stale generation/sequence does nothing.
func (a *FishingRuntime) Input(generation, seq uint64, down bool) bool {
	if a == nil || a.phase != fishLive || generation != a.gen || seq == 0 || seq > math.MaxInt64 || seq <= a.seq {
		return false
	}
	a.seq, a.down = seq, down
	return true
}

// View never exposes a pre-commit landing result or any RNG state.
func (a *FishingRuntime) View() (r.FishingView, bool) {
	if a == nil || a.phase != fishLive {
		return r.FishingView{}, false
	}
	v, _, err := a.state.FishingStatus()
	return v, err == nil && v.Pending == nil
}

func (a *FishingRuntime) Cancel() {
	if a == nil {
		return
	}
	if a.phase == fishLive {
		_, _ = a.state.FishingCancel()
	}
	a.state = nil
	a.town = nil
	a.candidate = Farm{}
	a.phase = fishDone
}

// Tick is called once per 60Hz server simulation step (three fixed substeps
// per 20Hz outer movement tick). Never call it in response to network input.
// A server clock regression/backlog cancels; no elapsed client time or tick
// value enters the domain. Caller must cancel if actual stance/facing changes,
// movement lease is replaced, or another committed revision supersedes start.
// On landing, return a private candidate; do not show species/claim until CAS.
func (a *FishingRuntime) Tick(ctx context.Context, observed time.Time) (*Farm, error) {
	if a == nil || a.phase != fishLive {
		return nil, ErrFishingLease
	}
	fail := func(e error) (*Farm, error) { a.Cancel(); return nil, e }
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	s := a.state
	if a.town != nil && !a.town.valid(s) {
		return fail(ErrInvalidAction)
	}
	plan, err := s.Realtime.Plan(observed.UTC(), 1)
	if err != nil {
		return fail(err)
	}
	if plan.ClockBackwards {
		return fail(ErrClockBackwards)
	}
	if plan.RemainingMinutes != 0 {
		return fail(ErrCatchupRequired)
	}
	if plan.After != plan.Before {
		// While a town fishing attempt is live, the authoritative economy
		// still advances at the exact private farm gate, not the town pose
		// or TryTravel's potentially different preferred farm return point.
		if a.town != nil {
			if err = a.town.restoreFarm(); err != nil {
				return fail(err)
			}
		}
		if err = s.ApplyRealtimeLive(plan); err != nil {
			return fail(err)
		}
		if a.town != nil {
			if err = a.town.project(s); err != nil {
				return fail(err)
			}
		}
	}
	a.tick++
	if err = s.FishingAdvance(a.tick, r.FishingInput{Facing: a.facing, ActionDown: a.down}); err != nil {
		return fail(ErrInvalidAction)
	}
	v, _, err := s.FishingStatus()
	if err != nil {
		return fail(err)
	}
	if v.Phase == r.FishingIdle {
		a.Cancel()
		return nil, nil
	}
	if v.Phase != r.FishingPending {
		return nil, nil
	}
	if v.Pending == nil || v.Pending.Quantity != 1 {
		return fail(ErrInvalidAction)
	}
	if a.town != nil {
		if err = a.town.restoreFarm(); err != nil {
			return fail(err)
		}
		a.town = nil
	}
	f, err := encode(ctx, s)
	if err != nil {
		return fail(err)
	}
	a.phase = fishLanded
	a.candidate = cloneFishingFarm(f)
	return &f, nil
}

// ConfirmLand is called after the exact landing candidate and its receipt
// commit at the expected revision. Failed CAS/unknown outcome discards RAM;
// reconnect reads the actual durable pending catch, if any.
func (a *FishingRuntime) ConfirmLand(revision int64, committed Farm) (r.FishingCatch, error) {
	if a == nil || a.phase != fishLanded || revision != a.startRevision+1 || !sameFishingFarm(committed, a.candidate) {
		return r.FishingCatch{}, ErrFishingLease
	}
	v, _, err := a.state.FishingStatus()
	if err != nil || v.Pending == nil {
		return r.FishingCatch{}, ErrInvalidAction
	}
	catch := *v.Pending
	a.Cancel()
	return catch, nil
}
