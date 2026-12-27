package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"time"

	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// devDiagnostics is instantiated only for an explicit dev-server flag.
// Fixed route groups contain counters and duration buckets, not request
// URLs, paths, IDs, tokens, payloads, response bodies or SQL text.
type diagnosticScope uint8

const (
	diagAuth diagnosticScope = iota
	diagMe
	diagFarmRead
	diagFarmCommand
	diagScopeCount
)

var diagnosticNames = [diagScopeCount]string{"auth", "me", "farm_read", "farm_command"}

type runtimeCounters struct {
	TotalAllocBytes uint64 `json:"total_alloc_bytes"`
	HeapAllocBytes  uint64 `json:"heap_alloc_bytes"`
	Mallocs         uint64 `json:"mallocs"`
	NumGC           uint32 `json:"num_gc"`
	PauseTotalNanos uint64 `json:"pause_total_nanos"`
}

func readRuntimeCounters() runtimeCounters {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return runtimeCounters{TotalAllocBytes: m.TotalAlloc, HeapAllocBytes: m.HeapAlloc, Mallocs: m.Mallocs, NumGC: m.NumGC, PauseTotalNanos: m.PauseTotalNs}
}

type devDiagnostics struct {
	stages        [diagScopeCount]perf.Recorder
	started       time.Time
	poolBefore    sql.DBStats
	runtimeBefore runtimeCounters
	maxProcs      int
}

func newDevDiagnostics(db *sql.DB) *devDiagnostics {
	// Capture baseline after migrations and handler initialization. Setup
	// SQL and dummy KDF initialization are excluded from request metrics.
	return &devDiagnostics{started: time.Now(), poolBefore: db.Stats(), runtimeBefore: readRuntimeCounters(), maxProcs: runtime.GOMAXPROCS(0)}
}

func diagnosticGroup(path string) (diagnosticScope, bool) {
	switch path {
	case protocol.RouteRegister, protocol.RouteLogin, protocol.RouteRefresh, protocol.RouteLogout:
		return diagAuth, true
	case protocol.RouteMe:
		return diagMe, true
	case protocol.RouteFarm:
		return diagFarmRead, true
	case protocol.RouteFarmCommands:
		return diagFarmCommand, true
	default:
		return 0, false
	}
}

func (d *devDiagnostics) wrap(h http.Handler) http.Handler {
	if d == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		group, ok := diagnosticGroup(r.URL.Path)
		if !ok {
			h.ServeHTTP(w, r)
			return
		}
		ctx := perf.WithRecorder(r.Context(), &d.stages[group])
		defer perf.Start(ctx, perf.HTTPHandler)()
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

type diagnosticGroupReport struct {
	Scope     string        `json:"scope"`
	Aggregate perf.Snapshot `json:"aggregate"`
}
type diagnosticReport struct {
	Version       int                                   `json:"version"`
	DurationNanos int64                                 `json:"duration_nanos"`
	GOMAXPROCS    int                                   `json:"gomaxprocs"`
	PoolBefore    sql.DBStats                           `json:"pool_before"`
	PoolAfter     sql.DBStats                           `json:"pool_after"`
	RuntimeBefore runtimeCounters                       `json:"runtime_before"`
	RuntimeAfter  runtimeCounters                       `json:"runtime_after"`
	Groups        [diagScopeCount]diagnosticGroupReport `json:"groups"`
}

// report must be called after successful graceful HTTP shutdown (all
// observed, non-hijacked requests have stopped), never on timeout/failure.
func (d *devDiagnostics) report(w io.Writer, db *sql.DB) error {
	report := diagnosticReport{
		Version: 1, DurationNanos: int64(time.Since(d.started)), GOMAXPROCS: d.maxProcs,
		PoolBefore: d.poolBefore, PoolAfter: db.Stats(), RuntimeBefore: d.runtimeBefore, RuntimeAfter: readRuntimeCounters(),
	}
	for i := range d.stages {
		report.Groups[i] = diagnosticGroupReport{Scope: diagnosticNames[i], Aggregate: d.stages[i].Snapshot()}
	}
	return json.NewEncoder(w).Encode(report)
}
