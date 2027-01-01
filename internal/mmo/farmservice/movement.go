// The farm movement runtime owns trusted RAM poses, with one serialized
// mutation lane per farm. Transport supplies authenticated IDs and only
// direction/sequence inputs; there is no client coordinate API.
package farmservice

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	MovementTickHz          = 20
	MovementSnapshotHz      = 10
	MovementStepPixels      = 105.0 / MovementTickHz
	MovementInputTimeout    = 2 * MovementTickHz
	MovementLeaseTimeout    = 30 * MovementTickHz
	MovementCheckpointTicks = 28 * MovementTickHz // 2s healthy IO headroom before 30s target
	MaxMovementFarms        = 1024
	internalPosePrefix      = "__server_pose:"
)

// MovementLease is an opaque server-side connection capability, not a
// client-provided identity or generation. Keep it in the WS handler.
type MovementLease struct {
	owner, farm, session string
	generation           uint64
}
type FarmPose struct {
	Type       string                `json:"type"`
	Generation uint64                `json:"generation"`
	AckSeq     uint64                `json:"ack_seq"`
	Revision   int64                 `json:"revision"`
	ServerTick uint64                `json:"server_tick"`
	X          float64               `json:"x"`
	Y          float64               `json:"y"`
	Facing     protocol.Direction    `json:"facing"`
	Moving     bool                  `json:"moving"`
	Prediction protocol.MovementSelf `json:"-"`
}

// The farm ID is routing metadata, not serialized into the WS farm_pose.
type MovementEvent struct {
	FarmID string
	Pose   FarmPose
}
type movementActor struct {
	lease                                 MovementLease
	view                                  *r.State // decoded, validated and exclusively owned collision view
	pos                                   world.Vec
	rev                                   int64
	lastSim                               time.Time
	coreDigest                            [32]byte
	relational                            bool
	direction, facing                     protocol.Direction
	seq, lastInput, lastTouch, dirtySince uint64
	openedTick                            uint64 // the generation's immutable zero-step anchor
	lastInputWasMove                      bool   // explicit Stop stays idle; forced stop does not erase movement timeout
	moving, expired, suspended            bool
	pending                               *pendingAction
	retired                               map[string][32]byte
	recoveryUntil, cadenceLast            time.Time
	poseOnlyFromRev                       int64
	prediction                            protocol.MovementSelf
}

func (a *movementActor) pose(tick uint64) FarmPose {
	self := a.prediction
	self.Generation = a.lease.generation
	self.AcceptedSeq = a.seq
	return FarmPose{"farm_pose", a.lease.generation, a.seq, a.rev, tick, a.pos.X, a.pos.Y, a.facing, a.moving, self}
}

// recordPredictionStep runs only after the actual server-owned step, under
// the movement entry lock. Never treat accepted input as movement.
func (a *movementActor) recordPredictionStep(tick uint64, gate protocol.MovementGate) {
	prev := a.prediction
	if a.suspended {
		gate = protocol.MovementSuspended
	} else if gate == protocol.MovementReady && a.lastInputWasMove && tick-a.lastInput >= MovementInputTimeout {
		gate = protocol.MovementTimeout
	}
	if gate == protocol.MovementReady && a.direction != protocol.DirectionStop && !a.moving {
		gate = protocol.MovementBlocked
	}
	since := prev.EffectiveSinceTick
	if prev.ActorStep == 0 || prev.ProcessedSeq != a.seq || prev.EffectiveDirection != a.direction || prev.Gate != gate {
		since = tick
	}
	a.prediction = protocol.MovementSelf{Generation: a.lease.generation, AcceptedSeq: a.seq, ProcessedSeq: a.seq, ProcessedTick: tick, ActorStep: prev.ActorStep + 1, EffectiveDirection: a.direction, EffectiveSinceTick: since, Gate: gate, PoseOnlyFromRevision: a.poseOnlyFromRev}
}
func (a *movementActor) stop() { a.direction = protocol.DirectionStop; a.moving = false }

