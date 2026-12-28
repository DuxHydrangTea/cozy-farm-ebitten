# Storage V2 comparison: private farm writers

Source-only benchmark atop #91 base 41108c8cc12815f0c4da86b8c92ae02a689e1f42.
A separate opt-in test reuses the original mixed test's actual HTTP/WS and
cadence helpers. It does not modify the default mixed-town test, runtime
worker/tick/rate/auth settings, clock, user saves, or storage implementation.

## Reproduce

Use a newly initialized, otherwise idle local PostgreSQL cluster and database
ending in `_test`. Set COZYFARM_MMO_TEST_DSN without displaying or committing
credentials. The test refuses remote hosts/fallbacks, creates its own random
schema, verifies search_path, migrates, and drops only that schema. The HTTP
server binds 127.0.0.1 on an ephemeral port. A dedicated cluster (not merely a
dedicated schema) is required for meaningful WAL comparisons.

```sh
COZYFARM_MMO_STORAGE_WRITERS=4 COZYFARM_MMO_STORAGE_PROFILE=starter COZYFARM_MMO_STORAGE_RATE=burst go test -race -count=1 -v ./internal/mmo/server -run '^TestPostgresStorageWriters$'
COZYFARM_MMO_STORAGE_WRITERS=100 COZYFARM_MMO_STORAGE_PROFILE=starter COZYFARM_MMO_STORAGE_RATE=10 go test -count=1 -v -timeout 14m ./internal/mmo/server -run '^TestPostgresStorageWriters$'
COZYFARM_MMO_STORAGE_WRITERS=100 COZYFARM_MMO_STORAGE_PROFILE=large COZYFARM_MMO_STORAGE_RATE=burst go test -count=1 -v -timeout 14m ./internal/mmo/server -run '^TestPostgresStorageWriters$'
```

Run separate isolated schemas for each profile and rate (`10`, `20`, `50`,
`burst`). Use the same machine, PostgreSQL version and durability settings,
Go version/GC settings, concurrency and pool max20/idle10 for baseline and
V2. A schema-specific representation size query must be adapted for a new
physical storage schema, not silently compare incomparable columns. Retain
identical fixture, command, validation, runtime and metrics. The opt-in test
skips when clients are not specified. Fixture-only unit test can run without
PostgreSQL: `go test ./internal/mmo/server -run '^TestStorageWriterFixture$'`.

## Workload and proof boundary

* Fresh synthetic accounts register through real auth (2.3s spacing for 100
  users, respecting default IP limiter). Trusted test-only repository setup
  uses native validated checkpoint at the actual farm gate. Large profile
  inserts 8,500 wheat plants at cells that pass real CanCultivate, varying
  growth (0..0.9); no existing plot or gate-neighborhood cell overridden.
  This setup models a large legal saved state, not the economic cost or
  time of growing it. Validate, encode, checkpoint and decode the fixture;
  ordinary unit test independently verifies both profiles and actual sow
  target. Fixture creation/connection time excluded from measured phase.
* All private farm sockets are real TCP/WS, each authenticated own account,
  with fresh observed poses before admission. No fake time, client
  coordinates, direct command mutation, or disabled verification.
* One legitimate wheat sow per farmer on the existing prepared (59,96)
  target. Real GET (may settle UTC catch-up), native LockTool read-only
  witness, actual ARM/RELEASE/STATUS with exact generation and UUID;
  production worker performs impact. Existing helper verifies affected=1,
  durable next revision, seed conservation, planted target and native
  position/collision. Status-only transient 429/503 polling is counted;
  no mutation retry or concealed stale revision. A failed witness is a test
  failure, not a successful throughput result. Distinguish fresh client
  UUID receipts from internal pose/catch-up receipt rows.
* Burst admits all writers together; paced mode admits individual attempts
  using at least nominal client scheduler spacing, with no catch-up burst.
  Report observed admission span/rate and schedule-to-admission /
  admission-to-goroutine-start delay; admission is **not** TCP wire start
  or server arrival. One action per account (100 attempts, not a sustained
  indefinite 10/20/50/s). Report verified completion rate only.
* DB reads used by independent before/after witnesses are extra diagnostic
  load intentionally held constant for comparisons. They are not substitute
  gameplay commands. All receipt status, error and WS invariant counters
  remain visible; snapshot gap/tick metrics are actual observed frames.
  A late commit after measurement cutoff is not counted as verified.
* p50/p95/p99 nearest-rank, endpoint HTTP wall time, schedule/admission/start
  to receipt/completion, release-to-observed-receipt (includes cadence,
  status polling and internal waits). These aren't internal worker queue
  timings; pool wait is measured directly with database/sql aggregate wait
  count/duration, not inferred request attribution. Setup fixture codec
  timings separately label Decode including validation and Validate+Marshal;
  final Decode sample is the actual large fixture, not the starter input.
  They are standalone client-side fixture timings, not per-command server
  encode/decode instrumentation.
