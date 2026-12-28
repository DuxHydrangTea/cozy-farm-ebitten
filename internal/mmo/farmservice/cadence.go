package farmservice

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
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
}
type ActionCompletion struct {
	FarmID     string
	Generation uint64
	RequestID  string
	Receipt    *storage.Receipt
	Err        error // ambiguous/unavailable => retain UUID, query authoritative status
}
type pendingAction struct {
	intent                       domain.ToolIntent
	proof                        cadenceProof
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

// lookupToolReceipt goes through the durable owner/receipt/CAS transaction
// without any mutation. Stale revision can only occur AFTER receipt lookup,
// hence it proves no matching receipt; other storage errors remain unresolved.
func (s *Service) lookupToolReceipt(ctx context.Context, owner, farm string, i domain.ToolIntent, proof cadenceProof) (*storage.Receipt, bool, error) {
	var rec storage.Receipt
	var err error
	probe, supported := s.repo.(storage.PendingReceiptRepository)
	fast := proof.currentContent() && supported
	if fast {
		var absent bool
		rec, absent, err = probe.ProbePendingReceipt(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(), proof.fingerprint)
		if err == nil && absent && (rec.Replayed || rec.RequestID != "" || rec.BaseRevision != 0 || rec.Revision != 0 || len(rec.Response) != 0) {
			return nil, false, storage.ErrUnavailable
		}
		if err == nil && absent {
			return nil, false, nil
		}
	} else {
		rec, err = s.repo.Apply(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(), func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if proof.valid() && !proof.matches(before) {
				return storage.Snapshot{}, nil, storage.ErrRepresentationDrift
			}
			return storage.Snapshot{}, nil, errProbeOnly
		})
	}
	if !fast && errors.Is(err, errProbeOnly) {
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

// ArmAction is an ephemeral reservation. The no-op ApplyWithCooldown checks
// receipt/replay/CAS and persisted cooldown before creating a new pending
// action, but deliberately returns a sentinel so no resource/revision writes
// or durable cooldown can occur until impact.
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
	var proof cadenceProof
	_, proofSupported := s.repo.(storage.PendingReceiptRepository)
	now := s.cadence.now()
	var existing bool
	rec, err := s.cadence.repo.ApplyWithCooldown(ctx, owner, farm, i.ID(), i.Revision(), i.Hash(),
		storage.CooldownPolicy{Now: s.clock.Now, Recovery: i.Recovery()}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			reject := func(err error) (storage.Snapshot, []byte, error) { return storage.Snapshot{}, nil, err }
			if before.OwnerID != owner || before.FarmID != farm {
				return reject(storage.ErrForbidden)
			}
			if !samePrincipal(lease, owner, farm, session) || !e.matches(lease, s.movement.tick.Load()) {
				return reject(storage.ErrForbidden)
			}
			a := e.actor
			if a.suspended || a.rev != before.Revision {
				return reject(storage.ErrStaleRevision)
			}
			// Capture monotonic time after the durable owner/revision gate.
			now = s.cadence.now()
			if err := a.observeCadence(now); err != nil {
				return reject(err)
			}
			if retired, err := a.retiredStatus(i); err != nil {
				return reject(err)
			} else if retired {
				return reject(ErrActionNotPending)
			}
			if a.pending != nil {
				if a.pending.intent.ID() == i.ID() && !sameIntent(a.pending.intent, i) {
					return reject(storage.ErrRequestConflict)
				}
				if !sameIntent(a.pending.intent, i) {
					return reject(ErrActionBusy)
				}
				// An existing pending reservation cannot be upgraded or rebound.
				if a.pending.proof.valid() && !a.pending.proof.matches(before) {
					return reject(storage.ErrRepresentationDrift)
				}
				existing = true
				return reject(errProbeOnly)
			}
			if !a.hasTombstoneRoom() {
				return reject(ErrActionLeaseExhausted)
			}
			if now.Before(a.recoveryUntil) {
				return reject(&storage.ActionCooldownError{RetryAt: s.clock.Now().UTC().Add(a.recoveryUntil.Sub(now))})
			}
			var err error
			view := a.view
			if proofSupported {
				view, proof, err = verifyArmView(a, before)
				if err != nil {
					return reject(err)
				}
			}
			locked, err = domain.LockTool(view, a.pos, i)
			if err != nil {
				return reject(err)
			}
			return reject(errProbeOnly)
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
			if proof.valid() && !proof.currentContent() {
				dropCadenceActor(e, lease)
				return ActionOutcome{}, storage.ErrRepresentationDrift
			}
			a.stop()
			a.pending = &pendingAction{intent: i, locked: locked, lease: lease, armedAt: now, expiresAt: now.Add(MaxToolArmTime), proof: proof}
			if proof.valid() {
				a.viewProof = proof
				a.viewProjected = true
			}
		} else if a.pending.proof.valid() && !a.pending.proof.currentContent() {
			dropCadenceActor(e, lease)
			return ActionOutcome{}, storage.ErrRepresentationDrift
		}
		return s.ack(i, pendingPhase(a.pending), a.lease.generation, a.pending, now), nil
	}
	if err != nil {
		if errors.Is(err, storage.ErrRepresentationDrift) && samePrincipal(lease, owner, farm, session) {
			dropCadenceActor(e, lease)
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
	// Eligibility is read-only and under the farm lock. A receipt remains
	// account-scoped: old/cross-session leases still use the full old path.
	proof := liveCadenceProof(e.actor, lease, owner, farm, session, i, s.movement.tick.Load())
	rec, stale, err := s.lookupToolReceipt(ctx, owner, farm, i, proof)
	if err != nil {
		if proof.valid() && errors.Is(err, storage.ErrRepresentationDrift) {
			dropCadenceActor(e, lease)
		}
		return ActionOutcome{}, err
	}
	if rec != nil {
		s.reconcileReceipt(e, owner, rec)
		return receiptOutcome(*rec), nil
	}
	if proof.valid() {
		if err = ctx.Err(); err != nil {
			return ActionOutcome{}, err
		}
		if !stale && !proof.currentContent() {
			dropCadenceActor(e, lease)
			return ActionOutcome{}, storage.ErrRepresentationDrift
		}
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
	if !s.CadenceEnabled() || limit <= 0 {
		return nil
	}
	limit = min(limit, MaxDueToolsPerRun)
	var out []ActionCompletion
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
		ran := false
		err = s.cadence.gate(ctx, l.owner, l.farm, l.session, func() error {
			if ran {
				return storage.ErrInvalid
			}
			ran = true
			completion = s.commitDueAction(ctx, l, i, p)
			if completion != nil {
				return completion.Err
			}
			return nil
		})
		if completion != nil {
			out = append(out, *completion)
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
			out = append(out, ActionCompletion{farm, l.generation, i.ID(), nil, err})
		}
	}
	return out
}
func (s *Service) commitDueAction(ctx context.Context, l MovementLease, i domain.ToolIntent, claimed *pendingAction) *ActionCompletion {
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
	done := &ActionCompletion{FarmID: l.farm, Generation: l.generation, RequestID: i.ID()}
	if a.rev != i.Revision() || a.pos != claimed.locked.Pose() {
		a.retirePending()
		done.Err = storage.ErrStaleRevision
		return done
	}
	var candidate storage.Snapshot
	rec, err := s.cadence.repo.ApplyWithCooldown(ctx, l.owner, l.farm, i.ID(), i.Revision(), i.Hash(),
		storage.CooldownPolicy{Now: s.clock.Now, Recovery: i.Recovery()}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if before.OwnerID != l.owner || before.FarmID != l.farm || a.rev != before.Revision || a.pos != claimed.locked.Pose() {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			if claimed.proof.valid() && !claimed.proof.matches(before) {
				return storage.Snapshot{}, nil, storage.ErrRepresentationDrift
			}
			impactNow := s.cadence.now()
			if impactNow.Before(now) || impactNow.Before(claimed.impactAt) || !impactNow.Before(claimed.expiresAt) ||
				s.movement.tick.Load()-a.lastTouch >= MovementLeaseTimeout {
				return storage.Snapshot{}, nil, ErrActionNotPending
			}
			observed := s.clock.Now().UTC()
			next, result, err := domain.ExecuteToolImpact(ctx, fromSnapshot(before), observed, claimed.locked, claimed.held)
			if err != nil {
				return storage.Snapshot{}, nil, err
			}
			if claimed.proof.valid() && !claimed.proof.currentContent() {
				return storage.Snapshot{}, nil, storage.ErrRepresentationDrift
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
		if errors.Is(err, storage.ErrStaleRevision) || errors.Is(err, storage.ErrRepresentationDrift) {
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
	} else {
		s.reconcileReceipt(e, l.owner, &rec)
	}
	done.Receipt = &rec
	return done
}
