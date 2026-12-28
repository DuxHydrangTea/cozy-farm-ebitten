# Exact-account admission gates

The previous 1024 FNV hash stripes could reject one account because an
unrelated account held the same stripe. This patch replaces only admission
serialization; no auth/rate/validation policy is relaxed. A gate is keyed by
the exact authenticated AccountID (maximum 128 bytes). The registry is capped
at 1024 distinct held/waited accounts, with immediate removal of idle entries.
Busy same-account requests (including different sessions) and actual capacity
exhaustion still fail closed with the existing retryable unavailable result.

Ordinary try-acquire never waits or retains a rejected key. A short mutex
protects registry membership/holder/waiter counts, not DB, auth, room or farm
work. Release closures are exactly-once/idempotent, and exact entry identity
prevents stale releases from affecting replacement entries. Waiter presence
pins an entry. Trusted notification of an already durable revoke can wait
contextually for the exact account; 128 cleanup admission slots bound
registered waiters, excess trusted callers wait without map entries. Waiting
cleanup has priority over ordinary same-account admissions and over new
account admission at actual capacity pressure. No goroutines spawned by the
registry, no per-account workers, no idle eviction race. Internal cleanup uses
server lifetime context rather than arbitrary request timeout: valid events
are not discarded under normal capacity pressure. Shutdown cancels waits and
live sockets via the existing lifecycle. Ordinary HTTP logout still fails
busy BEFORE durable revoke, then reauthenticates under its exact held gate.

All current join/leave, farm and town WS admission/reconnect, farm GET/commands,
HTTP logout, trusted cleanup, and cadence tool impacts use the same registry.
Existing generation-safe socket cleanup and movement ticking remain unchanged.
Gate releases precede long socket streaming and HTTP output. On handler panic,
deferred release is safe even after explicit early release; ownership is
transferred from admitFarmHTTP to its caller only after reauthentication.

## Integration recipe
- #84 conditional GET: keep existing h.admitFarm then defer exactly-once
  completion (or nil-able deferred closure as in http.go). Explicitly release
  before projection/JSON; full and conditional reads use identical gate path.
  When fusing conditional header branch, ensure its handled return has already
  released; clearing caller's local done closure or idempotent call is safe.
- Future fishing/indoor mutations or trusted timed impacts acquire this same
  exact account gate once, after principal/rate checks and before reauth or
  mode/lease/CAS actions. No nested acquisition while already holding it.
  Trusted cleanup may block only outside all farm/room/socket/auth locks.
- Maintain account gate -> farm movement entry / room / short socket map
  synchronization -> DB order already used by each action. Existing cadence
  scheduler must release its farm lock before calling impactGate. No global
  registry mutex across any external or storage call. Movement/room ticks and
  generation-safe disconnect cleanup do not acquire the account gate.

## Evidence and limits
Forced old-FNV collision uses generated test UUIDs in actual authenticated
TCP requests through the integrated handler (synthetic auth/repository):
holding A returns A and alternate A 503, while unrelated same-old-stripe B
GET succeeds; both A requests succeed after release. Cap/cancel/cleanup
priority, trusted durable notification completion, repeated releases, and
concurrent churn prove no retained entries. This is a correctness witness,
not a 100-account PostgreSQL throughput result; rerun the matched prior warmup
and load after merge preparation with unchanged admission/rate settings.

## Fusion with fishing and indoor modes
The fused branch preserves the existing farmReadMode/indoor refresh hook,
town socket principal+bearer capture, fish mode authorization and cadence
callbacks. Fishing worker/action and indoor socket admission are ordinary
try-acquire users. Only fish-enabled farm/town WS input must wait: a separate
256-slot budget (matching the live socket limit) allows one pending input per
socket without consuming the 128 trusted cleanup slots. Context is the live
socket; check cancellation again after acquisition, before native generation-
checked motion/cancel-fishing callback. A fresh valid input already admitted
may linearize before later cancellation. A canceled queued input never moves
or cancels an attempt. Registered trusted cleanup waiters outrank inputs at
both an exact account and actual capacity exhaustion. No registry lock across
motion, room/farm locks or database work.

Fish-enabled socket cleanup uses owning server context, not canceled socket
context; ordinary disconnect must first cancel only its own fishing attempt
under the account gate. On server shutdown the wait returns canceled and
fishing work is skipped, but exact-generation room Disconnect/farm
CloseMovement and routing removal still run. Fishing workers observe the
same shutdown context; no new worker is created here. Indoor movement keeps
its existing frozen-ticket/lease handling (no new gate on every frame).

When composing #84 conditional GET, the existing authoritative indoor
farmReadMode refresh cannot be bypassed: conditional service path only for
a verified mode that does not require indoor committed-geometry reconciliation;
otherwise use the existing full farmReadMode response. Same account
admission/release covers both. Do not replace the hook with a generic adapter.
The existing command callback may take a short mode/room lock from the
owned row transaction; never take the account gate from within any farm/room/
fishing lock. This is the pre-existing mode-specific lock ordering, not a
new lock around database work.
