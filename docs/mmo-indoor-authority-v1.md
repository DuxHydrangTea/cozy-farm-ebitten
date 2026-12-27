# MMO farmhouse indoor authority v1 — domain/room foundation

Base: exact M2 diagnostic 422a2bd. This lane adds pure domain/room service
and tests only. **No HTTP/WS endpoint or gameplay admission is enabled.**
Existing four `furniture_*` commands are still fail-closed for new online
mutations in the current farmservice/server adapter until the runtime
integration described below. Already committed receipts remain account-owned.

## Native scope, no invented town rooms

The native content includes one authored room: `river.main-house`, 192×160
native pixels, exact walk rectangle [16,48,176,144) and doorway feet (96,132),
door clearance [80,120,112,144). The protected singleton House (object 0)
owns it irrespective of its current farm foot. Interior furniture uses the
actual authored IDs, snap steps, art-foot rectangles, door clearance and
interaction approaches. The immutable room registry and placement copy are
the sole collision source.

Native `NearInteriorEntrance` explicitly rejects town/interior and requires
the actual farm house door cell, not an adjacent sleep stance, and swept
free feet. `validateInterior` forbids simultaneous TownVisit/InteriorVisit.
Town shop/forge/inn service fixtures have exterior approaches and no authored
town interior collision, room entry/exit, or save owner. Thus v1 implements
ONLY the farmhouse. Unsupported/unknown rooms fail closed; no public venue
is reinterpreted as the private farmhouse and no room ID or player
coordinate is accepted from a client. Kitchen remains the exterior inn
town service. Native offline behavior and V12 save schema are unchanged.

## Durable state versus private live actor

- Durable V12: existing HouseInterior HouseID/RoomID, Stock, Placements
  with stable IDs, NextPlacementID; private farm Player remains the exact
  verified outdoor doorway checkpoint; **Interior.Visit=nil, TownVisit=nil**.
  First valid entry uses native EnterInterior to initialize actual starter
  layout once, then removes the temporary Visit before any encode.
- Ephemeral: per-account indoor actor with exact authenticated account/farm/
  session, opaque generation, server-owned position/facing, current durable
  revision, immutable collision geometry and exact outdoor checkpoint. Room
  identity is derived from validated source, not from client data. No
  account/farm/session IDs are serialized with a public pose.
- No durable indoor movement checkpoints needed: leaving/restart recovery
  uses the previously committed outside doorway. Furniture changes and
  economy/receipt are durable immediately via owner+CAS. A temporary native
  Visit is created only on a detached transaction candidate, never persisted.
- Native EnterInterior chooses a canonical return anchor internally (needed
  for native Visit validation). The bridge restores the PRECISE trusted
  outdoor feet captured from the farm lease before durable encode, not
  the canonical center or town portal. Both native return and exact
  doorstep/required routes are verified. Native LeaveInterior is used to
  verify the indoor exit; actual farm reopening uses the saved precise feet.

`StageIndoorEnter(ctx, Farm, observed, exteriorPose)` installs the already
server-swept farm feet, settles bounded private farm realtime under the
server clock, checks the real doorway again, executes native entry and
returns a durable candidate with no Visit plus opaque IndoorAnchor. The
caller MUST verify owner, active exact farm generation/revision and commit
CAS before publishing an indoor actor. `LoadIndoorAnchor` rebuilds geometry
only from a verified committed initialized farmhouse; uninitialized or
legacy persisted Visit/TownVisit, invalid return, absent/unknown authored
room and invalid routes are rejected. Registry activation is startup-only;
an actor fails closed on registry identity change.

`PreparedCommand.MutateInteriorAt` accepts ONLY LocationInterior
(furniture_buy/place/move/reclaim) and a trusted frozen IndoorCommandPose
(exact exterior+interior feet+cardinal facing). Both poses/mode are excluded
from the existing canonical fingerprint. Private farm catch-up settles
before temporary native EnterInterior projection. The actual actor must fit
and have native route to door/approaches; native PreviewInterior and
CommitInterior enforce the intended full-room furniture editing policy,
including exact placement ID/old Decor/X/Y for move/reclaim, valid stock,
native price, sole currency/bag ledger, bounds, snapping, overlap, door
clearance, and all reachable approaches. The projection checks unchanged
temporary visit/feet, version and new layout reachable from the frozen
actor, removes Visit, and restores exact exterior before encoding. No
client position, wallet, price, generation, room ID, or layout snapshot.
Native offline direct execution remains separate for trusted fixtures.

