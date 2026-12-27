# Cozy Farm MMO V1 — Independent QA and acceptance

Base: `main-mmo@31743e13` (V12 offline reference). Online PRs target `main-mmo`, not `main`. This document defines test gates, not a claim that server features exist or have passed. Follow the release plan in order; prioritize correctness over a deadline.

## Threat model and invariants

The desktop client is an untrusted presentation layer. Modified RAM, clock, request body, token replay, duplicate/wrongly ordered messages, disconnection, and multiple sessions are expected. The server derives account identity from an authenticated session, owns all game state and time, validates every intent with the current farm snapshot, and calculates prices/yield from canonical domain data. A client may lie to itself visually; it cannot change the authoritative balance. A successful command atomically persists the new snapshot and immutable receipt. A read may expose only the caller's farm; peer presence has public actor ID and display fields only, no account token, private farm or inventory.

Security invariants: bounds on request/body/snapshot size, strict accepted JSON fields and enums, no arbitrary path/SQL from input, no plaintext password/token logs, least-privilege DB account, loopback/private DB and TLS for deployment. Auth rate limits must protect registration/login/refresh; memory-hard password hashing is not a substitute for rate limits. Ignore client-provided time, inventory, price, yield, level or identity; reject unexpected fields where protocol supports strict decoding. Use checked arithmetic and existing V12 caps. Rejected commands must not debit, produce, change revision, or create a successful receipt. Error responses must not expose DB/stack traces or allow account enumeration. Account creation/import must be atomic and dev import is not an ordinary player API.

## Reference test matrix

Each test runs against a disposable dev database (or expressly labeled fake for M0), generated accounts and synthetic farms. Capture exact SHA, schema migration version, host/OS, PG version, fixture size and command result. Never publish raw saves, credentials or token values. Assert postconditions against server GET + database/receipt checks where appropriate, not just HTTP status. An unimplemented endpoint is BLOCKED, not PASS.

