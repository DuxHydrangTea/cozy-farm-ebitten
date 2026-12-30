# OPT-MMO P1.1 — definitive ARM rejection

## Contract

An error status alone is **not** proof that an action never armed. The existing
`/arm`, `/release`, `/status`, and `/cancel` HTTP contract and JSON bodies are
unchanged. A new optional response header, `X-Cozy-Arm-Rejected`, is emitted only
by ARM after the owned receipt/hash/CAS checks have run, inside the locked
current farm lease, and after a definite refusal. The value binds the exact
request (including ID, base revision, type and payload), generation and code.
It is correlation metadata on the authenticated TLS/loopback API, not a bearer
credential and not usable as a gameplay command.

The allowlist is INVALID_ACTION, BAG_FULL, ACTION_BUSY for a different pending
UUID, and ACTION_COOLDOWN after the receipt/CAS check. A matching pending UUID,
receipt replay, stale revision, invalid lease, unavailable DB, generic HTTP
error, response corruption or ambiguous timeout must retain the intent. The
server does not create a tombstone for this completed refused ARM; a client
never retries ARM after sending it. The server still verifies and serializes
every admitted action. Old clients ignore the header and reconcile as before;
new clients connecting to older servers also do so.

The bound client checks the exact header, strict status/body, operation and
ticket correlation before resetting the tracker to Idle. It does not dispatch
a queued release/cancel edge for a rejected ARM, issue a status/cancel, or
reload the snapshot. A cooldown hint may suppress repeated tool attempts until
the local advisory deadline (at most 400 ms even under clock skew); it never
blocks movement. The authoritative server cooldown remains unchanged.

Status not_pending on a still-live original generation remains ambiguous:
the old ARM may be delayed. It still requires a verified cancellation
tombstone or replacement generation and the authoritative read. Cancel ACK
revision echoes the intent base, not the current snapshot; do not skip that
read. Committed outcomes retain byte-exact receipt checks, revision floor and
snapshot installation. None of this changes schema, prediction, lease
freshness, server action gates, or offline gameplay.

## Tests

- Service: 300 rejected requests on one lease do not consume tombstones, mint
  receipts or mutate state; valid tool afterwards, different pending UUID,
  same-ID collision, cooldown, stale revision, exact receipt replay.
- Client: strict proof, wrong generation/revision/intent/status/code, duplicate
  header, malformed body, stale callback, timeout, disconnect, release and
  status/cancel; existing cancellation tombstone and receipt tests.
- Opt-in desktop shell via real TCP/WS + PostgreSQL with an isolated owned
  schema, no GUI/GPU required: `COZY_MMO_REJECT_TIMING=1` and
  `COZYFARM_MMO_TEST_DSN` to a disposable loopback database ending in
  `_test`. Optionally set `COZY_MMO_REJECT_FIXTURE` to an authorized seed
  manifest for large-farm comparison. Old-server response proxy strips only
  the proof (not status/body), followed by 300 definitive refusals paced
  within the real rate limit. Neither snapshot nor credentials are recorded.

### Measured (Linux cloud, PG 17.12, actual loopback TCP/WS, scripted shell)

Authorized QA farm: 5,624 fields/1,185 objects, 631,134-byte snapshot.
Unproved response path: 1.064 s, ARM + status + cancel + GET.
Proof-enabled path: 300/300 terminal ARM refusals, p50 5.07 ms, p95 17.02 ms,
max 51.82 ms; 300 ARM, no status/cancel/release/GET. Same live generation,
unchanged durable snapshot, zero receipts. Inputs were paced at 135 ms so the
production 8/sec limiter remained enabled. This is action-unlock time, not
physical-key latency or native Windows FPS.

Project skills applied: input-systems' distinction between discrete input
edges and held state (queued release is cleared when the matching ARM is
definitively rejected, not replayed on another lease); save-systems' defensive
load/atomic authoritative writes (no local mutation or forged receipt).