Journal in v1 stays in its existing admitted Farm/Town modes; the native
interior collection UI is disabled. No farm, town, cadence, fishing, kitchen,
journal, sleeping/dawn or arbitrary portal mutation inside this room; later
authored interactions can be separately classified and implemented.

## Indoor runtime (pure package `internal/mmo/indoor`)

- One actor per account and farm, cap 256. Opaque lease generation scoped to
  exact identity. Reconnect preserves actual feet and verified revision for
  same authenticated session within grace, increments generation, resets
  seq/input; alternate session cannot steal while membership persists.
- Single server-owned 20Hz scheduler, one 5.25px cardinal step/tick, 10Hz
  detached snapshot events. Same native swept sole as MoveInterior, no
  diagonal/speed/coordinate/clock input, no frame DB, no per-frame BFS.
  Strict positive signed-64-bit seq; stale seq conflicts and never renews
  lease/direction. 2s input deadman, 30s connection lease, 15s disconnected
  grace. Generation/tick/nonce overflow fails closed. Registry changes
  invalidate actors, not hot-swap old room/new sole.
- Commands use exact opaque freeze ticket (lease/generation, nonce, expected
  revision, position/return, operation kind) under the short room lock.
  Busy actor stops; fresh input while busy returns retryable unavailable;
  **other actors keep ticking**. No DB work under room lock. Caller admits
  inside new-mutation callback after repository owner/receipt/CAS. Duplicate
  receipts do not create tickets, require an actor, or change layout.
- On successful durable furniture commit, rebuild immutable geometry from
  verified snapshot; FinishFurniture checks same ticket/door/revision+1 and
  new geometry route from frozen feet outside the global lock. If commit
  result/geometry cannot be verified, remove actor (fail closed) rather than
  animate stale collision. Known non-commit Abort unfreezes prior geometry
  and stops held direction; ambiguous commit Invalidate removes actor, client
  recovers at durable exterior. Disconnect after capture does not undo an
  admitted transaction; verified geometry finishes into disconnected grace
  before same-session reconnect. Forgotten tickets expire after 15s (DB
  operation is independently bounded to 12s); no indefinite freeze.
- BeginRefresh/FinishRefresh similarly freeze around verified durable
  reads/catch-up, update revision and geometry (same revision requires
  identical layout; newer revision requires verified routes). Busy ticket
  private random service epoch, generation, nonce and captured position
  prevent old publication, even after the service is recreated with the same
  durable session, generation and nonce. Constructor entropy failure aborts
  service initialization; never substitute a deterministic token. The epoch
  remains server-only and is not sent in snapshot or accepted from clients. No
  movement while geometry is being committed.
- BeginExit requires current exact connected lease, matching revision, true
  native 12px exit reach and swept edge, then freezes exact position. Caller
  verifies owned checkpoint/current revision and domain VerifyIndoorExit
  after private read; actual native LeaveInterior is exercised on detached
  projection. FinishExit rechecks exact frozen ticket, same committed
  anchor/layout/revision and connected near-door feet, removes actor and
  returns exact saved outdoor point. A transient failed read does not release
  actor; Abort proven transient failure. Known corrupt/divergent committed
  checkpoint (even same revision) invalidates stale collision; no exit is claimed.
  No indoor visit serialization or coordinate write on exit.

## Adapter composition contract (foundation requirements)

1. Use the existing shared account session gate before actual durable
   operations; re-authenticate bearer under gate. No concurrent farm, town
   or indoor actor for account/farm, even alternate session. Never hold
   global indoor/town lock across DB. Existing farm/town/fishing/cadence
   routes must deny indoor membership for new mutations except explicitly
   approved indoor commands. Completed receipt replay always precedes
   location admission.
