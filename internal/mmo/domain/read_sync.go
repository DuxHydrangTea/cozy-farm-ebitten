package domain

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/perf"
)

// ReadSyncPreparation is a disposable server-side computation from one
// immutable repository snapshot. It carries no mutable State. StageError is
// deliberately deferred into the storage mutator so a concurrent committed
// receipt can still replay before candidate computation is consulted.
type ReadSyncPreparation struct {
	PendingMinutes int
	Candidate      SyncResult
	StageError     error
}

// PrepareReadSync validates and plans an owned private snapshot exactly once.
// A positive pending plan may be staged outside the row lock. No zero-minute
// read writes or subminute commits, and the final budget-only read never
// computes a candidate. Callers must compare the exact repository snapshot
// under CAS before using Candidate and must read committed bytes afterward.
func PrepareReadSync(ctx context.Context, f Farm, observed time.Time, stage bool) (ReadSyncPreparation, error) {
	if err := ctx.Err(); err != nil {
		return ReadSyncPreparation{}, err
	}
	state, err := DecodeContext(ctx, f)
	if err != nil {
		return ReadSyncPreparation{}, err
	}
	finish := perf.Start(ctx, perf.FarmPlan)
	plan, err := state.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	finish()
	if err != nil {
		return ReadSyncPreparation{}, err
	}
	if plan.ClockBackwards {
		return ReadSyncPreparation{}, ErrClockBackwards
	}
	out := ReadSyncPreparation{PendingMinutes: plan.Minutes + plan.RemainingMinutes}
	if out.PendingMinutes > 0 && stage {
		finish = perf.Start(ctx, perf.FarmSyncPrepare)
		out.Candidate, out.StageError = syncDecodedPlan(ctx, f, state, plan)
		finish()
	}
	return out, nil
}
