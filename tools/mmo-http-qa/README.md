# MMO local HTTP contract + load harness

Source-only independent QA, prepared against main-mmo base
31743e13ac5f0daddb11bc6792851fa1d67c3d62 (tree
ab8fe9acbb3ffd8bd62b39256dd42010f87c30d2). No backend implementation was
present in that base. Current confirmed HTTP contract uses /api/v1.

**No actual game-server result yet.** Local mock-harness-test.log is a
loopback synthetic httptest peer exercising the probe itself, NOT a benchmark
of the game server or PostgreSQL.

## Local usage

Only use a disposable local dev server and **test database** you own; this
creates 2 no-client-command or 4 write contract accounts, plus the requested load
accounts. It doesn't garbage-collect accounts or clean farms. Reset the local
test database after use. Do not aim it at production or relay its traffic.
Transport only allows loopback with explicit port, no proxy/redirect or DNS
resolution of external hosts. CLI requires explicit -allow-local-dev.
It generates ephemeral usernames/passwords/UUID request IDs; tokens, payloads
and snapshots are not written to disk or printed. No purchased art or save
fixture needed.

    go test -v ./...
    go vet ./...

Actual localhost server must already be started separately. Substitute the
real local port; no request to that address has been made by this prep.

    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 50
    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 100

Those commands measure **no client commands; possible sync writes**. GET /farm may lazily synchronize UTC production and advance revision/storage, so this is not a read-only database benchmark. For each account, one extra measured baseline GET and the usual GET /me + GET /farm permit an observed initial→final revision delta even at one round. Default 50/100 accounts produce 150/300 HTTP samples; no client command mutation/idempotency or command throughput is claimed.
Confirmed Cloud draft #64 fresh farm wheat sow uses row59 col94 crop_id0.
Only if that contract is installed on your local disposable backend:

    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 50 -type sow -payload '{"row":59,"col":94,"crop_id":0}' -conflict-payload '{"row":59,"col":95,"crop_id":0}'
    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 100 -type sow -payload '{"row":59,"col":94,"crop_id":0}' -conflict-payload '{"row":59,"col":95,"crop_id":0}'

No write runs unless explicit -type, -payload and -conflict-payload.
Default 1 round ensures each fresh farm can execute a nonrepeatable command.
Single write burst is NOT a sustained 60-second benchmark; repeated sow
at identical coordinates is invalid. Use -rounds 10 -interval 1s only for a
repeatable confirmed valid command and sufficient test resources; a sustained
benchmark requires separate valid payload sequence or mutation fixture.
Each round sequentially GETs identity, farm, sends one command, and GETs farm
to verify revision. All load clients start together. Setup/authentication
measured separately; contract accounts excluded from concurrent load.
To verify /api/v1/auth/refresh with same request ID/body after new access
token, add -refresh-replay in command mode after refresh is implemented.
Paths and JSON field projections configurable via go run . -help.

## Probe assertions

- Register, separately login, unique token/account/farm identity;
  account.id and farm_id match /me and farm owner; strict object snapshot,
  revision/schema numeric, time fields present.
- Anonymous requests fail with HTTP 401 and UNAUTHENTICATED error envelope.
- Command returns successful result with exact revision +1 and following
  GET /farm reflects commit.
- Identical request ID and body return byte-identical raw response (including JSON formatting),
  including original revision and server time. Same ID/different payload
  fails HTTP 409 REQUEST_CONFLICT; new ID/old revision fails HTTP 409
  STALE_REVISION, no mutation. Other farm identity/revision verified before
  and after; same UUID independently scoped to two accounts.
- Two parallel requests on one fresh farm with identical ID/body and same
  expected revision: both return exact same receipt, durable revision only
  increments once. Two parallel distinct IDs with same expected revision on
  another fresh farm: one success and one STALE_REVISION, one revision increment.
  Goroutines use a shared start barrier; backend arrival order is unspecified.
- Optional refresh+identical retry obtains new access token.
- Does not assume farm ID override, forged amount/coin exploit fixtures,
  arbitrary snapshot content or town socket protocol.
- Count requests/errors, nearest-rank p50/p95/p99/max per endpoint with
  body read, successful HTTP request/s and successful command/s. p95 command
  target <150 ms is evaluated only if the full expected sample set is complete,
  all checks pass and there are zero unexpected errors (not a latency exit gate).
  Incomplete results are diagnostic only: MetricsComplete=false,
  CommandP95TargetMet=null even when observed command timings were fast.
