package farmservice

import (
	"bytes"
	"context"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	MaxToolArmTime       = 10 * time.Second
	MaxToolDispatchDelay = 5 * time.Second
	MaxDueToolsPerRun    = 64
	MaxToolTombstones    = 256 // per live lease; never evict
)

var (
	ErrCadenceRequired      = errors.New("tool action requires server cadence")
	ErrActionBusy           = errors.New("another tool action is pending")
	ErrActionNotPending     = errors.New("tool action not pending")
	ErrActionLeaseExhausted = errors.New("tool cancellation history full; open a new movement lease")
	errProbeOnly            = errors.New("receipt probe: no mutation")
)

// ImpactGate must synchronously acquire the authenticated account/mode gate,
// revalidate session liveness and farm admission, then call run exactly once
// under that gate. The service invokes it OUTSIDE the farm lock and checks
// the exact server-owned lease again inside run. Never trust a client echo.
type ImpactGate func(ctx context.Context, ownerID, farmID, sessionID string, run func() error) error

type CadenceOptions struct {
	// MonotonicNow is a trusted in-process clock (time.Now by default).
	// Tests may inject a deterministic clock. Never accept it from a client.
	MonotonicNow func() time.Time
	ImpactGate   ImpactGate
}
type cadenceRuntime struct {
	repo storage.CadenceRepository
	now  func() time.Time
	gate ImpactGate
}

// NewWithCadence is the M2 constructor. A deployment cannot enable cadence
// without atomic storage and a worker-side account/auth gate. New remains
// the M1-only constructor; never expose that instance for M2 tool routes.
func NewWithCadence(repo storage.FarmRepository, clock realtime.ClockSource, opt CadenceOptions) (*Service, error) {
	store, ok := repo.(storage.CadenceRepository)
	if !ok || opt.ImpactGate == nil {
		return nil, storage.ErrInvalid
	}
	s, err := New(repo, clock)
	if err != nil {
		return nil, err
	}
	if opt.MonotonicNow == nil {
		opt.MonotonicNow = time.Now
	}
	s.cadence = &cadenceRuntime{store, opt.MonotonicNow, opt.ImpactGate}
	return s, nil
}
func (s *Service) CadenceEnabled() bool { return s != nil && s.cadence != nil }

// ActionOutcome is a union. Send Ack as farm_action_ack, otherwise return
// Receipt.Response verbatim (not a wrapper, not a fabricated success).
type ActionOutcome struct {
	Ack     *protocol.FarmActionAck
	Receipt *storage.Receipt
	// ArmRejectedGeneration is nonzero only on a definitively rejected
	// original ARM (with an error). Never use it for status/cancel.
	ArmRejectedGeneration uint64
}
type ActionCompletion struct {
	FarmID             string
	OwnerID, SessionID string
	BaseRevision       int64
	RequestHash        [32]byte
	Generation         uint64
	RequestID          string
	Receipt            *storage.Receipt
	Err                error // ambiguous/unavailable => retain UUID, query authoritative status
	Delta              *ActionDeltaImages
	DeltaReason        string
}

// ActionDeltaImages are immutable private transaction images. Only the
// authenticated transport may project them; never serialize raw snapshots.
// A capture lease reserves memory/worker capacity until the completion
// callback returns, including failure and replay.
type ActionDeltaImages struct {
	Before, After               storage.Snapshot
	BaseViewHash, ContentDigest string
}
type ActionDeltaCapture struct {
	BaseViewHash, ContentDigest string
	Reason                      string
	Release                     func()
}
type ActionDeltaCaptureFunc func(ActionCompletion) ActionDeltaCapture

const maxDeltaCaptureImage = 2 << 20

type pendingAction struct {
	intent                       domain.ToolIntent
	locked                       domain.ToolLock
	lease                        MovementLease
	armedAt, impactAt, expiresAt time.Time
	held                         time.Duration
	claimed                      bool
}

