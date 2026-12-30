# OPT-MMO phase 3.2: negotiated cadence ACK and receipt (v3.0)

Approved direction from Dot-On: deliver the receipt-only stage before any
lossless projected delta (v3.1). This branch is **online-only, opt-in**, not a
default rollout. It does not change the database schema, command IDs, receipt
format, crop/livestock economics, authoritative move admission, or save files.

## Development rollout

Both endpoints must opt in, at process startup:

- Server: `COZY_MMO_FARM_WS_V3_SERVER=1`.
- Desktop: `COZY_MMO_FARM_WS_V3_CLIENT=1` while the existing farm prediction
  adapter is enabled. The existing `COZY_MMO_MOVEMENT_V1=1` kill switch still
  uses the legacy transport, regardless of this v3 flag.
- If either endpoint is OFF, the previously supported v1/v2 path remains
  available and all tool operations retain their existing HTTP transport.
  Negotiation offers `cozyfarm.farm.v3` and the existing prediction
  subprotocol in one opening handshake, not two competing live leases.
  A server selecting v3 must send a valid v2 private pose anchor; a malformed
  v3 stream closes without a retry/downgrade.

Do not enable either flag on current user installs merely because this source
is merged. Windows native input and the next exact assembled tree still need
their acceptance gate.

## Implemented transport

The client and server retain their one movement writer and existing movement
sequencing. V3 adds a separate tool request discriminator with strict
`op_seq`, generation, original request ID/base revision/type/payload. One
bounded action worker per negotiated socket uses the same service dispatch,
8/s per-account command bucket, exact bearer revalidation, account gate,
mode/fishing checks and actual movement lease as HTTP. Pose updates remain
latest-only; reliable events are a bounded FIFO, not pose messages. Queue
caps are 16 events, 256 KiB total queued event bytes (including in-flight
write), 128 KiB per event, 64 KiB raw receipt, 6 KiB action; movement still
uses its existing 256 B limit. Queue exhaustion closes the socket; there
is no silent discard of an acknowledged or committed operation.

The v3 operation union is `arm|release|status|cancel`. The native client
uses WS for original arm/release/cancel only. Its normal Status ticket first
checks a same-connection, same-intent committed receipt; otherwise status
remains HTTP, including recovery after reconnect. Cancellation for a
never-sent/unknown original intent may continue to use the HTTP tombstone
route. There is no automatic HTTP repost of an uncertain WS ARM/release.
The shared tracker, stopped witness, receipt validator (including the
locked surface witness), read floor, and read-installed FX are unchanged.

Reliable event discriminators:

- `farm_action_ack_v3`: exact operation sequence, live outer generation,
  explicit `ack_generation` (including zero for `not_pending`), original
  request ID/base revision, phase and server timestamps. Never a commit.
- `farm_action_reject_v3`: original ARM only, exact existing
  `FarmArmRejectionProof` and allowed error/cooldown fields.
- `farm_action_unknown_v3`: sanitized uncertain outcome. Async unknown
  events contain no op sequence, never authorize a new action. Repeated
  transient worker errors for the same request are coalesced.
- `farm_action_committed_v3`: exact farm ID, request ID, canonical
  cadence-v1 hash, base/revision/server time from the real receipt,
  `receipt_b64` equal to the exact stored receipt bytes, and
  `patch_mode:"receipt_only"`, reason `no_base|replay`. Asynchronous
  commits omit op sequence; synchronous replay replies include it.

V3.0 does not advertise unproven post-image metadata (schema, cursor,
projection version/hash or content digest) and accepts no patch or
`base_view_hash` fields. They belong to the separately gated v3.1
projected-before/after contract. It never sends raw private farm snapshots,
server-only seeds, or IDs from another owner's completion. The due worker
publishes as soon as the result returns from the existing account/farm
gate, not while a database lock is held, and not after the rest of a batch.
An old socket generation/session cannot receive a replacement's event.

Client verifies correlation, event sequence, exact receipt encoding and
metadata off Update. Commit received before the operation ACK supersedes
the delayed ACK. The desktop schedules the existing tracker Status ticket
immediately when a correlated receipt becomes available, then installs
only a full validated GET and applies the existing one-shot FX. This avoids
polling latency on the success path without treating the client or ACK as
authority. Older or unrelated asynchronous IDs cannot mutate the current
tracker. Timeout or malformed stream closes the lease and keeps the original
UUID for existing HTTP status/read recovery.

## Verification

Project-local skill consulted:
`.agents/skills/ebitengine-game/references/networking.md` — authoritative
state stays separate from presentation; bound queues and test actual two-peer
transport and session/reconnect behavior, rather than same-process mocks alone.

Real disposable loopback PG17 tests:
```
go test -race ./internal/mmo/client -run '^TestPostgresClientCadence(V3)?Runtime$' -count=1
go test -race ./internal/desktop -run '^TestMMOCadenceV3ShellPushPostgres$' -count=1
```
Use an explicit local `COZYFARM_MMO_TEST_DSN` pointing only to a test DB.
The harness creates and drops its own schema. Optional authorized local
seed manifest `COZY_MMO_V3_QA_FIXTURE` enables dense A/B; no asset, manifest,
private save, password or raw snapshot is bundled. Optional
`COZY_MMO_V3_MIXED_COUNT=50|100` runs mixed real socket/load verification
with paced registration and a longer test timeout.

On PG17 over loopback, on the 5,624-field/1,185-object QA fixture (631,134
bytes), eight real successful harvests per version, alternating order:
release→receipt p50 257.11 ms (v2) vs 235.03 ms (v3); max 1,267.67 vs
295.65 ms. ARM→validated full GET p50 306.13 vs 282.21 ms. 25 vs 2 HTTP
tool operations; both paths still use eight full GETs. V3 sends 16 tool
frames and receives 24 events (the other two status requests are actual
fallback under pending impact). Application JSON/body bytes (excluding
HTTP headers/WS framing/movement): v2 278,512 B total vs v3 283,984 B total.
Thus v3.0 reduces HTTP round trips/tail latency in this small sample, **not
total transmitted bytes**. The full compressed GET remains roughly 34 KB
per action; <1 KB/action requires the separate lossless delta. These are
cloud CPU/TCP/PG timings, not hardware FPS, native input latency or an
Internet/production throughput SLA. No claim of stable 60 FPS.

Fault proxy: mixed v2/v3 peers on one actual server; discard a RELEASE
before forwarding and a committed event before delivering. Original UUID
recovery after a fresh lease produces respectively zero and exactly one
durable receipt; the v2 peer's snapshot remains byte-identical.
