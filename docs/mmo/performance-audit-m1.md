# MMO M1 performance audit (development only)

Baseline code: `ce77551` (before lightweight `FarmIDByOwner`). Prior local
PostgreSQL load witness from the team: 100 independent accounts, 20 read
rounds, 4,000 HTTP calls, zero errors; GET /farm p95 621 ms. One concurrent
sow burst (50/100 accounts) POST p95 343/1,398 ms. This is not sustained
command throughput; it misses the proposed <150 ms p95 target.

## Measured CPU baseline (no database)

Synthetic starter farm, Linux cloud, Go 1.25, GOMAXPROCS=2, benchmark
300 ms. This is a cold decode/validation workload, not an HTTP load test.
Concurrent host contention and short measurements mean results are
directional; repeat 5 times before comparing optimizations.

| Operation | ms/op | allocated bytes/op |
|---|---:|---:|
| JSON.Unmarshal only | 4.11 | 1,179,550 |
| Decode + ValidateLoaded | 11.11 | 1,182,294 |
| ValidateLoaded on reused state | 2.82 | 2,562 |
| Routes only | 0.25 | 0 |
| Validate + encode JSON | 4.27 | 232,165 |
| Execute sow, same second | 9.36 | 1,621,886 |
| Execute sow, 10 seconds later | 22.52 | 3,115,167 |
| Sync, one minute | 18.85 | 3,002,758 |

These independently sampled timings are not additive. At 100 requests
and 2 logical CPUs, ~10 ms of CPU per request is enough to create
hundreds of milliseconds of queueing, even before SQL/HTTP. In
particular `StageRealtimeChunk` clones through JSON marshal/unmarshal
and ValidateLoaded, advances and validates; `domain.encode` validates
again. A command even 10 seconds later takes this path to preserve the
durable subminute cursor. The read path executes Decode on each read
before checking whether any world minute is pending.

Reproduce on the same build/host with:

```sh
GOMAXPROCS=2 go test ./internal/mmo/domain -run '^$' \
  -bench '^BenchmarkAuditStarterPaths$' -benchmem -benchtime=1s -count=5
```

The benchmark constructs synthetic server-owned data only. Repeat
GOMAXPROCS=4 and 8 if the host CPU quota permits; record actual quota,
Go version, CPU, snapshot byte length, heap/GC and test concurrency.
Do not use an owner's real farm or production DB.

## Opt-in aggregate timings

No HTTP endpoint, environment toggle, log or exporter is added. A local
load harness can wrap the normal handler:

```go
var rec perf.Recorder
wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    ctx := perf.WithRecorder(r.Context(), &rec)
    handler.ServeHTTP(w, r.WithContext(ctx))
})
// dbBefore := db.Stats()
// run fixed synthetic load and wait for every worker
// dbAfter := db.Stats()
// metrics := rec.Snapshot()
```

The recorder uses fixed stage labels and disjoint duration buckets,
counts, total/max ns. Snapshot only after workers complete for a coherent
aggregate. Derive mean and bucket-bounded p50/p95/p99 from counts. Buckets
are not exact quantiles; report HTTP client p95 separately. Nested spans
overlap and their totals must not be summed. The auth SessionLookup span
includes database/sql pool wait and query; StorageBegin includes pool
acquisition; StorageRowLock includes snapshot transfer/scan/validation
and row-lock wait, not pure lock wait. The StorageMutate span includes
domain decode, catch-up and encode. The domain Catchup span intentionally
includes offline clone JSON, validation and progression—we avoid adding
instrumentation to offline gameplay. StorageSnapshotCopy counts explicit
ownership copies, not driver-internal copying.

`SamplePool` captures a recent database/sql DBStats sample after
GetFarm/Apply. For exact cumulative wait/close deltas use DBStats before
and after the whole run, including WaitCount, WaitDuration, Open/InUse,
MaxOpenConnections, MaxIdleClosed and MaxLifetimeClosed. Do not sum gauge
samples. The recorder contains no request IDs, account/farm IDs,
credentials, snapshots, SQL text, payload or response content.

Compare uninstrumented vs instrumented runs to bound measurement overhead.
Change only one variable at a time: baseline; metadata profile; then
candidate optimization. Test 1, 10, 50, 100 concurrent synthetic accounts,
fixed snapshot size and one-minute-aligned clock, same-second read
rounds, one minute rollover, command with +0/+10s timing, 720-minute
catch-up. Include actual burst vs sustained command rate and replay/stale
mix separately. Compare pool caps 8/16/20/32 at a fixed CPU quota, not by
blindly increasing connection count. Record request error classes and
latency/CPU/allocations/DB wait deltas; zero errors is not a latency pass.

## Prioritized follow-up (design only; no behavior changes here)

1. **Lightweight identity metadata:** the old Auth Profile performs
   AccountByID (password hash included) and FarmByOwner (full snapshot
   transfer, JSON validation and copy), then GET transfers the full
   snapshot again. Use storage's separate FarmIdentityRepository
   FarmIDByOwner for profile, rerun baseline first. Consider later a
   single read-only session/account/farm identity join, selecting no
   password hash. Each bearer still verifies persisted session ID,
   owner, expiry, revocation and refresh digest. Do not trust client IDs.