// Each armed intent reserves a retirement slot. A delayed cancel for an
// absent intent cannot consume that slot. Committed receipts do not need
// tombstones: durable owner/hash lookup wins before the lease checks.
func (a *movementActor) tombstone(i domain.ToolIntent) {
	if a.retired == nil {
		a.retired = make(map[string][32]byte)
	}
	a.retired[i.ID()] = i.Hash()
}
func (a *movementActor) retirePending() {
	if a.pending == nil {
		return
	}
	a.tombstone(a.pending.intent)
	a.pending = nil
	a.stop()
}
func (a *movementActor) retiredStatus(i domain.ToolIntent) (bool, error) {
	hash, ok := a.retired[i.ID()]
	if ok && hash != i.Hash() {
		return false, storage.ErrRequestConflict
	}
	return ok, nil
}
func (a *movementActor) hasTombstoneRoom() bool {
	used := len(a.retired)
	if a.pending != nil {
		used++
	}
	return used < MaxToolTombstones
}
func (a *movementActor) observeCadence(now time.Time) error {
	if now.IsZero() || !a.cadenceLast.IsZero() && now.Before(a.cadenceLast) {
		a.retirePending()
		a.stop()
		return storage.ErrClockBackwards
	}
	a.cadenceLast = now
	if a.pending != nil && !now.Before(a.pending.expiresAt) {
		a.retirePending()
	}
	return nil
}
func (a *movementActor) busyAt(now time.Time) bool {
	return a.pending != nil || now.Before(a.recoveryUntil)
}
func (s *Service) ack(i domain.ToolIntent, phase protocol.ActionPhase, generation uint64, p *pendingAction, now time.Time) ActionOutcome {
	utc := s.clock.Now().UTC()
	out := &protocol.FarmActionAck{Type: protocol.FarmActionAckType, RequestID: i.ID(), Generation: generation, Phase: phase, Revision: i.Revision(), ServerTime: utc}
	if p != nil {
		expiry := utc.Add(p.expiresAt.Sub(now))
		out.ExpiresAt = &expiry
		if !p.impactAt.IsZero() {
			impact := utc.Add(p.impactAt.Sub(now))
			out.ImpactAt = &impact
		}
	}
	return ActionOutcome{Ack: out}
}
func receiptOutcome(rec storage.Receipt) ActionOutcome { return ActionOutcome{Receipt: &rec} }
func pendingPhase(p *pendingAction) protocol.ActionPhase {
	if p.impactAt.IsZero() {
		return protocol.ActionArmed
	}
	return protocol.ActionScheduled
}
func sameIntent(a, b domain.ToolIntent) bool { return a.ID() == b.ID() && a.Hash() == b.Hash() }
func samePrincipal(l MovementLease, owner, farm, session string) bool {
	return l.owner == owner && l.farm == farm && l.session == session && l.generation != 0
}
func (s *Service) toolRequest(owner, farm, session string, req protocol.ToolActionRequest) (domain.ToolIntent, error) {
	if !s.CadenceEnabled() {
		return domain.ToolIntent{}, ErrCadenceRequired
	}
	if owner == "" || farm == "" || session == "" {
		return domain.ToolIntent{}, storage.ErrUnauthenticated
	}
	return domain.PrepareToolIntent(req)
}

// probeToolStorage performs the same durable owner/receipt/CAS/cooldown
// transaction as the former no-op Apply, without fetching snapshot bytes
// when the repository exposes a metadata-only probe. The callback is run
// under the exact row lock and the caller's farm lock; errProbeOnly remains
// the explicit successful-no-mutation sentinel. Adapters without the
// optional interface keep the original full-read/rollback path.
func (s *Service) probeToolStorage(ctx context.Context, owner, farm string, i domain.ToolIntent, policy *storage.CooldownPolicy, check func(storage.FarmCommandMetadata) error) (storage.Receipt, error) {
	if prober, ok := s.repo.(storage.FarmCommandProber); ok {
		prior, err := prober.ProbeFarmCommand(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(), policy, check)
		if err != nil {
			return storage.Receipt{}, err
		}
		// Every success without a receipt must have returned errProbeOnly.
		// Do not treat a missing/invalid adapter result as a proved absence.
		if prior == nil || !prior.Replayed {
			return storage.Receipt{}, storage.ErrUnavailable
		}
		return *prior, nil
	}
	legacy := func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		m := storage.FarmCommandMetadata{OwnerID: before.OwnerID, FarmID: before.FarmID, SchemaVersion: before.SchemaVersion, Revision: before.Revision, LastSimulatedAt: before.LastSimulatedAt}
		return storage.Snapshot{}, nil, check(m)
	}
	if policy == nil {
		return s.repo.Apply(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(), legacy)
	}
	return s.cadence.repo.ApplyWithCooldown(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(), *policy, legacy)
}

