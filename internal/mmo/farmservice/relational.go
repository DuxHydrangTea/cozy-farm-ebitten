package farmservice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	r "cozyfarm.local/golang/internal/world/river"
)

func asStructuredRepo(repo any) (storage.StructuredFarmRepository, bool) {
	sr, ok := repo.(storage.StructuredFarmRepository)
	if !ok || sr == nil {
		return nil, false
	}
	if wrapped, hasInner := repo.(interface{ PostgresInstance() *storage.Postgres }); hasInner {
		raw, exact := repo.(*storage.Postgres)
		if !exact || raw != wrapped.PostgresInstance() {
			return nil, false
		}
	}
	return sr, true
}

func (a *movementActor) baseStateFor(in storage.StateMutatorInput) (*r.State, error) {
	if a != nil && !a.suspended && a.view != nil && in.Relational && a.relational &&
		a.rev == in.Meta.Revision && a.coreDigest == in.CoreDigest && a.lastSim.Equal(in.Meta.LastSimulatedAt) {
		return a.view, nil
	}
	return in.LoadState()
}

func buildStateMutationOutput(in storage.StateMutatorInput, out domain.StateOutcome, response []byte) (storage.StateMutationOutput, [32]byte, error) {
	writeCore := out.WriteCore || !in.Relational || !out.HasDirty
	var coreJSON []byte
	coreDigest := in.CoreDigest
	if writeCore {
		var err error
		coreJSON, _, err = out.State.MarshalCoreJSON()
		if err != nil {
			return storage.StateMutationOutput{}, [32]byte{}, domain.ErrSnapshot
		}
		coreDigest = sha256.Sum256(coreJSON)
	}
	return storage.StateMutationOutput{
		NextState:       out.State,
		Dirty:           out.Dirty,
		HasDirty:        out.HasDirty,
		WriteCore:       writeCore,
		CoreJSON:        coreJSON,
		LastSimulatedAt: out.LastSimulatedAt,
		Response:        response,
	}, coreDigest, nil
}

func (e *movementEntry) publishState(owner, farm string, next *r.State, rev int64, lastSim time.Time, coreDigest [32]byte, relational bool) {
	if e.actor == nil {
		return
	}
	a := e.actor
	if next == nil || a.lease.owner != owner || a.lease.farm != farm {
		e.actor = nil
		return
	}
	if next.InTown() || next.InInterior() || !next.FarmSweepClear(next.Player, next.Player) {
		e.actor = nil
		return
	}
	if a.rev != rev {
		a.retirePending()
	}
	cloned, err := next.CloneForTransaction()
	if err != nil {
		e.actor = nil
		return
	}
	a.view = cloned
	a.pos = cloned.Player
	a.rev = rev
	a.lastSim = lastSim.UTC()
	a.coreDigest = coreDigest
	a.relational = relational
	a.poseOnlyFromRev = 0
	a.dirtySince = 0
	a.moving = false
	a.suspended = false
}