- Exit nonzero for correctness violations or incomplete requests. Errors omit
  returned response bodies, tokens, credentials and save data.

## Scope / limits

No actual game backend, real database, WebSocket town channel, desktop
GUI or deployed environment tested. Real latency/load depends on OS,
machine, database, persistence, snapshot size and backend implementation.
Use exact integrated server SHA and record those alongside CLI JSON result.
Mock tests include 50/100 distinct clients, parallel write race checks,
refresh retry and a negative control deliberately violating idempotency.
Their timings are **not** a target-server result.

## Account provisioning and auth throttling

Account creation/login uses -setup-workers 2 by default (1..8 supported).
That matches the default server KDF concurrency, rather than bypassing
authentication or password hashing. Setup is separate from gameplay load.
A 429 causes setup to fail by default; inspect SetupErrors, SetupFailures,
SetupRateLimited and SetupRetried in JSON, not the gameplay Errors field.
For acceptance, **do not raise/disable the default IP or KDF limiter**. Use
client-side global provisioning pacing even in a disposable dev environment.

Optional bounded provisioning-only backoff:

    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 50 -setup-workers 2 -setup-request-interval 2.1s -setup-retries 2

Retries default 0 and max 5 per register/login request. Retry only explicit
JSON HTTP 429 responses, reusing the same provisioning body. Standard
Retry-After delta-seconds/HTTP-date is respected; missing header uses
-setup-retry-delay (1s default). Invalid headers or delays greater than
-setup-retry-max-wait (30s default, up to 1m) stop rather than shorten a
server delay. Transport errors and ambiguous responses are not retried.
No gameplay or successful registration retry. See mock-harness-auth429-test.log
for the controlled backoff/negative tests, not backend performance.

-setup-request-interval (default 0 for tiny tests) spaces client admission claims for every register/login
request globally across workers, including 429 retry attempts. The gate claim
spacing is not measured wire-write or server arrival spacing: a goroutine may
be descheduled or wait on transport after claiming. For one
loopback IP and the default 30 requests/minute limit, use **at least 2.1s**
between starts. A 100-client write run provisions 104 accounts, 208 auth
requests (~7.25 minutes plus normal server/auth time). Start with a quiet
limiter window; other activity on that IP can still count. The auth policy
remains untouched. SetupRequestIntervalSeconds reports the configured minimum client admission
gap, not measured HTTP start or server arrival spacing. Mock tests assert
monotonic admission claims including retries, and log observed mock-server
arrival gaps only as informational diagnostics. Setup is reported separately;
no provisioning pacing or sleep runs inside measured gameplay requests.
See mock-harness-setup-pace-test.log for controlled concurrent pacing tests.

## Revision observations and provisioning completeness

SetupAccounts is successfully provisioned/identity-verified accounts, not
merely the number requested. SetupAccountsPlanned is the expected total
(including excluded contract accounts). A register success followed by login
failure may leave a test DB account behind, but counts as unsuccessful setup.

For every completed load account, observe the first and final farm revisions,
reject regressions and count acknowledged successful client commands. In write
mode a command receipt must advance its expected revision exactly once; the
verification GET can have a later revision due to lazy UTC synchronization.
ObservedRevisionDeltaSum/Max and RevisionChangedAccounts summarize the
observed deltas; ObservedCommandWrites counts the included successful command
mutations; PossibleSyncDeltaSum/Max and PossibleSyncChangedAccounts report the
nonnegative remainder (revision delta minus command acknowledgements). This is
**possible sync/revision activity, not a direct DB write count or attribution**;
no visibility into writes prior to the first observed baseline. Partial load
accounts without complete pairs are excluded and MetricsComplete is false.
The isolated sequential/race receipt assertions remain strict: if unrelated
clock sync happens in that small assertion window, the contract is not proven
from that run. Run those assertions with deterministic time where possible,
never disable the actual server rate limiter to force acceptance.

## Optional finite paced sow probe

The existing default burst and no-client-command modes are unchanged. For a
separate interim HTTP load experiment against an exact local development build
with disposable test DB, use 100 isolated load accounts and one confirmed valid
wheat sow per farm. Four additional contract accounts are excluded from load.
Repeat across rates with fresh generated accounts, never reuse a real farm:

    go run . -allow-local-dev -base http://127.0.0.1:8080 -clients 100 -setup-request-interval 2.1s -type sow -payload '{"row":59,"col":94,"crop_id":0}' -conflict-payload '{"row":59,"col":95,"crop_id":0}' -paced-command-rate 10