// An ambiguous storage failure may have committed geometry despite the
// returned error. Stop movement until a verified read or commit reconciles.
func (a *movementActor) suspend()    { a.stop(); a.suspended = true }
func (a *movementActor) dirty() bool { return a.pos != a.view.Player }

type movementEntry struct {
	mu    sync.Mutex
	actor *movementActor
	// registry fields only accessed under registry.mu. keep mirrors actor!=nil
	// on the last release, so unsuccessful TryLock can retire an idle entry.
	refs int
	keep bool
}
type movementRegistry struct {
	tickMu           sync.Mutex
	mu               sync.Mutex
	entries          map[string]*movementEntry
	tick, generation atomic.Uint64
}

func newMovementRegistry() *movementRegistry {
	return &movementRegistry{entries: make(map[string]*movementEntry)}
}
func (m *movementRegistry) acquire(id string, create, try bool) (*movementEntry, error) {
	if id == "" {
		return nil, storage.ErrInvalid
	}
	m.mu.Lock()
	e := m.entries[id]
	if e == nil {
		if !create {
			m.mu.Unlock()
			return nil, storage.ErrNotFound
		}
		if len(m.entries) >= MaxMovementFarms {
			m.mu.Unlock()
			return nil, storage.ErrUnavailable
		}
		e = &movementEntry{}
		m.entries[id] = e
	}
	e.refs++
	m.mu.Unlock()
	if try {
		if !e.mu.TryLock() {
			m.mu.Lock()
			e.refs--
			if e.refs == 0 && !e.keep {
				delete(m.entries, id)
			}
			m.mu.Unlock()
			return nil, storage.ErrUnavailable
		}
	} else {
		e.mu.Lock()
	}
	return e, nil
}
func (m *movementRegistry) release(id string, e *movementEntry) {
	m.mu.Lock()
	e.keep = e.actor != nil
	e.refs--
	if e.refs == 0 && !e.keep {
		delete(m.entries, id)
	}
	m.mu.Unlock()
	e.mu.Unlock()
}
func (m *movementRegistry) ids() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.entries))
	for id := range m.entries {
		ids = append(ids, id)
	}
	return ids
}
func nextCounter(c *atomic.Uint64) (uint64, bool) {
	for {
		n := c.Load()
		if n >= math.MaxUint64-MovementLeaseTimeout {
			return n, false
		}
		if c.CompareAndSwap(n, n+1) {
			return n + 1, true
		}
	}
}
func validDirection(d protocol.Direction) bool {
	return d.IsValid()
}
func (a *movementActor) step(tick uint64) {
	if tick-a.lastTouch >= MovementLeaseTimeout {
		a.expired = true
		a.stop()
		return
	}
	if a.suspended || tick-a.lastInput >= MovementInputTimeout {
		a.stop()
	}
	a.moving = false
	if a.direction.IsMoving() {
		a.facing = a.direction
		dx, dy := a.direction.StepDelta(MovementStepPixels)
		if next, moved := r.StepMMOAxisSeparated(a.pos, dx, dy, a.view.FarmSweepClear); moved {
			a.pos = next
			a.moving = true
			if a.dirtySince == 0 {
				a.dirtySince = tick
			}
		}
	}
	if !a.dirty() {
		a.dirtySince = 0
	}
}
func (e *movementEntry) matches(l MovementLease, tick uint64) bool {
	if e.actor == nil || l.generation == 0 || e.actor.lease != l {
		return false
	}
	if tick-e.actor.lastTouch >= MovementLeaseTimeout {
		e.actor.expired = true
		e.actor.stop()
	}
	return !e.actor.expired
}