// lookupToolReceipt goes through the durable owner/receipt/CAS transaction
// without any mutation. Stale revision can only occur AFTER receipt lookup,
// hence it proves no matching receipt; other storage errors remain unresolved.
func (s *Service) lookupToolReceipt(ctx context.Context, owner, farm string, i domain.ToolIntent) (*storage.Receipt, bool, error) {
	rec, err := s.probeToolStorage(ctx, owner, farm, i, nil, func(storage.FarmCommandMetadata) error {
		return errProbeOnly
	})
	if errors.Is(err, errProbeOnly) {
		return nil, false, nil
	}
	if errors.Is(err, storage.ErrStaleRevision) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !rec.Replayed {
		return nil, false, storage.ErrUnavailable
	}
	return &rec, false, nil
}
func (s *Service) reconcileReceipt(e *movementEntry, owner string, rec *storage.Receipt) {
	if e.actor != nil && e.actor.lease.owner == owner && rec != nil && rec.Revision > e.actor.rev {
		// A reply after an ambiguous committed impact supersedes geometry.
		e.actor = nil
	}
}

// ArmAction is an ephemeral reservation. The metadata-only probe checks
// receipt/replay/CAS and persisted cooldown before creating a new pending
// action. Its sentinel (also used by the legacy no-op Apply adapter) ensures
// no resource/revision writes or durable cooldown can occur until impact.
func (s *Service) ArmAction(ctx context.Context, owner, farm, session string, lease MovementLease, req protocol.ToolActionRequest) (ActionOutcome, error) {
	i, err := s.toolRequest(owner, farm, session, req)
	if err != nil {
		return ActionOutcome{}, err
	}
	e, err := s.movement.acquire(farm, true, false)
	if err != nil {
		return ActionOutcome{}, err
	}
	defer s.movement.release(farm, e)
	var locked domain.ToolLock
	now := s.cadence.now()
	var existing bool
	var definitive error
	rec, err := s.probeToolStorage(ctx, owner, farm, i,
		&storage.CooldownPolicy{Now: s.clock.Now, Recovery: i.Recovery()}, func(before storage.FarmCommandMetadata) error {
			if before.OwnerID != owner || before.FarmID != farm {
				return storage.ErrForbidden
			}
			if !samePrincipal(lease, owner, farm, session) || !e.matches(lease, s.movement.tick.Load()) {
				return storage.ErrForbidden
			}
			a := e.actor
			if a.suspended || a.rev != before.Revision {
				return storage.ErrStaleRevision
			}
			// The actor is a previously decoded/validated snapshot at this
			// exact revision. A metadata inconsistency is not a definitive
			// ARM rejection: suspend the unsafe cached projection.
			if a.view == nil || a.view.Realtime == nil || before.SchemaVersion != a.view.Version ||
				!before.LastSimulatedAt.Equal(time.Unix(a.view.Realtime.AppliedUnix, 0).UTC()) {
				a.suspend()
				return storage.ErrUnavailable
			}
			// Capture monotonic time after the durable owner/revision gate.
			now = s.cadence.now()
			if err := a.observeCadence(now); err != nil {
				return err
			}
			if retired, err := a.retiredStatus(i); err != nil {
				return err
			} else if retired {
				return ErrActionNotPending
			}
			if a.pending != nil {
				if a.pending.intent.ID() == i.ID() && !sameIntent(a.pending.intent, i) {
					return storage.ErrRequestConflict
				}
				if !sameIntent(a.pending.intent, i) {
					definitive = ErrActionBusy
					return definitive
				}
				existing = true
				return errProbeOnly
			}
			if !a.hasTombstoneRoom() {
				return ErrActionLeaseExhausted
			}
			if now.Before(a.recoveryUntil) {
				definitive = &storage.ActionCooldownError{RetryAt: s.clock.Now().UTC().Add(a.recoveryUntil.Sub(now))}
				return definitive
			}
			var err error
			locked, err = domain.LockTool(a.view, a.pos, i)
			if err != nil {
				if errors.Is(err, domain.ErrInvalidAction) || errors.Is(err, domain.ErrBagFull) {
					definitive = err
				}
				return err
			}
			return errProbeOnly
		})
	if errors.Is(err, ErrActionNotPending) && e.actor != nil && samePrincipal(lease, owner, farm, session) {
		return s.ack(i, protocol.ActionCancelled, e.actor.lease.generation, nil, s.cadence.now()), nil
	}
	if errors.Is(err, errProbeOnly) {
		if ctx.Err() != nil {
			return ActionOutcome{}, ctx.Err()
		}
		a := e.actor
		if !existing {
			a.stop()
			a.pending = &pendingAction{intent: i, locked: locked, lease: lease, armedAt: now, expiresAt: now.Add(MaxToolArmTime)}
		}
		return s.ack(i, pendingPhase(a.pending), a.lease.generation, a.pending, now), nil
	}
	if err != nil {
		// The storage contract checks owner/receipt/hash/CAS before either
		// its persisted cooldown or the read-only callback. Prove absence
		// only for these explicit rejections, not generic storage errors.
		// An existing same-ID worker (even a different hash) is ambiguous.
		// No tombstone is consumed: this is the completed original ARM call,
		// not the absence of a potentially still-in-flight ARM.
		var cooldown *storage.ActionCooldownError
		known := definitive != nil && errors.Is(err, definitive)
		if errors.As(err, &cooldown) && cooldown != nil && !cooldown.RetryAt.IsZero() {
			known = true
		}
		if a := e.actor; known && ctx.Err() == nil && a != nil &&
			samePrincipal(lease, owner, farm, session) && e.matches(lease, s.movement.tick.Load()) &&
			!a.suspended && a.rev == i.Revision() && (a.pending == nil || a.pending.intent.ID() != i.ID()) {
			return ActionOutcome{ArmRejectedGeneration: lease.generation}, err
		}
		if errors.Is(err, storage.ErrStaleRevision) && e.actor != nil && e.actor.lease == lease && samePrincipal(lease, owner, farm, session) {
			if snap, readErr := s.repo.GetFarm(ctx, owner, farm); readErr != nil {
				e.actor.suspend()
			} else if snap.Revision != e.actor.rev {
				e.actor = nil
			}
		}
		return ActionOutcome{}, err
	}
	if !rec.Replayed {
		return ActionOutcome{}, storage.ErrUnavailable
	}
	s.reconcileReceipt(e, owner, &rec)
	return receiptOutcome(rec), nil
}

