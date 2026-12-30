// Package farmservice connects the authoritative River domain to the
// repository. A server handler must supply identity from its verified session,
// never from a user-provided owner ID or raw snapshot.
package farmservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	internalSyncPrefix = "__server_sync:"
	maxReadSyncSteps   = 8 // one request can commit at most four days; retry to continue
)

type Service struct {
	repo     storage.FarmRepository
	clock    realtime.ClockSource
	movement *movementRegistry
	cadence  *cadenceRuntime
	views    *viewMemo
}

func New(repo storage.FarmRepository, clock realtime.ClockSource) (*Service, error) {
	return newWithGeneration(repo, clock, rand.Reader)
}

// Every farm movement service (including pre-cadence handlers) needs an
// opaque restart-distinct generation. Do not expose a deterministic fallback.
func newWithGeneration(repo storage.FarmRepository, clock realtime.ClockSource, entropy io.Reader) (*Service, error) {
	if repo == nil || clock == nil || entropy == nil {
		return nil, storage.ErrInvalid
	}
	var seed [8]byte
	if _, err := io.ReadFull(entropy, seed[:]); err != nil {
		return nil, storage.ErrUnavailable
	}
	start := binary.BigEndian.Uint64(seed[:]) >> 1
	if start == 0 {
		return nil, storage.ErrUnavailable
	}
	movement := newMovementRegistry()
	movement.generation.Store(start)
	return &Service{repo: repo, clock: clock, movement: movement, views: newViewMemo(viewCapacity)}, nil
}

func fromSnapshot(s storage.Snapshot) domain.Farm {
	return domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data}
}
func withFarm(s storage.Snapshot, f domain.Farm) storage.Snapshot {
	s.SchemaVersion = f.SchemaVersion
	s.LastSimulatedAt = f.LastSimulatedAt
	s.Data = f.Data
	return s
}

// Starter creates the initial farm for server-generated identity. The auth
// handler publishes it with the account in CreateAccountAndFarm.
func (s *Service) Starter(ctx context.Context, ownerID, farmID string) (storage.Snapshot, error) {
	if ownerID == "" || farmID == "" {
		return storage.Snapshot{}, storage.ErrInvalid
	}
	f, err := domain.NewFarm(ctx, s.clock.Now().UTC())
	if err != nil {
		return storage.Snapshot{}, err
	}
	return withFarm(storage.Snapshot{OwnerID: ownerID, FarmID: farmID}, f), nil
}

type ReadResult struct {
	Snapshot   storage.Snapshot
	ServerTime time.Time
	// RemainingMinutes is zero for a usable snapshot. Nonzero with
	// ErrCatchupRequired means successful bounded commits were made; retry GET.
	RemainingMinutes int
	Unchanged        bool
	ViewToken        string
	proof            *viewProof
}

// Read reconciles a farm against a pinned server observation, in separate
// atomic repository transactions. It never publishes uncommitted progress.
// Merely re-reading within an already-settled minute does not create a
// database write/revision bump. Durable commands persist exact subminutes.
func (s *Service) Read(ctx context.Context, ownerID, farmID string) (ReadResult, error) {
	return s.ReadBeforeSync(ctx, ownerID, farmID, nil)
}

// ReadBeforeSync invokes the server account-gated cancellation hook only on a
// new owned sync mutation, not an ordinary read or replay.
func (s *Service) ReadBeforeSync(ctx context.Context, ownerID, farmID string, beforeSync func()) (ReadResult, error) {
	e, err := s.movement.acquire(farmID, true, false)
	if err != nil {
		return ReadResult{}, err
	}
	defer s.movement.release(farmID, e)
	return s.readLocked(ctx, ownerID, farmID, e, beforeSync)
}

func (s *Service) readLocked(ctx context.Context, ownerID, farmID string, e *movementEntry, beforeSync ...func()) (ReadResult, error) {
	return s.readLockedAt(ctx, ownerID, farmID, e, s.clock.Now().UTC(), 0, nil, beforeSync...)
}

