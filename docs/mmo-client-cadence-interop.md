# Desktop cadence tracker and runtime interop
Local integration client. The actual authenticated route adapter is still
a separate M2 integration gate.

- Tool intent is immutable canonical UUID, revision, type and typed payload
  only. Presentation uses a local connection epoch plus server generation
  and exact authenticated account/farm. The epoch and owner metadata are
  never transmitted as gameplay authority.
- Physical press arms; release before arm ACK is remembered only within
  the same connection/generation. Exact ACK (armed/scheduled) is not a
  committed result; client never supplies charge duration, pose or time.
- Cancel before ARM/RELEASE ACK queues only the cancel edge on the same
  lease. Receipt winning a cancel race is still committed. Server decides
  impact deadline, cooldown, effective charge and production.
- Disconnect, malformed/inconsistent ACK, timeout or stale callback:
  preserve intent, invalidate old edges and use only authenticated status
  on original UUID. An old armed intent cannot be automatically released,
  cancelled or re-armed under a new lease.
- A not_pending ACK is accepted only from status after server's confirmed
  durable owner/hash/base receipt lookup and no outstanding worker.
  Terminal receipt or terminal no-pending/cancel ACK requires fresh
  validated GET before a new action. Committed receipt protects a lower
  revision bound across re-login. Status polls are bounded and only while
  pending; no SQL/tick or client-generated cadence.
- The optional CadenceTransport interface is the runtime adapter contract.
  A cadence-capable desktop refuses direct M1 tool POST even when the
  lease is unavailable. The draft legacy M1 test fixture remains separate;
  M2 server must also reject the legacy direct route.

## #85 runtime integration verification
Base `19913991da416fffbb9a115277989ae14c7ec507`: concrete bound farm
action HTTP adapter uses the exact live socket generation header and the
registered tool decoder. Plain commands validate through the shared
`clientreceipt.Validate`; cadence uses separate receipt semantics for
charged water, bounded hoe, and strictly correlated surface depletion.
Same-generation not_pending is NOT a fresh-action grant: confirm the
canonical cancel tombstone or establish a different actual server lease
before status resolution. Lease exhaustion 409 triggers reconnect/status,
never an automatic ARM. Refresh cannot reuse old socket credentials.

Actual local PG/TCP/WS `TestPostgresClientCadenceRuntime` covers sow,
water, hoe, harvest, exact replay across generation and refreshed tokens,
late ARM tombstone, direct tool rejection, shipping, and one-hit surface
depletion/reward invariants. Uses two disposable synthetic accounts,
trusted server-side contact fixture for the strike, and a trusted fake
UTC clock for crop maturity; cadence worker timing remains real.
Native visual witness tests show scheduled tool pose only, with no
crop/reward particle or local mutation before a terminal receipt. The
underlying offline renderer only gains an opt-in pose-only flag, false
by default. Full release still requires town/indoor/fishing and remaining
service UI integration plus combined playtesting.