2. Enter: require current farm socket's exact opaque lease, actor revision,
   actual server-swept pose and real farmhouse door. Serialize within farm
   service entry lock; internal owned CAS, no client room/position. Stage
   entry+pose+one-time starter layout, journal internal idempotency namespace
   inaccessible to wire, verify commit, then revoke exact farm lease and
   publish indoor actor under account gate. If capacity/publication fails
   after commit, no indoor actor exists and the farm can reopen at safe
   checkpoint; no duplicate starter furniture. DB failure leaves existing
   farm actor valid when known rollback; uncertain commit fail closed.
   Existing TownVisit/membership is not an indoor entry route.
3. Movement: authenticated desktop-only WS, no token URL, Origin, arbitrary
   room ID, x/y or generation input. Existing connection/auth/message/rate
   caps apply. Latest-only snapshots, fixed server tick, shared logout and
   inactivity; reconnect may replace only same session/actor. Reject opening
   farm or joining town while any indoor membership persists (even grace).
4. Furniture: remove Interior-disabled gate only in actual combined adapter
   when wired to verified current live exact indoor lease. Inside repository
   NEW mutation callback (after owner/replay/conflict/CAS), require no active
   farm/town actor and exact indoor lease; BeginFurniture freezes and captures
   trusted pose+actor rev. Use MutateInteriorAt; store exact receipt; only
   successful verified CAS result may FinishFurniture with rebuilt anchor.
   Known failure Abort, ambiguous commit Invalidate. Replay returns exact
   immutable receipt across session/mode handoff without a new ticket. If a
   replay returns a newer committed revision than the current actor, reconcile
   from an independently verified owned checkpoint under the matching live
   actor freeze or invalidate stale collision; never mint a second mutation
   and never revoke another session on a failed stale reconciliation.
   Cadence/fishing direct action guard remains separate; furniture policy
   must not provide a bypass for other tool/action routes.
5. GET private farm: durable doorway+decor stock, Visit nil, normal authorized
   realtime catch-up. With active indoor membership, hold account gate and
   coordinate BeginRefresh/FinishRefresh around verified read if revision may
   advance. Disconnected grace cannot run unmanaged mutable catch-up: require
   exact session reconnect first or use a verified read-only committed view.
   No mutable read or receipt reconciliation may bypass an existing frozen
   command; reject/retry while the account gate or ticket is busy. No public indoor feet in persisted farm payload. Client indoor
   location comes exclusively from authoritative WS; do not locally save
   native Visit or invent placement/currency changes.
6. Explicit exit: BeginExit, owned current revision/checkpoint read (no incidental catch-up
   revision advance; explicitly reconcile first if necessary) and
   CheckExitCheckpoint, VerifyIndoorExit, FinishExit under same account gate;
   open farm WS at exact durable outside feet on success. Transient failure
   remains indoor; known corrupt/divergent durable checkpoint retires stale
   collision without claiming success. Disconnect is not explicit exit.
   Grace expiry/server restart has no live actor, so
   recover at exterior checkpoint (not a successful exit interaction).
7. Explicit logout: same gate BEFORE durable revoke, then scoped indoor
   RevokeSession; no indoor feet DB write. Busy gate returns retryable 503
   before revoke, same as farm/town; no alternate session touched.
8. Real adapter acceptance: actual TCP farm movement to native door, verified
   entry and indoor sweeps, exact four actions, route block at live feet,
   old generation/other session/replay/CAS/rollback/ambiguous tests, verified
   exit and farm reopen, disallow every non-indoor mode while occupied,
   reconnect/logout/grace, two independent actors while DB blocked, actual
   PostgreSQL disposable schema proof and full native desktop UI. No public
   deployment or client mode claimed by this pure foundation.

## Implemented transport contract (private farmhouse v1)

The combined development server activates the indoor authority when it
constructs farm/town mode. Nothing adds a public listener or browser
authentication, or changes native offline saves. Town does not acquire
rooms; outdoor kitchen remains town commerce.

- POST /api/v1/indoor/enter: strict JSON `{"expected_revision":N}`,
  current authenticated farm socket's canonical decimal
  `X-Cozy-Farm-Generation` correlation header. No other fields accepted.
  Returns `{"revision":N+1,"room_id":"river.main-house"}` only after
  a private native entry CAS is verified and indoor actor publishes.
  The old farm lease is retired. The socket generation is not a capability,
  and the header cannot open a new farm room remotely. A failed or ambiguous
  commit never claims entry. If room capacity/publication fails after the
  durable entry commit, reopening farm recovers at the verified exterior;
  no duplicate starter furniture. If response is lost after publication,
  the same authenticated session may attach the indoor socket.