// actionLookup is used by release/status/cancel. It verifies the receipt
// before the lease and returns missing only under the farm lock after
// completed SQL lookup, when no worker can later execute that UUID.
func (s *Service) actionLookup(ctx context.Context, owner, farm, session string, lease MovementLease, req protocol.ToolActionRequest, op string) (ActionOutcome, error) {
	i, err := s.toolRequest(owner, farm, session, req)
	if err != nil {
		return ActionOutcome{}, err
	}
	e, err := s.movement.acquire(farm, true, false)
	if err != nil {
		return ActionOutcome{}, err
	}
	defer s.movement.release(farm, e)
	rec, stale, err := s.lookupToolReceipt(ctx, owner, farm, i)
	if err != nil {
		return ActionOutcome{}, err
	}
	if rec != nil {
		s.reconcileReceipt(e, owner, rec)
		return receiptOutcome(*rec), nil
	}
	now := s.cadence.now()
	a := e.actor
	if a == nil || a.lease.owner != owner {
		return s.ack(i, protocol.ActionNotPending, 0, nil, now), nil
	}
	p := a.pending
	if stale && p != nil && sameIntent(p.intent, i) {
		// No receipt and CAS no longer matches. Cannot commit this intent.
		a.retirePending()
		p = nil
	}
	if p != nil && p.intent.ID() == i.ID() {
		if !sameIntent(p.intent, i) {
			return ActionOutcome{}, storage.ErrRequestConflict
		}
		// Do not tell a different session "not pending" while the old
		// live lease may still commit. Only status on the exact live lease
		// may reveal the pending timing; the receipt is account-scoped.
		if !samePrincipal(lease, owner, farm, session) || a.lease != lease {
			return ActionOutcome{}, storage.ErrForbidden
		}
		if !e.matches(lease, s.movement.tick.Load()) {
			a.retirePending()
			return s.ack(i, protocol.ActionCancelled, a.lease.generation, nil, now), nil
		}
		if a.suspended {
			return ActionOutcome{}, storage.ErrUnavailable
		}
		if err = a.observeCadence(now); err != nil {
			return ActionOutcome{}, err
		}
		p = a.pending
		if p == nil {
			return s.ack(i, protocol.ActionCancelled, a.lease.generation, nil, now), nil
		}
		switch op {
		case "release":
			if ctx.Err() != nil {
				return ActionOutcome{}, ctx.Err()
			}
			if p.impactAt.IsZero() {
				p.held = now.Sub(p.armedAt)
				p.impactAt = now.Add(i.ImpactDelay())
				p.expiresAt = p.impactAt.Add(MaxToolDispatchDelay)
			}
		case "cancel":
			if p.impactAt.IsZero() || now.Before(p.impactAt) {
				a.retirePending()
				return s.ack(i, protocol.ActionCancelled, a.lease.generation, nil, now), nil
			}
		case "status":
		default:
			return ActionOutcome{}, storage.ErrInvalid
		}
		return s.ack(i, pendingPhase(p), a.lease.generation, p, now), nil
	}
	// Only the exact live generation can establish or confirm a tombstone.
	// Missing/old generation may recover a durable receipt but cannot mutate
	// this lease. If another current worker has this UUID, the branch above
	// refuses to return a misleading absence to an old generation.
	if samePrincipal(lease, owner, farm, session) && e.matches(lease, s.movement.tick.Load()) {
		if retired, err := a.retiredStatus(i); err != nil {
			return ActionOutcome{}, err
		} else if retired {
			return s.ack(i, protocol.ActionCancelled, a.lease.generation, nil, now), nil
		}
		if op == "cancel" {
			if ctx.Err() != nil {
				return ActionOutcome{}, ctx.Err()
			}
			if !a.hasTombstoneRoom() {
				return ActionOutcome{}, ErrActionLeaseExhausted
			}
			a.tombstone(i)
			return s.ack(i, protocol.ActionCancelled, a.lease.generation, nil, now), nil
		}
	}
	// No durable receipt and no matching worker, but a delayed HTTP ARM can
	// still arrive on the same live generation. Client must confirm cancel
	// (or invalidate its prior lease) before abandoning that UUID.
	return s.ack(i, protocol.ActionNotPending, 0, nil, now), nil
}
func (s *Service) ReleaseAction(ctx context.Context, owner, farm, session string, lease MovementLease, req protocol.ToolActionRequest) (ActionOutcome, error) {
	return s.actionLookup(ctx, owner, farm, session, lease, req, "release")
}
func (s *Service) StatusAction(ctx context.Context, owner, farm, session string, lease MovementLease, req protocol.ToolActionRequest) (ActionOutcome, error) {
	return s.actionLookup(ctx, owner, farm, session, lease, req, "status")
}
func (s *Service) CancelAction(ctx context.Context, owner, farm, session string, lease MovementLease, req protocol.ToolActionRequest) (ActionOutcome, error) {
	return s.actionLookup(ctx, owner, farm, session, lease, req, "cancel")
}