// Reconcile the projection only from a known committed transaction. Never
// publish the candidate after an error or replay. Decode failure revokes
// movement rather than continuing with stale geometry.
func (e *movementEntry) publish(snap storage.Snapshot, rev int64) {
	if e.actor == nil {
		return
	}
	a := e.actor
	if a.lease.owner != snap.OwnerID || a.lease.farm != snap.FarmID {
		e.actor = nil
		return
	}
	v, err := domain.Decode(fromSnapshot(snap))
	if err != nil || v.InTown() || v.InInterior() || !v.FarmSweepClear(v.Player, v.Player) {
		e.actor = nil
		return
	}
	if a.rev != rev {
		a.retirePending()
	}
	a.view = v
	a.pos = v.Player
	a.rev = rev
	a.lastSim = snap.LastSimulatedAt.UTC()
	a.coreDigest = [32]byte{}
	a.relational = false
	a.poseOnlyFromRev = 0
	a.dirtySince = 0
	a.moving = false
	a.suspended = false
}

// OpenMovement loads the committed owned farm and replaces any prior lease.
// If handing off an existing live pose, checkpoint it before replacing the
// connection. Failure leaves the current lease intact (except stale CAS,
// which invalidates the unsafe projection). A cached farm must never spawn
// at a client-selected coordinate.
func (s *Service) OpenMovement(ctx context.Context, owner, farm, session string) (MovementLease, FarmPose, error) {
	if owner == "" || session == "" {
		return MovementLease{}, FarmPose{}, storage.ErrUnauthenticated
	}
	e, err := s.movement.acquire(farm, true, false)
	if err != nil {
		return MovementLease{}, FarmPose{}, err
	}
	defer s.movement.release(farm, e)
	if sr, ok := asStructuredRepo(s.repo); ok {
		initialRec, readErr := sr.ReadFarmState(ctx, owner, farm)
		if readErr != nil {
			return MovementLease{}, FarmPose{}, readErr
		}
		if initialRec.OwnerID != owner || initialRec.FarmID != farm {
			return MovementLease{}, FarmPose{}, storage.ErrForbidden
		}
		var recoveryUntil, cadenceLast time.Time
		if e.actor != nil {
			if e.actor.lease.owner != owner {
				return MovementLease{}, FarmPose{}, storage.ErrForbidden
			}
			e.actor.retirePending()
			recoveryUntil, cadenceLast = e.actor.recoveryUntil, e.actor.cadenceLast
			if e.actor.rev != initialRec.Revision {
				e.actor = nil
			} else if e.actor.dirty() {
				if err = s.checkpointLocked(ctx, e); err != nil {
					return MovementLease{}, FarmPose{}, err
				}
			}
		}
		read, rec, syncErr := s.readStateLockedAt(ctx, sr, owner, farm, e, s.clock.Now().UTC(), false, 0, nil)
		if syncErr != nil {
			return MovementLease{}, FarmPose{}, syncErr
		}
		v := rec.State
		if v == nil {
			var decErr error
			v, decErr = domain.Decode(fromSnapshot(read.Snapshot))
			if decErr != nil {
				return MovementLease{}, FarmPose{}, decErr
			}
		}
		if v.InTown() || v.InInterior() || !v.FarmSweepClear(v.Player, v.Player) {
			return MovementLease{}, FarmPose{}, domain.ErrInvalidAction
		}
		generation, okGen := nextCounter(&s.movement.generation)
		if !okGen {
			return MovementLease{}, FarmPose{}, storage.ErrUnavailable
		}
		if s.CadenceEnabled() {
			due, dueErr := s.cadence.repo.NextActionNotBefore(ctx, owner, farm)
			if dueErr != nil {
				return MovementLease{}, FarmPose{}, dueErr
			}
			now := s.cadence.now()
			if now.IsZero() || !cadenceLast.IsZero() && now.Before(cadenceLast) {
				return MovementLease{}, FarmPose{}, storage.ErrClockBackwards
			}
			cadenceLast = now
			if remaining := due.Sub(s.clock.Now().UTC()); remaining > 0 {
				candidate := now.Add(remaining)
				if candidate.After(recoveryUntil) {
					recoveryUntil = candidate
				}
			}
		}
		tick := s.movement.tick.Load()
		l := MovementLease{owner, farm, session, generation}
		initialGate := protocol.MovementReady
		if !recoveryUntil.IsZero() && cadenceLast.Before(recoveryUntil) {
			initialGate = protocol.MovementBusy
		}
		e.actor = &movementActor{
			lease: l, view: v, pos: v.Player, rev: read.Snapshot.Revision,
			lastSim: read.Snapshot.LastSimulatedAt.UTC(), coreDigest: rec.CoreDigest, relational: rec.Relational,
			direction: protocol.DirectionStop, facing: protocol.DirectionDown,
			lastTouch: tick, lastInput: tick, recoveryUntil: recoveryUntil, cadenceLast: cadenceLast,
			prediction: protocol.MovementSelf{Generation: generation, EffectiveDirection: protocol.DirectionStop, Gate: initialGate},
		}
		return l, e.actor.pose(tick), nil
	}
	// Check ownership before a previous actor can be touched.
	snap, err := s.repo.GetFarm(ctx, owner, farm)
	if err != nil {
		return MovementLease{}, FarmPose{}, err
	}
	if snap.OwnerID != owner || snap.FarmID != farm {
		return MovementLease{}, FarmPose{}, storage.ErrForbidden
	}
	var recoveryUntil, cadenceLast time.Time
	if e.actor != nil {
		if e.actor.lease.owner != owner {
			return MovementLease{}, FarmPose{}, storage.ErrForbidden
		}
		e.actor.retirePending()
		recoveryUntil, cadenceLast = e.actor.recoveryUntil, e.actor.cadenceLast
		if e.actor.rev != snap.Revision {
			e.actor = nil
		} else if e.actor.dirty() {
			if err = s.checkpointLocked(ctx, e); err != nil {
				return MovementLease{}, FarmPose{}, err
			}
		}
	}
	read, err := s.readLocked(ctx, owner, farm, e)
	if err != nil {
		return MovementLease{}, FarmPose{}, err
	}
	v, err := domain.Decode(fromSnapshot(read.Snapshot))
	if err != nil {
		return MovementLease{}, FarmPose{}, err
	}
	if v.InTown() || v.InInterior() || !v.FarmSweepClear(v.Player, v.Player) {
		return MovementLease{}, FarmPose{}, domain.ErrInvalidAction
	}
	generation, ok := nextCounter(&s.movement.generation)
	if !ok {
		return MovementLease{}, FarmPose{}, storage.ErrUnavailable
	}

	if s.CadenceEnabled() {
		// Preserve durable recovery across process/socket restarts. The
		// next arm/impact also rechecks the deadline under the DB row lock.
		due, err := s.cadence.repo.NextActionNotBefore(ctx, owner, farm)
		if err != nil {
			return MovementLease{}, FarmPose{}, err
		}
		now := s.cadence.now()
		if now.IsZero() || !cadenceLast.IsZero() && now.Before(cadenceLast) {
			return MovementLease{}, FarmPose{}, storage.ErrClockBackwards
		}
		cadenceLast = now
		if remaining := due.Sub(s.clock.Now().UTC()); remaining > 0 {
			candidate := now.Add(remaining)
			if candidate.After(recoveryUntil) {
				recoveryUntil = candidate
			}
		}
	}
	tick := s.movement.tick.Load()
	l := MovementLease{owner, farm, session, generation}
	initialGate := protocol.MovementReady
	if !recoveryUntil.IsZero() && cadenceLast.Before(recoveryUntil) {
		initialGate = protocol.MovementBusy
	}
	e.actor = &movementActor{lease: l, view: v, pos: v.Player, rev: read.Snapshot.Revision, direction: protocol.DirectionStop, facing: protocol.DirectionDown, lastTouch: tick, lastInput: tick, openedTick: tick, recoveryUntil: recoveryUntil, cadenceLast: cadenceLast,
		prediction: protocol.MovementSelf{Generation: generation, EffectiveDirection: protocol.DirectionStop, Gate: initialGate}}
	return l, e.actor.pose(tick), nil
}

