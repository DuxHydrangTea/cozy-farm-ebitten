# Authoritative MMO tool cadence (M2 core)

This source-only lane requires #74 movement and #80 PostgreSQL migration 003.
No offline save format, prices, harvest quantities, web deployment or
listener change. The M2 transport must explicitly instantiate
`farmservice.NewWithCadence(repo, clock, CadenceOptions{ImpactGate: ...})`.
`New` remains the isolated M1 constructor for existing tests/backend; **do
not expose a legacy service or direct tool mutation path for M2 players**.

## Native timings and typed intent

River desktop runs at Ebitengine's 60 TPS. `poseTicks=4`, full swing
`6*poseTicks=24` ticks (400 ms), seed landing at 16 ticks.

| Tool intent | Native impact | Recovery after impact |
|---|---:|---:|
| hoe/clear (including tree)/strike_surface | 4 ticks = 66.667 ms | 333.333 ms |
| water/harvest | 8 ticks = 133.334 ms | 266.666 ms |
| sow | 16 ticks = 266.667 ms | 133.333 ms |

Impact duration rounds up to the next nanosecond. Scheduler dispatch is
never early; at a healthy 20 Hz worker cadence the actual scheduling delay
may add up to 50 ms, plus queue/SQL time. Recovery is measured after actual
successful mutation/commit, so late jobs cannot compress the next swing.
Water charge is `min(owned level, floor(server held duration / 400 ms))`
(cap 0–4). The native footprints are 1×1, 3×1, 3×3, 3×5, 5×5.
Use River's own target ordering, eligibility, tank consumption and item
yield, not client supplied quantities, list of tiles or tool level.
The first movement-integrated version freezes pose from arm through
impact/recovery. Offline soft aiming movement during hold can be supported
later by an explicitly gated server implementation.

Use **protocol.DecodeToolAction(io.Reader)** for each arm/release/status/
cancel message. It validates the exact four-key envelope, input size, UUID,
UTF-8, duplicate/unknown/null/wrong-case fields, and uses the existing
strict typed decoder on the inner payload. It does not relax the generic
request/response DTO schema. Each call echoes precisely the original intent:

```json
{"request_id":"00000000-0000-4000-8000-000000000001","expected_revision":0,"type":"water","payload":{"row":59,"col":94}}
```

Types: `sow` (requires crop_id as owned-selection intent), `water`,
`harvest`, `hoe`, `clear`, `strike_surface`. All others reject; the
legacy `water_pattern` with client charge is not permitted. No client
session, generation, coordinates other than target, amount, timestamp,
hold duration, charge level or server tick. The transport obtains
authenticated owner/farm/session and its opaque server-side MovementLease.

The canonical cadence-v1 fingerprint includes UUID, base revision, tool
type and normalized typed target/crop. It does not include server
observation, charge, tool upgrades, pose or session/generation. M1
receipt hashes remain unchanged for M1 commands.

## Service / transport contract

- `ArmAction(ctx, owner, farm, session, lease, req)` reserves one pending
  intent for the current lease; an existing receipt wins before lease or
  cooldown. The #80 no-op transaction (sentinel rollback) checks owned
  receipt/revision/cooldown; it never writes on arm. A matching retry
  returns the existing pending state without restarting time. Different
  UUID while busy is rejected; changed intent under the same UUID conflicts.
- `ReleaseAction` binds the original canonical intent, exact authenticated
  session/lease and the trusted monotonic elapsed time. A duplicate release
  returns the original impact deadline. No tool result at release.
- `CancelAction` before impact cancels the exact lease's pending intent.
  After impact is due it returns scheduled (worker or authoritative lookup
  determines result). A fresh move before impact cancels; after due, movement
  is held. Stop is allowed. A bounded ten-second arm or five-second dispatch
  timeout cancels safely. Logout/mode exit/handoff cancels the pending
  action, not a committed receipt. A cancel for an absent UUID on the exact
  live lease records a canonical intent tombstone and returns cancelled.
  Late ARM/release cannot revive it; changed intent conflicts. A delayed ARM
  may instead be denied by a newer durable revision/cooldown before the
  tombstone check; STATUS/CANCEL on the exact lease confirms cancellation. At most
  256 cancellation tombstones per live generation (one slot reserved
  for pending), never evicted. At capacity, new ARM/absent cancel returns
  ErrActionLeaseExhausted (`ACTION_LEASE_EXHAUSTED`, HTTP 409, no retry_at):
  reconnect to invalidate the old generation, then STATUS the old UUID;
  never ARM it again.
  Successful receipts are durable and need no tombstone. A new lease
  starts fresh history; the server's generation counter has a randomized
  process start to prevent predictable header reuse after restart.
- `StatusAction` performs the owner/hash/base receipt lookup under the
  farm lock. Same-account exact committed receipt is recoverable across
  session/generation/process restart, even in cooldown, without consuming
  pose or recovery. Pending timing is only available to the exact active
  lease. `not_pending`/cancelled indicates durable lookup found no receipt
  and no matching worker can later execute. However, not_pending is not
  proof against a delayed HTTP ARM on the same live generation: confirm
  cancelled with exact-generation CancelAction or invalidate that lease.
  Storage failure is unresolved, never a terminal absence. Do not
  auto-re-arm/release upon reconnect. Transport binds arm/release/cancel
  to exact canonical uint64 generation header and server-owned lease;
  missing/mismatched generation uses zero lease for durable lookup only.
