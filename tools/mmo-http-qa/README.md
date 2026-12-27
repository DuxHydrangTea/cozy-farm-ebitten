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
creates 2 read-only or 4 write contract accounts, plus the requested load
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

Those commands measure **read-only** authenticated GET /me and GET /farm.
They do not test command mutation/idempotency or report write throughput.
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
- Identical request ID and body return semantically identical JSON response,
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
  target <150 ms reported separately (not correctness exit gate).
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

-setup-request-interval (default 0 for tiny tests) spaces every register/login
request globally across workers, including 429 retry attempts. For one
loopback IP and the default 30 requests/minute limit, use **at least 2.1s**
between starts. A 100-client write run provisions 104 accounts, 208 auth
requests (~7.25 minutes plus normal server/auth time). Start with a quiet
limiter window; other activity on that IP can still count. The auth policy
remains untouched. SetupRequestIntervalSeconds is reported separately;
no provisioning pacing or sleep runs inside measured gameplay requests.
See mock-harness-setup-pace-test.log for controlled concurrent pacing tests.