Change the last argument to 20 or 50 for separate runs. Optional
`-paced-farm-get-interval 1s` adds staggered periodic GET /farm requests
during the finite scheduling window; allowed 1s..1m. Polls and commands never
overlap on the same account. Slow polls are not replayed as a catch-up burst.
An account prioritizes its scheduled sow after completing any in-flight read,
then resumes polling until the scheduling window ends. No polling after a
failed command/read. Every posted command has a fresh serialized preflight
GET immediately before it and a verification GET after acknowledged success.
If a legitimate UTC catch-up still races the request, a stale rejection is
counted, and the command is **never retried** (nor is a transport ambiguity,
429, or any other gameplay failure retried). No artificial clock or yield
adjustment. The paced phase has an overall context bound of planned span plus
three per-request timeouts and one second.

The schedule assigns one slot per account at offsets i/rate beginning at zero.
These are target transaction starts (including the preflight GET). The global
gate spaces **client admission claims** by at least 1/rate, never holding the
lock during HTTP and never spending expired slots. An admitted goroutine can
still be descheduled before writing its request; HTTP connection pooling,
transport, and server processing can change arrival order and spacing. We do
not measure first wire write or server arrival. The observed admission rate is
therefore not a measured network dispatch rate. Delays before the claim are
included in ScheduleToAdmissionDelay. The 100-action schedule spans nominally
9.9/4.95/1.98s at 10/20/50 respectively; **this is not a sustained test**, WS
test, or evidence of 100 users playing simultaneously in town.

The additive `Paced` JSON section includes:

- ScheduledCommands, AdmittedCommands (claims), CompletedAttempts (HTTP calls
  returned, including failed HTTP/transport attempts), skipped and stale counts.
- Per synthetic index (no identity): ScheduledMS, AdmissionClaimMS and
  HTTPAttemptCompleteMS offsets from phase start, HTTP status (0 without
  response), and outcome (skipped/error/stale/acknowledged/verified).
- PlannedAdmissionSpanSeconds, AdmissionSpanSeconds, CompletionSpanSeconds,
  ObservedAdmissionClaimsPerSecond and ObservedCompletionAttemptsPerSecond
  (N-1 divided by the respective first-to-last event span, zero if no
  meaningful span). Top-level CommandsPerSecond instead counts semantically
  verified commands over the entire gameplay window.
- ScheduleToAdmissionDelay p50/p95/p99/max includes preflight and account
  scheduling/gate delay; endpoint metrics separately report HTTP client
  request latency (body read included). HTTPStatusCounts are per endpoint
  and status, with 0 for no response; ErrorCounts classify request failures.
  Optional actual polls counted separately; no hidden setup requests in load.
- RevisionAcknowledgedCommands counts 2xx response with accepted revision +1;
  SemanticallyVerifiedSowCommands counts only the fully verified sow. A 2xx
  response and revision +1 is only a revision acknowledgement, **not**
  semantic success. Before POST, require V12 snapshot, an existing tilled and
  unplanted target and at least one matching seed. Require envelope schema_version=12, reject duplicate JSON keys in
  paced payload/receipt/farm response (including nested snapshot); require
  exact result object containing only affected=1
  and a later owner-verified snapshot with the exact requested crop planted
  at row*200+col, no bare flag and exactly one matching seed consumed (zero
  may omit the bag map entry; wheat crop ID zero may be omitted). Unknown or
  malformed projections fail closed; no retry. This is a narrow V12 sow
  semantic check, not a full-state differential audit.
- Any skipped, stale, failed or unverified command makes MetricsComplete false
  and suppresses the p95 target verdict. Read/semantic failures are visible in
  counts and failures, not ignored.

The default authentication limiter, transport pool and per-request timeout
remain untouched. Mock tests demonstrate scheduler/account isolation, read
serialization, catch-up revision accounting, explicit stale failure without
retry, and cancellation; they do not measure actual server or PostgreSQL.
The small `testdata/v12-sow-projection.json` contains only the relevant fields
of a fresh synthetic farm created with real domain.NewFarm at 2026-12-28T00:00Z,
then domain.Execute of the confirmed sow at the same UTC instant, retaining
the authoritative result. It is not a personal save or live server response.