- `ActionOutcome` is a strict union: **Ack** or **Receipt**. Ack is
  `protocol.FarmActionAck` with type farm_action_ack, request_id,
  generation:uint64, phase armed/scheduled/cancelled/not_pending,
  revision=expected_revision, server_time, optional impact_at/expires_at.
  Generation zero denotes absent pending. A committed receipt must be
  sent verbatim (`Receipt.Response`), correlated with the original UUID;
  do not marshal ActionOutcome as an economic result. A pending ACK
  cannot be used as proof of sow/harvest success.
- `RunDueActions(ctx, limit)` is called from separate fixed-count bounded
  worker(s), not `TickMovement`. It scans due actor intents, claims one
  under the farm lock, releases that lock, calls the mandatory synchronous
  `ImpactGate(ctx, ownerID, farmID, sessionID, run)` and acquires the farm
  lock again inside run. The gate **must** take the server account lock
  and verify live auth/mode/admission before invoking run exactly once.
  Account→farm lock order avoids logout/handoff deadlock. Gate failures
  do not execute SQL mutations; verified storage.ErrUnauthenticated /
  ErrForbidden cancels; temporary failures retry within expiry. Returned
  ActionCompletion includes farm ID, generation, UUID, receipt or error.
- Every new direct tool mutation through Command/CommandForSession (and
  combined CommandForMode's shared callback) rejects ErrCadenceRequired
  when cadence is enabled, after legacy receipt lookup. Non-tool
  mutation cannot alter an actor with a pending swing. HTTP/WS must use
  only the cadence-enabled service instance. Status can be authorized by
  owner even without a current movement lease; actual release/impact
  requires exact session/generation. Mode gate still belongs to transport.
- Acknowledgement latency and durable commit latency are different
  measurements. The no-op receipt probe uses the existing safe storage
  transaction; optimize to an owner-verified read path only after profiling,
  not by skipping replay/CAS. No SQL on movement tick, no sleep under a
  lock, no unbounded goroutine or request replay queue.

## Impact / durable invariants

Lock the native target, owned upgrade, exact server pose and tool witness on
arm. At impact the worker rechecks lease, auth, monotonic deadline/expiry,
revision and pose. Inside the single storage ApplyWithCooldown transaction,
validate current state and trusted UTC catch-up, attach server pose, recheck
target/witness and call native use exactly once. For surface require actual
32px line of contact, same ID/anchor/remaining, valid bag and one
StrikeSurface call; clear cannot silently fall back to surface mining.
For field tools anchor reach is 64px; use actual native target footprint and
owned inventory. Hoe uses the initially ready upgraded cells and revalidates
them. Water uses measured level, native nearest-first targets and exactly
the tank units consumed. Reap/strike reward quantity is server-derived only.
No new prices/yields or offline state changes.

The validated candidate, revision, byte-exact receipt and UTC recovery
metadata commit together in #80. A rejected or failed command does not
consume a durable cooldown. A committed retry never reads the recovery
clock or executes its callback. Actor publishes new geometry only after
commit, keeps in-process monotonic recovery, and reads persisted recovery
when opening a new lease. Uncertain result freezes stale geometry and
requires authoritative receipt/read reconciliation. A stale rev/target,
clock rollback or canceled lease cannot mutate. Background pose checkpoint
is deferred while a bounded pending action exists; newer actual catch-up
revision invalidates the old lock rather than updating its base revision.

The transport owns auth and mode gates, request rate/concurrency/queue cap,
bounded worker scheduling and client integration. Do not claim public MMO
readiness from this core patch alone.

## Native HTTP transport (diagnostic candidate)

The cadence-enabled development constructor NewCadenceTownHTTP is required
by cmd/mmo-server. It starts four fixed workers at 20 Hz, at most two due
claims per worker scan; no queued ticks, no database work on the movement
ticker. Each due callback acquires the same account gate as command,
portal and logout and reauthenticates the exact live farm socket bearer;
the farm service then revalidates the generation and pending intent.
A busy or unavailable gate is retryable; no mutation is fabricated.

POST /api/v1/farm/action/arm, /release, /status, /cancel all take the same
strict ToolActionRequest. Arm/release/cancel echo the canonical decimal
X-Cozy-Farm-Generation header; status may omit it after disconnect. Missing
or stale lease correlation cannot create a new action: it can recover an
owner-owned committed receipt, and pending operations require the exact
live lease. The header is not authority. A malformed header rejects.
HTTP 200 is either FarmActionAck or byte-exact committed receipt, never
both. ACTION_BUSY and CADENCE_REQUIRED are conflicts; ACTION_COOLDOWN is a
conflict with error.retry_at UTC. Other errors retain existing generic
envelopes. No token, pose, time, reward, or generation is trusted from
client input. A client must preserve the same UUID on ambiguous response,
never auto-arm after reconnect, and obtain terminal cancellation/replay
proof before issuing a different intent.

The M1-only constructors remain for isolated legacy witnesses, not the
default development binary. This diagnostic branch is not a public
deployment or complete native gameplay acceptance.
