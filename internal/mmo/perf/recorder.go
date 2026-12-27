// Package perf provides opt-in, process-local aggregate timings for MMO
// development and benchmark contexts. It never records request payloads,
// account/farm IDs, credentials, errors, or SQL text. No exporter is exposed.
package perf

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"time"
)

type Stage uint8

const (
	AuthAuthenticate Stage = iota
	AuthSessionLock
	AuthSessionLookup
	AuthProfile
	AuthAccountLookup
	AuthFarmIdentity
	FarmRead
	FarmPlan
	DomainDecode
	DomainJSONDecode
	DomainValidateLoaded
	DomainCatchup
	DomainEncode
	DomainValidate
	DomainJSONEncode
	StorageGetFarm
	StorageGetFarmLookup
	StorageSnapshotValidate
	StorageSnapshotCopy
	StorageApply
	StorageBegin
	StorageRowLock
	StorageReceiptLookup
	StorageMutate
	StorageSnapshotUpdate
	StorageReceiptInsert
	StorageCommit
	HTTPJSONEncode
	HTTPHandler
	FarmCursorHash
	FarmCursorHit
	FarmCursorMiss
	stageCount
)

var stageNames = [stageCount]string{
	"auth.authenticate", "auth.session_lock", "auth.session_lookup", "auth.profile",
	"auth.account_lookup", "auth.farm_identity", "farm.read", "farm.plan",
	"domain.decode", "domain.json_decode", "domain.validate_loaded", "domain.catchup",
	"domain.encode", "domain.validate", "domain.json_encode", "storage.get_farm",
	"storage.get_farm_lookup", "storage.snapshot_validate", "storage.snapshot_copy", "storage.apply",
	"storage.begin", "storage.row_lock", "storage.receipt_lookup", "storage.mutate",
	"storage.snapshot_update", "storage.receipt_insert", "storage.commit", "http.json_encode", "http.handler",
	"farm.cursor_hash", "farm.cursor_hit", "farm.cursor_miss",
}

const bucketCount = 14

// Disjoint buckets: <= threshold, greater than final threshold (2s).
var thresholds = [bucketCount - 1]time.Duration{
	100 * time.Microsecond, 250 * time.Microsecond, 500 * time.Microsecond,
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond, 10 * time.Millisecond,
	25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond,
	500 * time.Millisecond, 2 * time.Second,
}

type counter struct {
	count, total, max atomic.Uint64
	buckets           [bucketCount]atomic.Uint64
}

// Recorder has fixed memory independent of requests, accounts and payloads.
// Snapshot is approximate when writers are active; take final reports after
// benchmark workers stop. Counters saturate rather than overflow.
type Recorder struct {
	stages       [stageCount]counter
	poolMu       sync.Mutex
	pool         sql.DBStats
	poolObserved bool
}

type contextKey struct{}

// WithRecorder is intended for test/dev harnesses. Normal HTTP contexts
// carry no recorder and Start returns a static no-op, without a clock read.
func WithRecorder(ctx context.Context, r *Recorder) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, r)
}
func fromContext(ctx context.Context) *Recorder {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(contextKey{}).(*Recorder)
	return r
}
func noop() {}

// Start measures only the interval until the returned function is called.
// Each call site must finish exactly once, preferably before returning.
func Start(ctx context.Context, stage Stage) func() {
	r := fromContext(ctx)
	if r == nil || stage >= stageCount {
		return noop
	}
	begin := time.Now()
	return func() { r.observe(stage, time.Since(begin)) }
}

func saturatingAdd(v *atomic.Uint64, n uint64) {
	for {
		old := v.Load()
		next := old + n
		if next < old {
			next = ^uint64(0)
		}
		if v.CompareAndSwap(old, next) {
			return
		}
	}
}
func (r *Recorder) observe(stage Stage, d time.Duration) {
	if r == nil || stage >= stageCount || d < 0 {
		return
	}
	c := &r.stages[stage]
	n := uint64(d)
	saturatingAdd(&c.count, 1)
	saturatingAdd(&c.total, n)
	for old := c.max.Load(); n > old; old = c.max.Load() {
		if c.max.CompareAndSwap(old, n) {
			break
		}
	}
	i := 0
	for i < len(thresholds) && d > thresholds[i] {
		i++
	}
	saturatingAdd(&c.buckets[i], 1)
}

type StageSnapshot struct {
	Name                        string
	Count, TotalNanos, MaxNanos uint64
	// BucketCounts are disjoint; final bucket has no upper threshold.
	BucketCounts [bucketCount]uint64
}
type Snapshot struct {
	Stages           [stageCount]StageSnapshot
	BucketUpperNanos [bucketCount - 1]int64
	Pool             sql.DBStats
	PoolObserved     bool
}

func (r *Recorder) Snapshot() Snapshot {
	var out Snapshot
	if r == nil {
		return out
	}
	for i, t := range thresholds {
		out.BucketUpperNanos[i] = int64(t)
	}
	for i := range r.stages {
		c := &r.stages[i]
		v := &out.Stages[i]
		v.Name = stageNames[i]
		v.Count, v.TotalNanos, v.MaxNanos = c.count.Load(), c.total.Load(), c.max.Load()
		for j := range c.buckets {
			v.BucketCounts[j] = c.buckets[j].Load()
		}
	}
	r.poolMu.Lock()
	out.Pool, out.PoolObserved = r.pool, r.poolObserved
	r.poolMu.Unlock()
	return out
}

// SamplePool reads only aggregate database/sql diagnostics. It is a no-op
// without the opt-in context recorder. For exact benchmark deltas use
// db.Stats before/after all workers; this sample captures an observed gauge.
func SamplePool(ctx context.Context, db *sql.DB) {
	r := fromContext(ctx)
	if r == nil || db == nil {
		return
	}
	r.poolMu.Lock()
	r.pool, r.poolObserved = db.Stats(), true
	r.poolMu.Unlock()
}