func (s *Service) readLockedAt(ctx context.Context, ownerID, farmID string, e *movementEntry, observed time.Time, projection uint32, known *viewKey, beforeSync ...func()) (ReadResult, error) {
	if sr, ok := asStructuredRepo(s.repo); ok {
		res, _, err := s.readStateLockedAt(ctx, sr, ownerID, farmID, e, observed, true, projection, known, beforeSync...)
		return res, err
	}
	return s.readLockedAtLegacy(ctx, ownerID, farmID, e, observed, projection, known, beforeSync...)
}

func (s *Service) readLockedAtLegacy(ctx context.Context, ownerID, farmID string, e *movementEntry, observed time.Time, projection uint32, known *viewKey, beforeSync ...func()) (ReadResult, error) {
	result := ReadResult{ServerTime: observed}
	for i := 0; i <= maxReadSyncSteps; i++ {
		snap, err := s.repo.GetFarm(ctx, ownerID, farmID)
		if err != nil {
			if e.actor != nil && e.actor.lease.owner == ownerID && errors.Is(err, storage.ErrUnavailable) {
				e.actor.suspend()
			}
			return ReadResult{}, err
		}
		if snap.OwnerID != ownerID || snap.FarmID != farmID {
			return ReadResult{}, storage.ErrForbidden
		}
		// A different committed revision means another writer superseded
		// this runtime geometry. Never attach the old RAM pose.
		if e.actor != nil {
			if e.actor.rev != snap.Revision {
				e.actor = nil
			}
			// Matching committed revision verifies that a previous
			// ambiguous write did not publish new geometry.
		}
		var registry *rc.Registry
		if projection != 0 {
			registry = rc.Active()
		}
		state, err := domain.Decode(fromSnapshot(snap))
		if err != nil {
			if e.actor != nil {
				e.actor.suspend()
			}
			return ReadResult{}, err
		}
		invalidateActorOnKnownDrift(e, snap, known)
		if e.actor != nil {
			e.actor.suspended = false
		}
		plan, err := state.Realtime.Plan(observed, domain.MaxSyncMinutes)
		if err != nil {
			return ReadResult{}, err
		}
		if plan.ClockBackwards {
			return ReadResult{}, domain.ErrClockBackwards
		}
		result.Snapshot = snap
		result.RemainingMinutes = plan.Minutes + plan.RemainingMinutes
		if result.RemainingMinutes == 0 {
			if registry != nil && rc.Active() == registry {
				result.proof = proofForRead(snap, *state.Realtime, registry.Digest(), projection)
			}
			return result, nil
		}
		if i == maxReadSyncSteps {
			return result, domain.ErrCatchupRequired
		}

		// Reserve a request ID namespace client commands cannot access. Include
		// the pinned time and base revision so concurrent sync requests are
		// serialized by CAS and retrying the same step is idempotent.
		id := fmt.Sprintf("%s%d:%d", internalSyncPrefix, snap.Revision, observed.Unix())
		hash := sha256.Sum256([]byte("sync-v1:" + id))
		var candidate storage.Snapshot
		receipt, err := s.repo.Apply(ctx, ownerID, farmID, id, snap.Revision, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if before.OwnerID != ownerID || before.FarmID != farmID {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			// Known same-revision drift is checked again while the owned
			// row is locked, before using any authoritative RAM pose.
			invalidateActorOnKnownDrift(e, before, known)
			var sync domain.SyncResult
			var err error
			if e.actor != nil && e.actor.rev == before.Revision {
				sync, err = domain.SyncAt(ctx, fromSnapshot(before), observed, e.actor.pos)
			} else {
				sync, err = domain.Sync(ctx, fromSnapshot(before), observed)
			}
			if err != nil {
				return storage.Snapshot{}, nil, err
			}
			if !sync.Changed {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			// Cancel a live fishing attempt only for a newly admitted,
			// successfully staged catch-up. Replay, CAS failure, no-op,
			// failed validation and unchanged conditional reads never
			// invoke this hook. The caller holds the account-mode gate.
			// A later SQL/commit failure cancels conservatively.
			if len(beforeSync) > 0 && beforeSync[0] != nil {
				beforeSync[0]()
			}
			candidate = withFarm(before, sync.Farm)
			return candidate, []byte(`{"synced":true}`), nil
		})
		if err != nil {
			// Another verified transaction won CAS. Read its committed snapshot
			// and replan while preserving the original observed instant.
			if errors.Is(err, storage.ErrStaleRevision) {
				continue
			}
			if e.actor != nil {
				e.actor.suspend()
			}
			return ReadResult{}, err
		}
		if !receipt.Replayed {
			e.publish(candidate, receipt.Revision)
		}
	}
	return result, domain.ErrCatchupRequired
}

// CommandResponse is the stable transport success object stored atomically
// with the command receipt. A handler writes Receipt.Response verbatim.
type CommandResponse struct {
	Revision   int64           `json:"revision"`
	ServerTime time.Time       `json:"server_time"`
	Result     json.RawMessage `json:"result"`
}

// Command binds the authenticated owner+farm to storage.Apply. The client
// may retry the exact request ID even after later revisions; repository
// checks replay before revision/callback. Invalid command payload has no
// mutation or receipt. Internal sync request IDs cannot be spoofed.
func (s *Service) Command(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, cmd domain.Command) (storage.Receipt, error) {
	return s.CommandForSession(ctx, ownerID, farmID, "", requestID, expectedRevision, cmd)
}

// CommandForSession preserves M1 receipts and binds movement to the
// authenticated server session. The legacy Command path cannot use another
// live session's pose for a new mutation. Account-scoped receipts replay
// across authenticated sessions without using the active pose. HTTP transport
// must call this method when M2 is active.
func (s *Service) CommandForSession(ctx context.Context, ownerID, farmID, sessionID, requestID string, expectedRevision int64, cmd domain.Command) (storage.Receipt, error) {
	return s.commandForSession(ctx, ownerID, farmID, sessionID, requestID, expectedRevision, cmd, nil)
}

// CommandMode is trusted, server-only admission. Exactly one pose source
// is selected; no user payload can construct either capability.
type CommandMode struct {
	Farm   *MovementLease
	Town   *domain.TownCommandPose
	Indoor *domain.IndoorCommandPose
	// Called only when the repository mutator has produced a complete
	// interior candidate. A subsequent error can be an ambiguous commit.
	IndoorPrepared func()
}
type CommandAdmission func(domain.CommandLocation) (CommandMode, error)

// CommandForMode is the actual combined MMO transport edge. Admission is
// invoked inside the NEW mutation callback only, after the repository has
// checked owner, existing receipt/replay/conflict and expected revision.
func (s *Service) CommandForMode(ctx context.Context, ownerID, farmID, sessionID, requestID string, expectedRevision int64, cmd domain.Command, admit CommandAdmission) (storage.Receipt, error) {
	if admit == nil || sessionID == "" {
		return storage.Receipt{}, storage.ErrUnauthenticated
	}
	return s.commandForSession(ctx, ownerID, farmID, sessionID, requestID, expectedRevision, cmd, admit)
}

// CommandForModeWithNature grants only the verified server boot capability.
// The immutable request fingerprint and ownership/replay/CAS checks remain the
// same as CommandForMode; readiness is consulted only by the new mutation.
func (s *Service) CommandForModeWithNature(ctx context.Context, ownerID, farmID, sessionID, requestID string, expectedRevision int64, cmd domain.Command, admit CommandAdmission, nature domain.NatureReadiness) (storage.Receipt, error) {
	if admit == nil || sessionID == "" {
		return storage.Receipt{}, storage.ErrUnauthenticated
	}
	return s.commandForSession(ctx, ownerID, farmID, sessionID, requestID, expectedRevision, cmd, admit, nature)
}
func (s *Service) commandForSession(ctx context.Context, ownerID, farmID, sessionID, requestID string, expectedRevision int64, cmd domain.Command, admit CommandAdmission, nature ...domain.NatureReadiness) (storage.Receipt, error) {

	if requestID == "" || strings.HasPrefix(requestID, internalPosePrefix) || strings.HasPrefix(requestID, internalSyncPrefix) || expectedRevision < 0 || expectedRevision == math.MaxInt64 {
		return storage.Receipt{}, storage.ErrInvalid
	}
	e, err := s.movement.acquire(farmID, true, false)
	if err != nil {
		return storage.Receipt{}, err
	}
	defer s.movement.release(farmID, e)
	observed := s.clock.Now().UTC()
	var readiness domain.NatureReadiness
	if len(nature) > 0 {
		readiness = nature[0]
	}
	prepared, err := domain.PrepareCommandWithNature(ctx, observed, expectedRevision, cmd, readiness)
	if err != nil {
		return storage.Receipt{}, err
	}
	if sr, ok := asStructuredRepo(s.repo); ok {
		var committedState *r.State
		var committedSim time.Time
		var committedDigest [32]byte
		receipt, err := sr.ApplyFarmState(ctx, ownerID, farmID, requestID, expectedRevision, prepared.Hash, nil, func(in storage.StateMutatorInput) (storage.StateMutationOutput, error) {
			if in.Meta.OwnerID != ownerID || in.Meta.FarmID != farmID {
				return storage.StateMutationOutput{}, storage.ErrForbidden
			}
			if s.CadenceEnabled() {
				if protocol.IsTimedTool(cmd.Type) {
					return storage.StateMutationOutput{}, ErrCadenceRequired
				}
				if e.actor != nil && e.actor.pending != nil {
					if err := e.actor.observeCadence(s.cadence.now()); err != nil {
						return storage.StateMutationOutput{}, err
					}
					if e.actor.pending != nil {
						return storage.StateMutationOutput{}, ErrActionBusy
					}
				}
			}
			var indoorPrepared func()
			var out domain.StateOutcome
			var response []byte
			var err error
			if admit != nil {
				loc := prepared.Location()
				if loc == domain.LocationUnsupported {
					return storage.StateMutationOutput{}, domain.ErrInvalidAction
				}
				mode, admitErr := admit(loc)
				if admitErr != nil {
					return storage.StateMutationOutput{}, admitErr
				}
				switch {
				case mode.Farm != nil && mode.Town == nil && mode.Indoor == nil && (loc == domain.LocationFarm || loc == domain.LocationJournal):
					if !e.matches(*mode.Farm, s.movement.tick.Load()) || e.actor.lease.owner != ownerID || e.actor.lease.session != sessionID || e.actor.lease.farm != farmID {
						return storage.StateMutationOutput{}, storage.ErrForbidden
					}
					if e.actor.suspended {
						return storage.StateMutationOutput{}, storage.ErrUnavailable
					}
					if e.actor.rev != in.Meta.Revision {
						return storage.StateMutationOutput{}, storage.ErrStaleRevision
					}
					base, loadErr := e.actor.baseStateFor(in)
					if loadErr != nil {
						return storage.StateMutationOutput{}, loadErr
					}
					out, response, err = prepared.MutateStateAt(base, e.actor.pos)
				case mode.Town != nil && mode.Farm == nil && mode.Indoor == nil && (loc == domain.LocationTown || loc == domain.LocationJournal):
					if e.actor != nil {
						return storage.StateMutationOutput{}, storage.ErrForbidden
					}
					base, loadErr := in.LoadState()
					if loadErr != nil {
						return storage.StateMutationOutput{}, loadErr
					}
					out, response, err = prepared.MutateTownStateAt(base, *mode.Town)
				case mode.Indoor != nil && mode.Farm == nil && mode.Town == nil && loc == domain.LocationInterior && mode.IndoorPrepared != nil:
					if e.actor != nil {
						return storage.StateMutationOutput{}, storage.ErrForbidden
					}
					base, loadErr := in.LoadState()
					if loadErr != nil {
						return storage.StateMutationOutput{}, loadErr
					}
					out, response, err = prepared.MutateInteriorStateAt(base, *mode.Indoor)
					indoorPrepared = mode.IndoorPrepared
				default:
					return storage.StateMutationOutput{}, storage.ErrForbidden
				}
			} else if e.actor != nil {
				if e.actor.lease.owner != ownerID || e.actor.lease.session != sessionID {
					return storage.StateMutationOutput{}, storage.ErrForbidden
				}
				if e.actor.rev != in.Meta.Revision {
					return storage.StateMutationOutput{}, storage.ErrStaleRevision
				}
				base, loadErr := e.actor.baseStateFor(in)
				if loadErr != nil {
					return storage.StateMutationOutput{}, loadErr
				}
				out, response, err = prepared.MutateStateAt(base, e.actor.pos)
			} else {
				base, loadErr := in.LoadState()
				if loadErr != nil {
					return storage.StateMutationOutput{}, loadErr
				}
				out, response, err = prepared.MutateState(base)
			}
			if err != nil {
				return storage.StateMutationOutput{}, err
			}
			envelope, err := json.Marshal(CommandResponse{Revision: expectedRevision + 1, ServerTime: observed, Result: response})
			if err != nil {
				return storage.StateMutationOutput{}, err
			}
			mutOut, digest, buildErr := buildStateMutationOutput(in, out, envelope)
			if buildErr != nil {
				return storage.StateMutationOutput{}, buildErr
			}
			committedState = out.State
			committedSim = out.LastSimulatedAt
			committedDigest = digest
			if indoorPrepared != nil {
				indoorPrepared()
			}
			return mutOut, nil
		})
		if err != nil {
			if errors.Is(err, storage.ErrStaleRevision) && e.actor != nil && e.actor.lease.owner == ownerID && e.actor.lease.session == sessionID {
				if rec, readErr := sr.ReadFarmState(ctx, ownerID, farmID); readErr != nil {
					e.actor.suspend()
				} else if rec.Revision != e.actor.rev {
					e.actor = nil
				}
			}
			if e.actor != nil && e.actor.lease.owner == ownerID && e.actor.lease.session == sessionID &&
				!errors.Is(err, storage.ErrStaleRevision) &&
				!errors.Is(err, storage.ErrRequestConflict) && !errors.Is(err, storage.ErrForbidden) &&
				!errors.Is(err, storage.ErrInvalid) && !errors.Is(err, ErrCadenceRequired) && !errors.Is(err, ErrActionBusy) && !errors.Is(err, storage.ErrClockBackwards) && !errors.Is(err, domain.ErrInvalidAction) &&
				!errors.Is(err, domain.ErrBagFull) && !errors.Is(err, domain.ErrCatchupRequired) &&
				!errors.Is(err, domain.ErrClockBackwards) {
				e.actor.suspend()
			}
			return storage.Receipt{}, err
		}
		if !receipt.Replayed {
			e.publishState(ownerID, farmID, committedState, receipt.Revision, committedSim, committedDigest, true)
		} else if e.actor != nil && receipt.Revision > e.actor.rev {
			e.actor = nil
		}
		return receipt, nil
	}
	var candidate storage.Snapshot
	receipt, err := s.repo.Apply(ctx, ownerID, farmID, requestID, expectedRevision, prepared.Hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		if before.OwnerID != ownerID || before.FarmID != farmID {
			return storage.Snapshot{}, nil, storage.ErrForbidden
		}

		if s.CadenceEnabled() {
			if protocol.IsTimedTool(cmd.Type) {
				return storage.Snapshot{}, nil, ErrCadenceRequired
			}
			if e.actor != nil && e.actor.pending != nil {
				if err := e.actor.observeCadence(s.cadence.now()); err != nil {
					return storage.Snapshot{}, nil, err
				}
				if e.actor.pending != nil {
					return storage.Snapshot{}, nil, ErrActionBusy
				}
			}
		}
		var indoorPrepared func()
		var next domain.Farm
		var response []byte
		var err error
		if admit != nil {
			loc := prepared.Location()
			if loc == domain.LocationUnsupported {
				return storage.Snapshot{}, nil, domain.ErrInvalidAction
			}
			mode, admitErr := admit(loc)
			if admitErr != nil {
				return storage.Snapshot{}, nil, admitErr
			}
			switch {
			case mode.Farm != nil && mode.Town == nil && mode.Indoor == nil && (loc == domain.LocationFarm || loc == domain.LocationJournal):
				if !e.matches(*mode.Farm, s.movement.tick.Load()) || e.actor.lease.owner != ownerID || e.actor.lease.session != sessionID || e.actor.lease.farm != farmID {
					return storage.Snapshot{}, nil, storage.ErrForbidden
				}
				if e.actor.suspended {
					return storage.Snapshot{}, nil, storage.ErrUnavailable
				}
				if e.actor.rev != before.Revision {
					return storage.Snapshot{}, nil, storage.ErrStaleRevision
				}
				next, response, err = prepared.MutateAt(fromSnapshot(before), e.actor.pos)
			case mode.Town != nil && mode.Farm == nil && mode.Indoor == nil && (loc == domain.LocationTown || loc == domain.LocationJournal):
				// Town never publishes a temporary coordinate into the farm actor/cache.
				if e.actor != nil {
					return storage.Snapshot{}, nil, storage.ErrForbidden
				}
				next, response, err = prepared.MutateTownAt(fromSnapshot(before), *mode.Town)
			case mode.Indoor != nil && mode.Farm == nil && mode.Town == nil && loc == domain.LocationInterior && mode.IndoorPrepared != nil:
				if e.actor != nil {
					return storage.Snapshot{}, nil, storage.ErrForbidden
				}
				next, response, err = prepared.MutateInteriorAt(fromSnapshot(before), *mode.Indoor)
				indoorPrepared = mode.IndoorPrepared
			default:
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
		} else if e.actor != nil {
			// Apply verifies ownership and returns account-scoped receipts
			// before invoking this mutation. Only a NEW command requires
			// the active movement session; a retry never consumes its pose.
			if e.actor.lease.owner != ownerID || e.actor.lease.session != sessionID {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			if e.actor.rev != before.Revision {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			next, response, err = prepared.MutateAt(fromSnapshot(before), e.actor.pos)
		} else {
			next, response, err = prepared.Mutate(fromSnapshot(before))
		}
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		// Store the exact HTTP success envelope; retry must not recompute the
		// server_time or revision using a later observation.
		envelope, err := json.Marshal(CommandResponse{Revision: expectedRevision + 1, ServerTime: observed, Result: response})
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		candidate = withFarm(before, next)
		if indoorPrepared != nil {
			indoorPrepared()
		}
		return candidate, envelope, nil
	})
	if err != nil {
		// Stale client revision alone must not destroy a valid current
		// lease. Check the repository revision before invalidating it.
		if errors.Is(err, storage.ErrStaleRevision) && e.actor != nil && e.actor.lease.owner == ownerID && e.actor.lease.session == sessionID {
			if snap, readErr := s.repo.GetFarm(ctx, ownerID, farmID); readErr != nil {
				e.actor.suspend()
			} else if snap.Revision != e.actor.rev {
				e.actor = nil
			}
		}
		if e.actor != nil && e.actor.lease.owner == ownerID && e.actor.lease.session == sessionID &&
			!errors.Is(err, storage.ErrStaleRevision) &&
			!errors.Is(err, storage.ErrRequestConflict) && !errors.Is(err, storage.ErrForbidden) &&
			!errors.Is(err, storage.ErrInvalid) && !errors.Is(err, ErrCadenceRequired) && !errors.Is(err, ErrActionBusy) && !errors.Is(err, storage.ErrClockBackwards) && !errors.Is(err, domain.ErrInvalidAction) &&
			!errors.Is(err, domain.ErrBagFull) && !errors.Is(err, domain.ErrCatchupRequired) &&
			!errors.Is(err, domain.ErrClockBackwards) {
			e.actor.suspend()
		}
		return storage.Receipt{}, err
	}
	if !receipt.Replayed {
		e.publish(candidate, receipt.Revision)
	} else if e.actor != nil && receipt.Revision > e.actor.rev {
		// Receipt recovery after an ambiguous commit proves the old
		// geometry is obsolete. Reopen from committed state; never
		// reattach or publish the newly proposed RAM pose on replay.
		e.actor = nil
	}
	return receipt, nil
}