// readStateLockedAt reconciles a farm using relational 3-table reads and
// dirty-row sync commits without intermediate 637 KB JSON round-trips.
func (s *Service) readStateLockedAt(ctx context.Context, sr storage.StructuredFarmRepository, ownerID, farmID string, e *movementEntry, observed time.Time, wantSnapshotBytes bool, projection uint32, known *viewKey, beforeSync ...func()) (ReadResult, storage.FarmStateRecord, error) {
	result := ReadResult{ServerTime: observed}
	for i := 0; i <= maxReadSyncSteps; i++ {
		rec, err := sr.ReadFarmState(ctx, ownerID, farmID)
		if err != nil {
			if e.actor != nil && e.actor.lease.owner == ownerID && errors.Is(err, storage.ErrUnavailable) {
				e.actor.suspend()
			}
			return ReadResult{}, storage.FarmStateRecord{}, err
		}
		if rec.OwnerID != ownerID || rec.FarmID != farmID {
			return ReadResult{}, storage.FarmStateRecord{}, storage.ErrForbidden
		}
		if rec.State == nil {
			// Legacy non-River synthetic payload fallback.
			res, legacyErr := s.readLockedAtLegacy(ctx, ownerID, farmID, e, observed, projection, known, beforeSync...)
			return res, storage.FarmStateRecord{}, legacyErr
		}
		if e.actor != nil && e.actor.rev != rec.Revision {
			e.actor = nil
		}
		var registry *rc.Registry
		if projection != 0 {
			registry = rc.Active()
		}
		state := rec.State
		if e.actor != nil {
			if rec.Relational && e.actor.relational && e.actor.rev == rec.Revision && e.actor.coreDigest != rec.CoreDigest {
				e.actor = nil
			} else {
				e.actor.suspended = false
			}
		}
		plan, err := state.Realtime.Plan(observed, domain.MaxSyncMinutes)
		if err != nil {
			return ReadResult{}, storage.FarmStateRecord{}, err
		}
		if plan.ClockBackwards {
			return ReadResult{}, storage.FarmStateRecord{}, domain.ErrClockBackwards
		}
		result.RemainingMinutes = plan.Minutes + plan.RemainingMinutes
		if result.RemainingMinutes == 0 {
			var raw []byte
			if wantSnapshotBytes || projection != 0 || known != nil {
				raw = rec.CachedJSON
				if len(raw) == 0 {
					raw, err = json.Marshal(state)
					if err != nil || len(raw) == 0 || len(raw) > domain.MaxSnapshotBytes {
						return ReadResult{}, storage.FarmStateRecord{}, domain.ErrSnapshot
					}
				}
			}
			result.Snapshot = storage.Snapshot{
				OwnerID:         rec.OwnerID,
				FarmID:          rec.FarmID,
				SchemaVersion:   rec.SchemaVersion,
				Revision:        rec.Revision,
				LastSimulatedAt: rec.LastSimulatedAt,
				Data:            raw,
			}
			if known != nil {
				invalidateActorOnKnownDrift(e, result.Snapshot, known)
			}
			if registry != nil && rc.Active() == registry && len(raw) > 0 {
				result.proof = proofForRead(result.Snapshot, *state.Realtime, registry.Digest(), projection)
			}
			return result, rec, nil
		}
		if i == maxReadSyncSteps {
			raw := rec.CachedJSON
			if wantSnapshotBytes && len(raw) == 0 {
				raw, _ = json.Marshal(state)
			}
			result.Snapshot = storage.Snapshot{
				OwnerID:         rec.OwnerID,
				FarmID:          rec.FarmID,
				SchemaVersion:   rec.SchemaVersion,
				Revision:        rec.Revision,
				LastSimulatedAt: rec.LastSimulatedAt,
				Data:            raw,
			}
			return result, rec, domain.ErrCatchupRequired
		}

		id := fmt.Sprintf("%s%d:%d", internalSyncPrefix, rec.Revision, observed.Unix())
		hash := sha256.Sum256([]byte("sync-v1:" + id))
		var committedState *r.State
		var committedSim time.Time
		var committedDigest [32]byte
		receipt, err := sr.ApplyFarmState(ctx, ownerID, farmID, id, rec.Revision, hash, nil, func(in storage.StateMutatorInput) (storage.StateMutationOutput, error) {
			if in.Meta.OwnerID != ownerID || in.Meta.FarmID != farmID {
				return storage.StateMutationOutput{}, storage.ErrForbidden
			}
			base, loadErr := in.LoadState()
			if loadErr != nil {
				return storage.StateMutationOutput{}, loadErr
			}
			var pose *r.Cell
			_ = pose
			var out domain.StateOutcome
			var changed bool
			if e.actor != nil && e.actor.rev == in.Meta.Revision {
				pos := e.actor.pos
				out, _, changed, err = domain.SyncState(ctx, base, observed, &pos)
			} else {
				out, _, changed, err = domain.SyncState(ctx, base, observed, nil)
			}
			if err != nil {
				return storage.StateMutationOutput{}, err
			}
			if !changed {
				return storage.StateMutationOutput{}, storage.ErrStaleRevision
			}
			if len(beforeSync) > 0 && beforeSync[0] != nil {
				beforeSync[0]()
			}
			mutOut, digest, buildErr := buildStateMutationOutput(in, out, []byte(`{"synced":true}`))
			if buildErr != nil {
				return storage.StateMutationOutput{}, buildErr
			}
			committedState = out.State
			committedSim = out.LastSimulatedAt
			committedDigest = digest
			return mutOut, nil
		})
		if err != nil {
			if errors.Is(err, storage.ErrStaleRevision) {
				continue
			}
			if e.actor != nil {
				e.actor.suspend()
			}
			return ReadResult{}, storage.FarmStateRecord{}, err
		}
		if !receipt.Replayed {
			e.publishState(ownerID, farmID, committedState, receipt.Revision, committedSim, committedDigest, true)
		}
	}
	return result, storage.FarmStateRecord{}, domain.ErrCatchupRequired
}