2. **Committed revision read cache:** read ownership + schema/revision/
   cursor metadata from DB on each verified read. Cache *immutable
   encoded bytes and validated cursor value*, never mutable River State.
   Include owner/farm/schema/revision/cursor and a trustworthy row
   identity/version or digest in the key. A digest maintained atomically
   or generated from the blob, or a short-lived PostgreSQL row version
   witness along with revision, protects against external same-revision
   replacement. Do not treat arbitrary unverified cache bytes as valid.
   Cache a new committed revision only after full existing Decode and
   cursor/schema/owner checks. On hit, run Cursor.Plan using the pinned
   observed UTC and the stored cursor; if clock backward, keep the
   existing error. Return read-only/detached bytes only when no minutes
   remain; catch-up, miss or metadata mismatch go through existing
   full fetch + Decode + CAS path. Never cache a private mutation
   candidate. Bound weighted LRU memory and TTL, bypass oversized entries.
   Cached historical revision is unreachable after a newer committed
   revision is observed; if a concurrent mutation commits after metadata
   read, the older snapshot is a correct as-of-that-read result. A read
   starting after a completed mutation observes latest metadata. Cross-
   instance writes must invalidate via DB metadata, not local signal only.
   Keep session checks independent. Test concurrent GET/command,
   rollover/clock-backwards, two process caches, stale/replay, old-revision
   overwrite, same-revision corrupted blob/identity witness, bounded memory,
   returned byte mutation, failed CAS/commit (no cache publication).
3. **Exclusive-owned in-place reconciliation:** domain Decode returns a
   fresh transaction-private State. Factor StageRealtimeChunk's exact
   validation/Advance/cursor/ObserveRealtimeUnix/Validate logic into a
   helper that consumes an explicitly owned state. Existing desktop
   StageRealtimeChunk must still clone and leave its caller unchanged;
   only the server's fresh decoded candidate may use the owned path.
   On Advance/validation/command/commit/CAS failure discard candidate
   entirely. Keep final encode validation, no effects outside transaction.
   Compare old vs owned canonical JSON/receipts for 0-minute subsecond,
   one minute, 720-minute chunk, dawn, growth/retirement, feed fairness,
   hives, crop/collection, rollback, corrupt data, stale CAS and lost
   response replay; assert no input-byte alias and no shared mutable
   pointer. This removes one JSON round trip without relaxing validation.
4. **Auth lock and transaction contention:** Authenticate currently
   holds a global sessionMu across SessionByID SQL. For a future patch,
   snapshot grant under lock, fetch persisted session outside lock, and
   re-lock to verify exact grant unchanged plus current expiry before
   accepting. Refresh/logout invalidation must win local races; persisted
   digest prevents stale cross-process grants. Preserve existing per-
   session mutation serialization and test race detector plus PG witness.
   Storage.Apply holds a connection/row lock throughout domain work.
   For stale/replay-heavy traffic, consider a light locked metadata/
   ownership read followed by receipt/CAS check, then load snapshot only
   on fresh commands; adding a query can harm non-replay workload, so
   benchmark before changing. Existing receipt-first semantics and CAS
   must remain.
5. **Only after measuring:** optimize serialization/copies/SQL rows
   based on stage costs (e.g. validated JSON envelope avoiding redundant
   full reserialization, preserving strict validation and ownership).
   Prefer compact read/delta protocol or chunking only when larger
   endgame farms actually hit snapshot/network bounds. Do not weaken
   transactional storage, caller authorization or economic invariants
   to achieve a latency number.

## Metadata rerun and explicit developer bootstrap

Baseline `233738f` includes the lightweight FarmIDByOwner storage and
auth profile lookup. The team's 50-account burst with unchanged default
rate limiter completed 200 HTTP calls and 50 sow commands with no errors;
p95 /me 84.7 ms, /farm 618 ms, POST 401.5 ms, verify 269.3 ms. Lightweight
metadata alone did not meet the latency target. Measure stage breakdown
on this tree before any cache or owned-transaction changes.

The local-only `mmo-server` has an explicit optional `-perf-json` flag.
Run against the existing approved isolated development database and the
same loopback listener, fixture, concurrency and clock as the baseline.
The program emits one aggregate JSON report to stdout only after a
successful graceful shutdown (SIGINT/SIGTERM); failed startup, forced
termination or shutdown timeout emits no report. There is no metrics
endpoint and no change to database/listener validation, credentials,
auth quotas or gameplay.

The report includes fixed route groups `auth` (register/login/refresh/
logout), `me`, `farm_read`, and `farm_command`; unknown paths and WebSocket
traffic are not recorded. The `http.handler` span measures server-side
request duration, including response write, excluding the outer local-only
Host/Origin guard and client/network queue. Stage values are fixed
aggregate buckets, not request traces. Auth setup calls can be separated
from load routes, but later refresh/auth calls are aggregated into the same
auth group. Startup migrations and dummy hash initialization precede the
measurement, and whole-process pool/runtime counter deltas are captured
at initialization and graceful shutdown. Compare report's client latency
with load-driver p95, not with stage sum. No sensitive strings, request
paths, tokens, snapshots, SQL, or response content appear in the report.
