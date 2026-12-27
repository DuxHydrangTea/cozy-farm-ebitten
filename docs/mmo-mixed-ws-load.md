# MMO mixed WebSocket / cadence load witness

Opt-in, source-only diagnostic on #85 exact
19913991da416fffbb9a115277989ae14c7ec507
(tree ae772f902ad9bef05fb438566c685d8a9828ca37).
No runtime code, limits, schema, auth, offline main, save or asset changes.

## Reproduce

Run from a Go project checkout with a **disposable loopback PostgreSQL
database ending in _test**. Set COZYFARM_MMO_TEST_DSN in the environment
using local credentials; do not commit or print the DSN. The test
creates and verifies its own random schema, migrates, and drops only
that schema. The listener binds 127.0.0.1 on an ephemeral port.
No access to real accounts/saves. Without the explicit client count
the test skips.

```sh
COZYFARM_MMO_MIXED_CLIENTS=4 go test -race -count=1 -v ./internal/mmo/server -run '^TestPostgresMixedWSLoad$'
COZYFARM_MMO_MIXED_CLIENTS=100 go test -count=1 -v -timeout 14m ./internal/mmo/server -run '^TestPostgresMixedWSLoad$'
```

Set the commands' environment equivalent on Windows. Pool max20,
idle10, lifetime15min match #85 server; auth options, IP/account
rate limits, server ticks, workers and validation unchanged.
SystemClock uses real UTC. Smoke is race-instrumented; full measurement
is non-race. Register unique synthetic players at 2.3s pause between
requests so the 30/IP/min auth limit is respected; setup time is separate.
An isolated trusted fixture uses the native CheckpointPose and repository
transaction to place each starter farm at the **actual** authored town
gate. No client coordinate endpoint or runtime test bypass.

## Cohorts and correctness

* Each account opens a real authenticated farm TCP/WS, joins a town
  room through the portal route and opens a town WS. The first 50 choose
  town-001, next 50 town-002; all must observe their exact initial room
  membership. No socket mocks, fake snapshots or rate-limit changes.
* Hold 100 live town clients for 60s, with 80 movers (staggered
  cardinal/stop inputs every 750ms) and 20 idle at arrival.
  Validate per-client snapshot shape, self membership, duplicate IDs,
  original room isolation and max 50, authoritative position/swept
  cardinal collision and speed bound.
* Twenty players (ten per room) walk down the authored exit lane; wait
  for observed portal reach/idle, call leave, see old socket close, and
  open actual private-farm WS. This transition takes real time and is
  measured separately. Require each remaining town socket to observe
  the new exact 40+40 counts. All 100 accounts remain connected in
  mixed phase 120s. At 4 clients smoke durations are 6s and 18s.
* Five rounds, 22s apart: each of the 20 farm clients has a scheduled
  start separated by 250ms. Real GET, authoritative WS revision
  readiness, exact-generation arm, release and status on a
  canonical UUID. Native ready plots: sow wheat (59,96), water,
  sow (59,97), water, hoe (58,98). Verify committed receipt revision
  and affected count, durable seed conservation and plotted/watered
  state, private gate pose. This deliberately exercises **100 tool
  actions**, not 100 simultaneous tool commands or all 73 command types.
* After mixed window, while other WS run, five returned farm clients
  close/open with the same authenticated account, require new
  generation, resolve original UUID with byte-exact receipt, and
  require deliberate fresh stale-generation ARM to be denied (403).
* No mutation retries. A status 429/503 is counted and polled using the
  original UUID only; status is not a new command. Unexpected statuses,
  errors, skipped actions, lost socket and invalid witness are failures.

## Measurements and limitations

HTTP times include TCP client read; p95 is nearest rank, each endpoint
status counted, including expected explicit stale-generation rejection.
Report schedule→start (client pacing/queuing), release→observed receipt,
start→receipt and schedule→receipt. Receipt polling is part of observed
e2e. This is not a direct instrumentation of internal worker queue time;
no inference of precise server-only queue latency is claimed.

Reported WS receive gaps, tick deltas and effective tick progression
are from actual snapshots on each stream. Farm coalescing may skip
snapshots while a durable tool transaction owns its lock. Report
live-socket count every 250ms (fresh snapshot within 1s). PostgreSQL
pool wait counters apply per phase, not individual requests.
Actual server and synthetic clients run in the same process on one
host; CPU/latency includes client instrumentation and GC and does not
model remote RTT, bandwidth, physical desktop FPS, UI, or indefinite
uptime. Presence means a fresh socket frame, not 100 independent human
users. No claim of a production SLA or unlimited concurrency.

## Observed result, 28 Dec 2026 (VN)

Runtime: exact #85 tree above, Debian cloud host (9 logical CPUs,
approximately 10 GB RAM), PostgreSQL 17.12 local. Both schemas were
cleaned and PostgreSQL was stopped cleanly. No real saves or assets.
Setup correction before the smoke: empty channel was rejected 400;
the harness now uses the required explicit channel ID. No server
changes or lowered validation.

**4-client race smoke**: 29.56s test, four clients live during both
phases, 1 actual portal exit, 5/5 committed actions and one verified
reconnect with old generation denied. Town gap p95 ~101ms, farm
gap p95 200ms while active transactions coalesced updates;
schedule→receipt p95 923ms. Five status requests returned transient 503, all actions recovered
by status-only polling, not a mutation retry.

**100-client non-race**: 453.07s test, setup 100 registrations in
250.29s; 100 authenticated farm and town admissions. Observed two
50-player rooms, 100/100 fresh WS during 60.22s (240 samples);
20/20 actual portal exits, 40+40 town and 20 farm, 100/100 fresh WS
during 120.03s (479 samples); 100/100 cadence actions verified
(40 sow + 40 water + 20 hoe), five successful same-session reconnects
with exact durable receipt and five deliberate old-generation ARM 403.
20,592 movement input writes and 180,990 measured snapshots.
No unexpected closes, room duplicates/leaks, collision/speed or
revision/conservation failures. Nine transient status HTTP 503
recovered by status-only polling, no 429, no mutation retries. Pool
wait counters were zero in both measured phases.

| Metric | Samples | p95 | Max |
| --- | ---: | ---: | ---: |
| Full-town snapshot gap | 59,824 | 100.95ms | 300.10ms |
| Mixed town snapshot gap | 96,803 | 101.01ms | 207.36ms |
| Mixed farm snapshot gap | 24,158 | 101.12ms | 300.85ms |
| GET | 100 | 71.93ms | 107.73ms |
| ARM (incl. expected 403) | 105 | 7.79ms | 13.49ms |
| Release | 100 | 7.05ms | 8.97ms |
| Status (incl. transient 503) | 114 | 8.71ms | 14.73ms |
| Cadence scheduled→start | 100 | 1.09ms | 7.16ms |
| Cadence release→observed receipt | 100 | 519.96ms | 654.08ms |
| Cadence scheduled→receipt | 100 | 553.83ms | 804.72ms |
| Portal travel e2e | 20 | 637.46ms | 682.00ms |
| Reconnect e2e | 5 | 88.70ms | 88.70ms |

Effective full-window town tick median 19.97Hz, mixed town 19.98Hz,
mixed farm 19.99Hz (full-window farmer streams; short reconnect
segments can produce boundary noise in rate estimates).
This establishes a bounded 3-minute mixed capacity witness for this
exact runtime/host/paced workload, **not** a production claim, 100
mutating farms simultaneously, rendering FPS, or all-day uptime.
Worker scheduling and SQL delay are not independently instrumented.