// MoveInput authenticates the exact current lease; network packet rate does
// not determine speed. New direction replaces the previous input, never
// accrues displacement. Repeated/out-of-order sequence does not refresh it.
func (s *Service) MoveInput(l MovementLease, seq uint64, d protocol.Direction) error {
	return s.MoveInputBeforeMotion(l, seq, d, nil)
}

// MoveInputBeforeMotion invokes the local account-gated cancellation only
// for an accepted fresh non-stop input, before direction mutation.
func (s *Service) MoveInputBeforeMotion(l MovementLease, seq uint64, d protocol.Direction, before func()) error {
	if seq == 0 || !validDirection(d) {
		return storage.ErrInvalid
	}
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return storage.ErrUnauthenticated
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return storage.ErrUnauthenticated
	}
	a := e.actor
	if a.suspended {
		return storage.ErrUnavailable
	}
	if seq <= a.seq {
		return nil
	}
	if d != protocol.DirectionStop && before != nil {
		before()
	}
	a.seq = seq
	tick := s.movement.tick.Load()
	a.lastTouch = tick
	a.lastInput = tick
	a.lastInputWasMove = d != protocol.DirectionStop
	if s.CadenceEnabled() {
		now := s.cadence.now()
		if err := a.observeCadence(now); err != nil {
			return err
		}
		if a.pending != nil && d != protocol.DirectionStop && (a.pending.impactAt.IsZero() || now.Before(a.pending.impactAt)) {
			a.retirePending()
		}
		if a.busyAt(now) {
			a.stop()
			return nil
		}
	}
	a.direction = d
	if d == protocol.DirectionStop {
		a.stop()
	}
	return nil
}