- GET /api/v1/indoor/ws: authenticated desktop bearer, no Origin, no URL
  token, no request body. Reserve shared socket/auth slots before upgrade.
  A malformed handshake does not replace the existing exact socket. A valid
  reconnect revalidates the durable owned checkpoint/geometry and preserves
  actor feet only for the same session. The initial and subsequent private
  snapshots contain `type: indoor_pose`, room_id, generation, ack_seq,
  server_tick, revision, x, y, facing, moving, busy. All fields use snake
  case; no farm/account/session identifiers, private epoch, furniture stock
  or other player data. A separate crypto-random 63-bit starting generation
  is advanced without wrap, independent of the private lease/ticket epoch.
  On process restart, old header echoes do not alias first generation
  except with cryptographically negligible probability. Movement accepts
  existing strict `{"type":"move","seq":N,"direction":"up"}` (cardinal
  or stop), 256-byte frame limit, 60/s bounded input, 20Hz native swept
  movement and 10Hz latest-only snapshots. Frozen valid movement is dropped
  without moving or ack; fresh input after thaw is required. No DB per
  frame; periodic bearer validation and heartbeat use existing limits.
- POST /api/v1/indoor/leave: strict expected_revision body, current
  canonical `X-Cozy-Indoor-Generation`, same session/current socket.
  Native true exit reach, owned read-only checkpoint and VerifyIndoorExit,
  then FinishExit under account gate. Success 204; subsequent farm WS
  opens exact exterior checkpoint committed at entry. No clock mutation or
  extra durable coordinate write; transient failed read aborts the freeze
  without leaving. Before native
  verification, the exact captured ticket checks committed revision,
  exterior and layout; corrupt or divergent durable state (including
  same-revision mismatch) invalidates only the exact actor and requires
  safe recovery. No successful exit is claimed on these failures.
- Existing POST /api/v1/farm/commands supports only the four authored
  furniture commands for NEW mutations in indoor mode. Malformed
  indoor-generation header is rejected even for a replay; absent or stale
  well-formed header may retrieve an exact account-owned committed receipt,
  but a NEW furniture mutation requires current canonical header and
  matching live session/socket/lease, native captured feet, and CAS revision.
  Receipt lookup and ownership precede this location/header admission.
  Exact successful response is returned byte-for-byte. A known pre-candidate
  failure aborts; after complete candidate generation an unknown storage
  outcome invalidates stale collision. Verified committed snapshot rebuilds
  geometry before thaw. A successful receipt with failed verification remains
  committed and recoverable, but the actor is retired. A newer receipt on
  the current connected session is reconciled by verified owned read, never
  by applying the action again. Other sessions' receipt recovery cannot
  mutate this actor.
- GET /api/v1/farm remains an owned private view, not indoor feet. For the
  exact connected indoor session, freeze and perform bounded native realtime
  catchup; verify/rebuild geometry even if partial catchup committed before
  an error. In disconnected grace, before socket attachment or for another
  authenticated session of the same account, return only verified committed
  snapshot/revision (server_time is observation; last_simulated_at may lag)
  and perform no catchup. If unverifiable return unavailable. Reconnect
  verifies committed revision and geometry again before initial frame.
- Farm socket/town join/town socket deny any indoor membership including
  disconnected grace. NEW non-interior command classes, timed tool impacts
  and action leases cannot consume indoor state; immutable old receipts
  remain recoverable. Cadence pending state prevents new indoor entry.
  Fishing runtime composition must install `indoorEntryBlocked` from its
  existing same-account-gated active cast predicate and deny indoor
  membership in fishing start/impact admission. This lane does not enable
  fishing transport. Shared account gate is always established before
  durable logout; cleanup affects exact session only.

Acceptance is explicit: loopback synthetic-storage tests exercise genuine
farm and indoor WebSocket movement plus the four furniture HTTP transactions,
replay, frozen movement, reconnect/exit, refresh/grace/alternate-session
read and logout. The optional PostgreSQL witness requires explicit disposable
local DSN and creates/removes a unique schema. No claim of actual PostgreSQL
or native desktop UI acceptance until those independent tests are run.