| ID | Gate | Scenario / invariant |
| --- | --- | --- |
| AUTH-01 | M1 | Register two unique dev accounts; each gets distinct owned farm. Repeat normalized username: reject, no orphan account/farm. |
| AUTH-02 | M1 | No/invalid/expired token on /me, /farm, commands and town: unauthenticated, no state changes. |
| AUTH-03 | M1 | Wrong password, unknown username, malformed/oversize inputs: bounded generic errors, no sensitive logs. |
| AUTH-04 | M1 | Refresh rotates; old token cannot refresh again, concurrent refresh at most one winner, logout revokes session. |
| AUTH-05 | M1 | Alternate session/user cannot read or mutate another farm via ID in path, payload or forged account identity; no receipt leak to wrong owner. |
| AUTH-06 | M1 | Config secrets only via environment/stdin; no auth material in save, fixtures, traces, stdout or Git. Confirm local DB private; external release requires TLS. |
| FARM-01 | M1 | Login/GET exact snapshot/version/revision; restart server then re-login, persistent progress unchanged and no cross-account leakage. |
| FARM-02 | M1/M2 | Valid sow/water/harvest from authoritative position under fixed server clock: correct seed, water, growth, yield and capacity. |
| FARM-03 | M2 | Forged coin/yield/price/amount/level/client-clock fields cannot inflate results. Negative, zero, overflow, invalid crop/item, invalid range/coord, unknown type and out-of-reach action reject. |
| FARM-04 | M2 | Plant not mature, empty/invalid plot, occupied plot, insufficient seed/water/funds or full bag: no mutation and no consumption. |
| FARM-05 | M1/M2 | Same owner, command request_id and identical canonical request hash replay original response (even if current revision changed); same ID different content conflicts without mutation. |
| FARM-06 | M1/M2 | Two clients same farm and equal expected revision, distinct request IDs concurrently: exactly one successful mutation; other stale, refresh and use a new intentional ID only. |
| FARM-07 | M1/M2 | Force error before commit: snapshot and receipt both roll back; timeout/lost response after commit: retry same ID returns prior receipt, no double earn. |
| FARM-08 | M2 | V12 whole crop/animal production lots, partial collect, escrow and wallet boundaries conserve quantity. Compare authoritative read/receipt to offline reference, not local client memory. |
| TIME-01 | M1/M2 | UTC only; offline 1h/5h/24h/30d catch-up parity vs chunked existing River reference; re-login cannot apply elapsed time twice. |
| TIME-02 | M1/M2 | Client clock jumps/timezone/DST, request reordering and server clock regression do not accelerate growth or regress applied cursor. |
| SEED-01 | M1 | Dev-only manifest six fields, checksum/version mismatch, malformed save and validation errors refuse before DB write; dry-run no writes. |
| SEED-02 | M1 | V9→V12 migration through actual domain, backup source immutable, layout/IDs/timers/slots preserved, units/coins scale once; same import_id/hash replay one receipt, different hash/account-existing refuses. |
| SEED-03 | M1 | Real PG transaction failure mid-import rolls back account, farm and receipt; restart reads exact committed snapshot. Never import into an existing player farm. |
| CLIENT-01 | M1 | Native Ebitengine two separate dev users can register/login/show private farm; reload/reconnect and errors clear; no offline save touched. |
| CLIENT-02 | M2 | Lost response retry same request ID; stale refresh, unauthenticated refresh/logout, visible reconnect. Client cannot apply unconfirmed local economic changes. |
| TOWN-01 | M3 | Room capacity 50, 51st rejected or routed to other available room; concurrent admissions never exceed bound, leave/disconnect releases slot, reconnect cannot occupy two. |
| TOWN-02 | M3 | WS session auth and room membership checked; malformed/out-of-order moves, teleport/speed exceeded, invalid direction/portal rejected. Server position stays valid. |
| TOWN-03 | M3 | Snapshot cadence ~10Hz, movement 20Hz, client interpolation ~150ms, sequence monotonic across same room, reset on room change; no remote peers persisted in farm or leaked across channels. |
| TOWN-04 | M3 | Reconnect & server restart, moving peers appear/leave correctly, two native clients see each other and return to their original farm; no duplicate actor. |
| REC-01 | M4 | PostgreSQL restart after committed operation, graceful shutdown and backup/restore recover farm/receipt/revision; uncommitted operation absent. |
| REC-02 | M4 | Server restart with same DB, auth session policy enforced, no lost or duplicated command; malformed legacy save fails closed. |

## Measured load gate (M4)

Separate read, durable-write and town loads. Do not mix fake and PG results. Start with 2 clients as smoke, then 50, then 100 distinct accounts. Seed independent farms including representative large synthetic farms and fresh farms, not 100 sessions competing for a single account. Warm up 30s; sustain 60s at target ~1 intended durable farm command/s/account; record successful/expected rejected/unexpected failed operations independently. Run a separate same-farm concurrency/retry scenario, and separate 50/51 room-capacity test. For 100 town participants, use two rooms of 50. Run at least one mixed concurrent read/write/town scenario once fully integrated.

Record p50/p95/p99 end-to-end latency, successful commands/s, attempted commands/s, error rate by code, bytes transmitted, process peak/resident memory and CPU, PG connections and transaction/lock waits, snapshot bytes, WAL/IO, and observed row/receipt counts. The provisional local/LAN target is p95 durable command <150 ms, target throughput sustained and zero unexpected errors, no lost or duplicated goods/coins, no unauthorized cross-account reads; report misses honestly. HTTP read rate alone is not a durable command benchmark. Native 60 FPS evaluation is a separate two-client UI/renderer gate on target hardware; scripted simulation or cross-compile is not manual playtest. Choose a longer soak and representative network delay before wider release. Record limits of the machine and actual comparison baseline.

## Review and sequencing

M0: schema/protocol types and pure unit/contract tests, no real PG claim.
M1: actual PostgreSQL, account/farm save-load and seed import, two distinct desktop clients.
M2: all authoritative farm operations, exact V12 rules and offline/reconnect parity.
M3: actual authenticated WS and capacity/ordering, native two-client presence.
M4: benchmark 50/100 against real DB and room server; recovery and regression. Require reproducible local instructions, isolated DB/saves, exact commit, logs/aggregate results and final Dot-On approval. Never call the whole MMO complete on passing only a mocked endpoint, login or cross-build.