// TouchMovement is for authenticated transport ping/pong, not client
// movement. It cannot extend the direction input timeout.
func (s *Service) TouchMovement(l MovementLease) error {
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return storage.ErrUnauthenticated
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return storage.ErrUnauthenticated
	}
	e.actor.lastTouch = s.movement.tick.Load()
	return nil
}

// TickMovement is called by a single server-owned 20 Hz ticker. TryLock
// prevents slow SQL or a blocked farm from stalling every other actor. A
// missed tick is never replayed as a displacement burst. No DB I/O here.
func (s *Service) TickMovement() []MovementEvent {
	// Only one tick may execute. A competing scheduler call is discarded
	// rather than accumulating movement time or replaying old ticks.
	if !s.movement.tickMu.TryLock() {
		return nil
	}
	defer s.movement.tickMu.Unlock()
	tick, ok := nextCounter(&s.movement.tick)
	if !ok {
		return nil
	}
	return s.tickMovementActors(tick)
}

// tickMovementActors scans the farm registry for one published scheduler
// tick. Caller holds tickMu for the whole scan.
func (s *Service) tickMovementActors(tick uint64) []MovementEvent {
	var events []MovementEvent
	for _, farm := range s.movement.ids() {
		e, err := s.movement.acquire(farm, false, true)
		if err != nil {
			continue
		}
		// An open can publish its zero-step anchor after the global counter
		// advanced but before this scan acquires the farm. Never simulate
		// a tick at or before that new generation's anchor. Existing farms
		// still step; the next real tick starts this actor normally.
		if a := e.actor; a != nil && !a.expired && tick > a.openedTick {
			gate := protocol.MovementReady
			if s.CadenceEnabled() {
				now := s.cadence.now()
				if a.observeCadence(now) != nil || a.busyAt(now) {
					a.stop()
					gate = protocol.MovementBusy
				}
			}
			a.step(tick)
			if !a.expired {
				a.recordPredictionStep(tick, gate)
			}
			if a.expired {
				a.retirePending()
			}
			if !a.expired && tick%(MovementTickHz/MovementSnapshotHz) == 0 {
				events = append(events, MovementEvent{farm, a.pose(tick)})
			}
		}
		s.movement.release(farm, e)
	}
	return events
}