* pg_current_wal_insert_lsn delta is **cluster-wide inserted WAL** over the
  measurement window, including HTTP catch-up, background and maintenance
  activity. Divide only by durable gameplay receipt delta; do not present it
  as isolated per-SQL statement WAL. Record both logical JSON bytes and
  pg_column_size compressed payload sum plus total relation sizes (heap,
  index, TOAST) before/after. Relation size includes allocated pages and
  free/dead space. A zero or failed denominator is not a throughput claim.
* Server, clients, and PG are on one host. CPU/GC contention and local
  loopback exclude internet latency/rendering/FPS; no production SLA.

Record complete command output and exact commit/tree for each run. Compare
only runs with the same profile, achieved writer admission pattern and
settings, reporting both success and partial/failure outcomes.

## Matching storage V2 follow-up (required before release inference)

The sow workload touches a field and, on a real clock, may also settle
production. It cannot isolate a bag-only storage improvement. Add a
separately labelled matched workload using the existing canonical
`farm_process` recipe 0 (100 wheat to 3 rations in V12), one batch and
one explicit UUID. Seed exactly the same legal synthetic bag input on both
versions; preserve field state, timers, cursor, coins and other inventory.
Obtain an actual fresh owned GET and current stopped farm WS generation,
then send the mode-bound command through the normal server route; verify its
strict result and durable post-read bag deltas. If minute catch-up occurs
during a run, record internal receipt/cursor deltas and distinguish that
run from a no-catch-up bag-only witness; never freeze the production clock
or suppress a required simulation update. Same actor/session/replay and
wrong-generation rejection rules apply. Full owned GET and reconnect should
be independently timed on the same seeded states, not inferred from write
latency; verify decoded full state equality.

Preserve normal fsync, synchronous_commit, full_page_writes, WAL compression
and checkpoint settings. Record actual settings and PostgreSQL
`pg_stat_wal` deltas (wal_records, wal_fpi, wal_bytes; statistics flush
lag explicitly noted), and `pg_stat_checkpointer` timed/requested
checkpoint deltas where available. Cluster LSN remains the direct
inserted-WAL window measure; FPI/checkpoint counters provide context, not
an allocation of WAL to individual SQL statements. Do not disable
durability or force checkpoints to produce a favorable result. Use paired
warmed, repeated baseline and V2 runs in alternate order, with identical
fixture and oracle, report every failure and the spread across runs.

## Actual S0 100-writer baseline, 2026-12-28

The harness code was unchanged from local test commit `9312cad3aa7423ec264248e876b9440c016497c2` (same test-file blob `ce46fe80da906cd3930ff6d2bc43344901557672` in this PR). Actual isolated PostgreSQL 17.12, real TCP and production-cadence WebSocket, Go GOMAXPROCS=8, fresh synthetic accounts; one sow per account, not sustained throughput. Each profile used its own schema; normal DB durability, no production gate/rate/clock changes. All four schemas were removed and the isolated server stopped after the run.

| Profile | Verified gameplay receipts | Fresh at end | Verified/s (window) | Schedule to receipt p50/p95/p99 (ms) | Release p95 (ms) | Cluster WAL / verified gameplay receipt |
|---|---:|---:|---:|---|---:|---:|
| Starter paced nominal10/s | 100/100 | 100/100 | 9.68 (10.332s) | 395.04/428.23/702.00 | 354.71 | 13,773.76 B |
| Large 8500 plots paced nominal10/s | 100/100 | 100/100 | 9.61 (10.407s) | 785.41/832.93/882.48 | 670.74 | 66,441.92 B |
| Starter burst | 100/100 | 100/100 | 43.48 (2.300s) | 1745.88/2202.47/2253.86 | 1444.28 | 13,992.64 B |
| Large 8500 plots burst **FAIL** | 62/100 | 80/100 | 13.49 (4.597s) | 3137.22/3938.22/4110 (success only) | 2232.99 | 95,329.29 B (partial/failure workload) |

Paced starter: observed admission9.95/s, pool wait 0, cluster WAL1,377,376B, logical JSON total20,681,462 to20,684,562B. Large paced: observed admission9.94/s, pool wait0, cluster WAL6,644,192B, logical JSON89,978,038 to89,981,138B after setup catch-up. No internal receipt delta in either paced case. Large paced wrote roughly4.82x WAL per verified receipt.

Starter burst: scheduler admission span7.12ms (not wire arrival), pool wait405 acquisitions/5393.50ms cumulative, cluster WAL1,399,264B, no internal receipt delta. Large burst scheduler claim span0.084ms (not wire arrival), pool wait359 acquisitions/20,254.47ms cumulative, cluster WAL5,910,416B, 85 total receipt rows including 23 internal catch-up. Of 38 unverified attempts, 21 GET503, 13 ARM403, 4 pose/revision-readiness failures; 20 unexpected WS closures. No hidden mutation replay or weakened rate/cadence/validation. Large burst is a failed capacity witness; its successful-only latency and WAL denominator cannot be compared as if all 100 completed. These are local end-to-end measurements, not production SLA, network ping, or FPS. Match future V2 profiles and retain failures; require additional separate economic-only, full GET, reconnect, WAL FPI/checkpoint controls and profiling before deciding layout or claiming capacity.