// RunDueActions is a bounded worker function, NEVER called on the movement
// tick. The transport runs a fixed number of workers. Claim under the farm
// lock, release it, acquire account/auth gate, then reacquire farm lock and
// recheck exact pending UUID, pose, lease and deadline. A canceled or
// superseded claim cannot execute. No background goroutine is spawned here.
func (s *Service) RunDueActions(ctx context.Context, limit int) []ActionCompletion {
	return s.runDueActions(ctx, limit, nil, nil)
}

// RunDueActionsNotify delivers each outcome after the account/farm gate
// has released, without waiting for the other actions in a worker's batch.
// The callback must be bounded/nonblocking and owns no mutation authority.
func (s *Service) RunDueActionsNotify(ctx context.Context, limit int, notify func(ActionCompletion)) {
	s.runDueActions(ctx, limit, nil, notify)
}
func (s *Service) RunDueActionsNotifyDelta(ctx context.Context, limit int, capture ActionDeltaCaptureFunc, notify func(ActionCompletion)) {
	s.runDueActions(ctx, limit, capture, notify)
}
func (s *Service) runDueActions(ctx context.Context, limit int, capture ActionDeltaCaptureFunc, notify func(ActionCompletion)) []ActionCompletion {
	if !s.CadenceEnabled() || limit <= 0 {
		return nil
	}
	limit = min(limit, MaxDueToolsPerRun)
	var out []ActionCompletion
	emit := func(c ActionCompletion) {
		if notify != nil {
			notify(c)
		} else {
			out = append(out, c)
		}
	}
	attempts := 0
	for _, farm := range s.movement.ids() {
		if attempts >= limit || ctx.Err() != nil {
			break
		}
		e, err := s.movement.acquire(farm, false, true)
		if err != nil {
			continue
		}
		a := e.actor
		if a == nil || a.expired || a.suspended {
			s.movement.release(farm, e)
			continue
		}
		now := s.cadence.now()
		if a.observeCadence(now) != nil || a.pending == nil || a.pending.claimed || a.pending.impactAt.IsZero() || now.Before(a.pending.impactAt) {
			s.movement.release(farm, e)
			continue
		}
		p := a.pending
		p.claimed = true
		l := p.lease
		i := p.intent
		s.movement.release(farm, e)
		attempts++
		var completion *ActionCompletion
		var cap ActionDeltaCapture
		ran := false
		err = s.cadence.gate(ctx, l.owner, l.farm, l.session, func() error {
			if ran {
				return storage.ErrInvalid
			}
			ran = true
			if capture != nil {
				cap = capture(ActionCompletion{FarmID: l.farm, OwnerID: l.owner, SessionID: l.session, Generation: l.generation, RequestID: i.ID(), BaseRevision: i.Revision(), RequestHash: i.Hash()})
			}
			completion = s.commitDueAction(ctx, l, i, p, cap)
			if completion != nil {
				return completion.Err
			}
			return nil
		})
		if completion != nil {
			emit(*completion)
		}
		if cap.Release != nil {
			cap.Release()
		}
		if !ran {
			// Gate could not verify auth (e.g. temporary DB error). Don't
			// execute or fabricate a terminal result. Release the claim
			// for a bounded retry; actual logout/handoff cancels the lease.
			if x, acqErr := s.movement.acquire(farm, false, false); acqErr == nil {
				if x.actor != nil && x.actor.pending == p {
					if errors.Is(err, storage.ErrUnauthenticated) || errors.Is(err, storage.ErrForbidden) {
						x.actor.retirePending()
					} else {
						p.claimed = false
					}
				}
				s.movement.release(farm, x)
			}
			if err == nil {
				err = storage.ErrUnavailable
			}
			emit(ActionCompletion{FarmID: farm, OwnerID: l.owner, SessionID: l.session, BaseRevision: i.Revision(), RequestHash: i.Hash(), Generation: l.generation, RequestID: i.ID(), Err: err})
		}
	}
	return out
}
func (s *Service) commitDueAction(ctx context.Context, l MovementLease, i domain.ToolIntent, claimed *pendingAction, cap ActionDeltaCapture) *ActionCompletion {
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return nil
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		if e.actor != nil && e.actor.lease == l && e.actor.pending == claimed {
			e.actor.retirePending()
		}
		return nil
	}
	a := e.actor
	if a.pending != claimed || !sameIntent(claimed.intent, i) {
		return nil
	}
	now := s.cadence.now()
	if a.observeCadence(now) != nil || a.pending == nil {
		return nil
	}
	if now.Before(claimed.impactAt) || a.suspended || ctx.Err() != nil {
		claimed.claimed = false
		return nil
	}
	done := &ActionCompletion{FarmID: l.farm, OwnerID: l.owner, SessionID: l.session, BaseRevision: i.Revision(), RequestHash: i.Hash(), Generation: l.generation, RequestID: i.ID()}
	if a.rev != i.Revision() || a.pos != claimed.locked.Pose() {
		a.retirePending()
		done.Err = storage.ErrStaleRevision
		return done
	}
	if sr, ok := asStructuredRepo(s.cadence.repo); ok {
		var committedState *r.State
		var committedSim time.Time
		var committedDigest [32]byte
		policy := storage.CooldownPolicy{Now: s.clock.Now, Recovery: i.Recovery()}
		rec, err := sr.ApplyFarmState(ctx, l.owner, l.farm, i.ID(), i.Revision(), i.Hash(), &policy, func(in storage.StateMutatorInput) (storage.StateMutationOutput, error) {
			if in.Meta.OwnerID != l.owner || in.Meta.FarmID != l.farm || a.rev != in.Meta.Revision || a.pos != claimed.locked.Pose() {
				return storage.StateMutationOutput{}, storage.ErrForbidden
			}
			impactNow := s.cadence.now()
			if impactNow.Before(now) || impactNow.Before(claimed.impactAt) || !impactNow.Before(claimed.expiresAt) ||
				s.movement.tick.Load()-a.lastTouch >= MovementLeaseTimeout {
				return storage.StateMutationOutput{}, ErrActionNotPending
			}
			base, loadErr := a.baseStateFor(in)
			if loadErr != nil {
				return storage.StateMutationOutput{}, loadErr
			}
			observed := s.clock.Now().UTC()
			out, result, execErr := domain.ExecuteToolImpactState(ctx, base, observed, claimed.locked, claimed.held)
			if execErr != nil {
				return storage.StateMutationOutput{}, execErr
			}
			res, marshalErr := json.Marshal(result)
			if marshalErr != nil {
				return storage.StateMutationOutput{}, marshalErr
			}
			body, marshalErr := json.Marshal(CommandResponse{Revision: i.Revision() + 1, ServerTime: observed, Result: res})
			if marshalErr != nil {
				return storage.StateMutationOutput{}, marshalErr
			}
			mutOut, digest, buildErr := buildStateMutationOutput(in, out, body)
			if buildErr != nil {
				return storage.StateMutationOutput{}, buildErr
			}
			committedState = out.State
			committedSim = out.LastSimulatedAt
			committedDigest = digest
			return mutOut, nil
		})
		if err != nil {
			a.retirePending()
			if errors.Is(err, storage.ErrStaleRevision) {
				e.actor = nil
			} else if !errors.Is(err, storage.ErrActionCooldown) && !errors.Is(err, storage.ErrClockBackwards) && !errors.Is(err, storage.ErrRequestConflict) && !errors.Is(err, ErrActionNotPending) &&
				!errors.Is(err, domain.ErrInvalidAction) && !errors.Is(err, domain.ErrBagFull) && !errors.Is(err, domain.ErrCatchupRequired) && !errors.Is(err, domain.ErrClockBackwards) {
				a.suspend()
			}
			done.Err = err
			return done
		}
		a.pending = nil
		a.stop()
		if !rec.Replayed {
			a.recoveryUntil = s.cadence.now().Add(i.Recovery())
			e.publishState(l.owner, l.farm, committedState, rec.Revision, committedSim, committedDigest, true)
		} else {
			s.reconcileReceipt(e, l.owner, &rec)
		}
		done.Receipt = &rec
		return done
	}
	var candidate storage.Snapshot
	var beforeImage *storage.Snapshot
	if cap.Reason != "" {
		done.DeltaReason = cap.Reason
	}
	rec, err := s.cadence.repo.ApplyWithCooldown(ctx, l.owner, l.farm, i.ID(), i.Revision(), i.Hash(),
		storage.CooldownPolicy{Now: s.clock.Now, Recovery: i.Recovery()}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if before.OwnerID != l.owner || before.FarmID != l.farm || a.rev != before.Revision || a.pos != claimed.locked.Pose() {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			impactNow := s.cadence.now()
			if impactNow.Before(now) || impactNow.Before(claimed.impactAt) || !impactNow.Before(claimed.expiresAt) ||
				s.movement.tick.Load()-a.lastTouch >= MovementLeaseTimeout {
				return storage.Snapshot{}, nil, ErrActionNotPending
			}
			if cap.BaseViewHash != "" && cap.Release != nil {
				if before.SchemaVersion != r.UnitEconomySaveVersion {
					done.DeltaReason = "unsupported_schema"
				} else if len(before.Data) > maxDeltaCaptureImage {
					done.DeltaReason = "oversized"
				} else {
					copyBefore := before
					copyBefore.Data = bytes.Clone(before.Data)
					beforeImage = &copyBefore
				}
			}
			observed := s.clock.Now().UTC()
			next, result, err := domain.ExecuteToolImpact(ctx, fromSnapshot(before), observed, claimed.locked, claimed.held)
			if err != nil {
				return storage.Snapshot{}, nil, err
			}
			res, err := json.Marshal(result)
			if err != nil {
				return storage.Snapshot{}, nil, err
			}
			body, err := json.Marshal(CommandResponse{Revision: i.Revision() + 1, ServerTime: observed, Result: res})
			if err != nil {
				return storage.Snapshot{}, nil, err
			}
			candidate = withFarm(before, next)
			return candidate, body, nil
		})
	if err != nil {
		a.retirePending()
		if errors.Is(err, storage.ErrStaleRevision) {
			e.actor = nil
		} else if !errors.Is(err, storage.ErrActionCooldown) && !errors.Is(err, storage.ErrClockBackwards) && !errors.Is(err, storage.ErrRequestConflict) && !errors.Is(err, ErrActionNotPending) &&
			!errors.Is(err, domain.ErrInvalidAction) && !errors.Is(err, domain.ErrBagFull) && !errors.Is(err, domain.ErrCatchupRequired) && !errors.Is(err, domain.ErrClockBackwards) {
			// The database may have committed despite the returned error.
			// Suspend stale geometry; client must query receipt, not re-arm.
			a.suspend()
		}
		done.Err = err
		return done
	}
	a.pending = nil
	a.stop()
	if !rec.Replayed {
		// Recovery begins no earlier than actual successful impact commit.
		// The durable UTC policy is committed with the receipt and survives
		// restart; this monotonic deadline is at least as conservative.
		a.recoveryUntil = s.cadence.now().Add(i.Recovery())
		e.publish(candidate, rec.Revision)
		if beforeImage != nil && e.actor != nil && e.actor.lease == l && e.actor.rev == rec.Revision && rec.BaseRevision == beforeImage.Revision && rec.Revision == rec.BaseRevision+1 {
			if candidate.SchemaVersion != beforeImage.SchemaVersion {
				done.DeltaReason = "unsupported_schema"
			} else if len(candidate.Data) > maxDeltaCaptureImage {
				done.DeltaReason = "oversized"
			} else {
				candidate.Revision = rec.Revision
				candidate.Data = bytes.Clone(candidate.Data)
				done.Delta = &ActionDeltaImages{Before: *beforeImage, After: candidate, BaseViewHash: cap.BaseViewHash, ContentDigest: cap.ContentDigest}
			}
		} else if beforeImage != nil {
			done.DeltaReason = "authority_refresh_required"
		}
	} else {
		s.reconcileReceipt(e, l.owner, &rec)
	}
	done.Receipt = &rec
	return done
}