// checkpointLocked commits the actual server pose under current revision.
// Idempotency namespace is internal. A stale projection is revoked; an
// uncertain commit never publishes an uncommitted pose. The next verified
// read/reconnect will reconcile against the database.
func (s *Service) checkpointLocked(ctx context.Context, e *movementEntry) error {
	a := e.actor
	if a == nil || !a.dirty() {
		return nil
	}
	if a.rev == math.MaxInt64 {
		e.actor = nil
		return storage.ErrInvalid
	}
	tick := s.movement.tick.Load()
	id := fmt.Sprintf("%s%d:%d:%d", internalPosePrefix, a.rev, a.lease.generation, tick)
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s:%x:%x", id, math.Float64bits(a.pos.X), math.Float64bits(a.pos.Y))))
	if sr, ok := asStructuredRepo(s.repo); ok {
		prevRev, prevSim := a.rev, a.lastSim
		var committedState *r.State
		var committedSim time.Time
		var committedDigest [32]byte
		var poseOnly bool
		rec, err := sr.ApplyFarmState(ctx, a.lease.owner, a.lease.farm, id, a.rev, hash, nil, func(in storage.StateMutatorInput) (storage.StateMutationOutput, error) {
			if in.Meta.OwnerID != a.lease.owner || in.Meta.FarmID != a.lease.farm {
				return storage.StateMutationOutput{}, storage.ErrForbidden
			}
			base, loadErr := a.baseStateFor(in)
			if loadErr != nil {
				return storage.StateMutationOutput{}, loadErr
			}
			out, poseErr := domain.CheckpointPoseState(ctx, base, a.pos)
			if poseErr != nil {
				return storage.StateMutationOutput{}, poseErr
			}
			mutOut, digest, buildErr := buildStateMutationOutput(in, out, []byte(`{"checkpointed":true}`))
			if buildErr != nil {
				return storage.StateMutationOutput{}, buildErr
			}
			poseOnly = !out.WriteCore && !out.Dirty.HasTileMutations() && !out.Dirty.HasObjectMutations()
			committedState = out.State
			committedSim = out.LastSimulatedAt
			committedDigest = digest
			return mutOut, nil
		})
		if err != nil {
			if errors.Is(err, storage.ErrStaleRevision) || errors.Is(err, storage.ErrRequestConflict) {
				e.actor = nil
			} else {
				a.suspend()
			}
			return err
		}
		if rec.Replayed {
			e.actor = nil
			return storage.ErrStaleRevision
		}
		e.publishState(a.lease.owner, a.lease.farm, committedState, rec.Revision, committedSim, committedDigest, true)
		if e.actor == a && poseOnly && prevRev >= 0 && rec.Revision == prevRev+1 && committedSim.Equal(prevSim) {
			a.poseOnlyFromRev = prevRev
		}
		return nil
	}
	prevRev, prevSim := a.rev, a.lastSim
	prevNodes := slices.Clone(a.view.ResourceNodeDeltas)
	var candidate storage.Snapshot
	rec, err := s.repo.Apply(ctx, a.lease.owner, a.lease.farm, id, a.rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		if before.OwnerID != a.lease.owner || before.FarmID != a.lease.farm {
			return storage.Snapshot{}, nil, storage.ErrForbidden
		}
		f, err := domain.CheckpointPose(ctx, fromSnapshot(before), a.pos)
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		candidate = withFarm(before, f)
		return candidate, []byte(`{"checkpointed":true}`), nil
	})
	if err != nil {
		if errors.Is(err, storage.ErrStaleRevision) || errors.Is(err, storage.ErrRequestConflict) {
			e.actor = nil
		} else {
			a.suspend()
		}
		return err
	}
	if rec.Replayed {
		e.actor = nil
		return storage.ErrStaleRevision
	}
	e.publish(candidate, rec.Revision)
	if e.actor == a && prevRev >= 0 && rec.Revision == prevRev+1 && a.lastSim.Equal(prevSim) && slices.Equal(prevNodes, a.view.ResourceNodeDeltas) {
		a.poseOnlyFromRev = prevRev
	}
	return nil
}

