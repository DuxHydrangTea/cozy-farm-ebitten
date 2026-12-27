# Native private farmhouse transport integration

Scope: new pure HTTP/WebSocket adapter and strict receipt/recovery helpers in
`internal/mmo/client/indoor_transport.go`. No game renderer, shell, River
mutation, local save, web/browser or actual PostgreSQL acceptance is implied.

## API contract for the shell

- Use `HTTP.EnterIndoor(ctx, auth, currentFarmSocket, expectedRevision)`
  only from the real authoritative farm mode at the authored door. The
  caller disables new input, calls the current socket's stop operation,
  waits until the latest server pose is stopped/acknowledged and the
  durable state revision matches. The helper checks exact HTTP origin,
  access-token digest, owner/farm and actual authenticated /me, current connection/generation, stopped
  input and no outstanding movement ACK; only then sends a strict
  expected_revision body with canonical decimal farm generation.
  `ErrIndoorNotReady` is a local no-POST rejection (wait/reconcile). A
  successful 200 verifies the room and exact next revision, but is not a
  new presentation mode; the original socket may be retired by server.
- `HTTP.OpenIndoorSocket(ctx, auth)` verifies actual /me identity first, then acquires the authoritative
  private-room socket. Private frames intentionally carry no owner identifiers. The authenticated desktop socket sends only move
  type, monotonic sequence, cardinal/stop direction. No client room,
  coordinate, clock, public actor list, stock, epoch or capability is sent.
  One 20Hz coalescing writer sends direction changes and 500ms keepalive;
  bounded 1024-byte strict required-field pose decoder accepts only
  river.main-house, finite authored-room bounds, one exact 63-bit
  generation, monotonic tick/revision/ack and no impossible busy/moving
  combination. LatestPose and Lease return a value copy only while the exact
  connection has a fully validated pose no older than 1.5s (monotonic
  age). Initial and subsequent frame reads are bounded by this deadline.
  A silent server cannot keep movement heartbeats alive: close/stale-stop
  and reject transition/furniture preflight without posting. Lease is local owner/farm/connection/generation
  correlation, never a user-controlled network capability. On malformed
  frame, identity mismatch or socket failure, no retained stale mailbox
  is exposed; Done closes after both workers stop, Err is sanitized.
- Busy discards held input rather than accumulating events or movement.
  A synthetic stop (including focus, modal or transition suppression)
  never clears the busy latch. After a fresh nonbusy pose, the shell
  must call ConfirmPhysicalNeutral only when actual keyboard/controller
  movement controls are neutral, focused and input enabled, before a
  fresh non-stop edge. A held control never satisfies physical neutral. Focus loss/modal/transition likewise call
  SetDirection(stop); caller suppresses new directions until focus/mode
  is confirmed. Closing the old socket is caller-owned.
- `HTTP.LeaveIndoor(ctx, auth, currentIndoorSocket, expectedRevision)`
  similarly requires the exact live owner/farm/token/connection, current
  acknowledged stopped nonbusy pose and canonical indoor generation,
  without client coordinates. Only empty 204 is accepted as transition
  response; this is still not an authoritative farm presentation.
- For successful or ambiguous enter/leave, do not retry the transition
  POST automatically. Explicit `HTTP.RecoverIndoorMode(ctx, auth)`
  checks exact /me identity, probes actual indoor socket first. Only a
  recognized 403 FORBIDDEN with complete bounded known response permits
  probing farm. Neither 401, 5xx, malformed error, unknown status, wrong
  owner nor a failed socket/read can imply a successful return or trigger
  offline gameplay. A farm or indoor socket must actually start and its
  revision must agree with an identity-checked farm GET before the helper
  returns a candidate mode and Loaded snapshot. No token refresh inside
  mode operation; callers replace Auth and explicitly reacquire if needed.
  Caller must validate the full loaded native V12 domain state and private
  indoor anchor/room geometry before presentation (existing shell gate),
  and close any old connection even if the new one fails. Durable state
  stays a farm checkpoint outside the private house; indoor position is
  solely the verified indoor socket pose. No optimistic local transition.
  If revisions drift while fetching, only bounded GET is retried. No
  transition or economic mutation is repeated by recovery.

## Furniture receipts

- Generate a normal UUID/revision/strict typed command for one of
  furniture_buy/place/move/reclaim. Capture it as
  `NewIndoorFurnitureIntent(auth, command)` before first send. Intent
  copies request payload and binds the authenticated account/farm.
  `Request()` returns a separate copy for UI correlation.
- New `HTTP.IndoorFurnitureCommand(ctx,auth,socket,intent)` requires exact
  current token digest, ready stopped/nonbusy acknowledged room pose,
  matching base revision and current header. No action when closed,
  stale or wrong account. It uses the existing plain committed receipt
  envelope and `clientreceipt.Validate` for exact command-specific
  signed coin/stock/placement projection. Receipt is not a local mutation
  and must be followed by a matching/newer identity-checked GET before
  applying authoritative data; if GET fails, keep receipt and retry GET.
- An unacknowledged/error response after network submission is ambiguous.
  Preserve the same immutable request ID/revision/payload and account/farm,
  not a new UUID or re-arm. Explicit `HTTP.ReplayIndoorFurniture` sends
  the ordinary command endpoint without any live generation header after checking
  actual /me for the retained owner. The
  server returns an exact prior owner receipt before location admission;
  if no receipt exists, a fresh furniture request cannot be admitted with
  absent generation. No automatic retry, refresh, economic execution,
  local balance/stock/placement mutation or crossing to offline. Re-login
  to another account/farm cannot replay this intent; same verified owner
  after refresh may recover it.

## Evidence

Loopback TCP/WebSocket synthetic server tests validate complete wire
contracts, strict frames and terminal behavior, >2^53 generation precision,
bounded input/ACK/busy/fresh release, all four typed furniture receipts,
immutable exact replay and malformed post-commit receipt recovery, known
versus unknown mode probes, identity/revision gating and ambiguous
transitions without repeated POST. Native renderer/shell integration and
actual production PostgreSQL-backed client playtests remain separate gates.