// CheckpointMovement is called by a separate bounded periodic server worker,
// not from TickMovement. Dirty poses become due at 28s; expired actors are
// retired only after any dirty pose commits. Errors can be retried by caller.
func (s *Service) CheckpointMovement(ctx context.Context) (int, error) {
	var joined error
	count := 0
	for _, farm := range s.movement.ids() {
		if err := ctx.Err(); err != nil {
			return count, errors.Join(joined, err)
		}
		e, err := s.movement.acquire(farm, false, true)
		if err != nil {
			continue
		}
		if a := e.actor; a != nil {
			if s.CadenceEnabled() {
				_ = a.observeCadence(s.cadence.now())
				if a.expired {
					a.retirePending()
				}
			}
			tick := s.movement.tick.Load()
			if a.pending == nil && a.dirty() && (a.expired || a.dirtySince != 0 && tick-a.dirtySince >= MovementCheckpointTicks) {
				if err = s.checkpointLocked(ctx, e); err != nil {
					joined = errors.Join(joined, err)
				} else {
					count++
				}
			}
			if e.actor != nil && e.actor.expired && !e.actor.dirty() {
				e.actor = nil
			}
		}
		s.movement.release(farm, e)
	}
	return count, joined
}

// CloseMovement checkpoints and revokes only the matching lease. A replaced
// socket cannot close its successor. Failed commits leave no active input;
// retry/checkpoint worker can finish its dirty pose.
func (s *Service) CloseMovement(ctx context.Context, l MovementLease) error {
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return storage.ErrUnauthenticated
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return storage.ErrUnauthenticated
	}
	e.actor.retirePending()
	e.actor.stop()
	e.actor.expired = true
	if err = s.checkpointLocked(ctx, e); err != nil {
		return err
	}
	e.actor = nil
	return nil
}

// CancelMovementSession is invoked on authenticated logout/revocation, or
// an authorized mode transition. It cannot evict a newer session. SQL
// failure leaves expired dirty state for the checkpoint worker.
func (s *Service) CancelMovementSession(ctx context.Context, owner, farm, session string) error {
	e, err := s.movement.acquire(farm, false, false)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.movement.release(farm, e)
	if e.actor == nil || e.actor.lease.owner != owner || e.actor.lease.session != session {
		return nil
	}
	e.actor.retirePending()
	e.actor.stop()
	e.actor.expired = true
	if err = s.checkpointLocked(ctx, e); err != nil {
		return err
	}
	e.actor = nil
	return nil
}

// MovementPose is a current server-owned pose for the exact live lease.
func (s *Service) MovementPose(l MovementLease) (FarmPose, error) {
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return FarmPose{}, storage.ErrUnauthenticated
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return FarmPose{}, storage.ErrUnauthenticated
	}
	return e.actor.pose(s.movement.tick.Load()), nil
}

// ExitFarmAtPortal verifies the current authoritative pose with River's
// actual portal reach/route rules, checkpoints and revokes the lease under
// the same farm lock. The transport must additionally serialize farm/town
// mode admission across account sessions; this method does not join a room.
func (s *Service) ExitFarmAtPortal(ctx context.Context, l MovementLease) error {
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		return storage.ErrUnauthenticated
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return storage.ErrUnauthenticated
	}
	// NearTravel is pure. A local value projection avoids mutating cached
	// geometry or allowing the old checkpoint pose to substitute for RAM.
	preview := *e.actor.view
	preview.Player = e.actor.pos
	if !preview.NearTravel() {
		return domain.ErrInvalidAction
	}
	// With a clean pose there would otherwise be no CAS checkpoint.
	// Verify the current owned revision before releasing the lease.
	if !e.actor.dirty() {
		snap, err := s.repo.GetFarm(ctx, l.owner, l.farm)
		if err != nil {
			return err
		}
		if snap.OwnerID != l.owner || snap.FarmID != l.farm {
			return storage.ErrForbidden
		}
		if snap.Revision != e.actor.rev {
			e.actor = nil
			return storage.ErrStaleRevision
		}
	}
	e.actor.retirePending()
	e.actor.stop()
	if err = s.checkpointLocked(ctx, e); err != nil {
		return err
	}
	if e.actor == nil || !e.actor.view.NearTravel() {
		return domain.ErrInvalidAction
	}
	e.actor = nil
	return nil
}
