# M2 farm movement foundation (server transport pending)

Desktop-only MMO branch. The transport must authenticate first; no public
movement or snapshot-upload HTTP API is introduced by this patch. One running
server process owns live farm actors until deployment adds explicit distributed
ownership/fencing; PostgreSQL CAS is the durable guard, not a distributed
movement lease. The offline game and snapshot schema are unchanged.

## Transport contract

- Use the authenticated account ID, farm ID and session ID from the server
  principal, not from the request. `OpenMovement(ctx, owner, farm, session)`
  returns an opaque Go `MovementLease` and initial `FarmPose`. A connection
  replacing an existing lease checkpoints its dirty pose first, then resets
  input sequence/generation; old leases cannot move, close or touch successors.
- Accept strictly decoded `protocol.MoveRequest` direction
  `up/down/left/right/stop` and positive sequence. Do not accept x/y, speed,
  delta, facing, timestamps, user identity, tick or generation from clients.
  `MoveInput(lease, seq, direction)` replaces held input; reordered/duplicate
  seq is ignored without refreshing its timeout. The transport should bound
  message rate, message size, queues and enforce authentication/session
  expiry/revocation. `TouchMovement(lease)` is an authenticated heartbeat.
- Call `TickMovement()` from one server-owned 20Hz ticker, never a request.
  Movement is 5.25 native pixels/tick, collision is River's existing swept sole.
  No per-frame DB or full snapshot JSON decode. A busy farm skips a tick (never
  catches up as movement); no unrelated farm waits for its SQL. Each 2nd tick
  yields `MovementEvent{FarmID, Pose}`: route by farm and exact generation,
  serialize Pose only (`type=farm_pose,generation,ack_seq,revision,server_tick,
  x,y,facing,moving`). Keep rendering/prediction entirely client-side.
- After 2 seconds of no fresh move input, stop. After 30 seconds of no
  authenticated input/heartbeat, expire and checkpoint if dirty. Call
  `CheckpointMovement(ctx)` on a separate bounded periodic worker (e.g. 1s);
  dirty poses become eligible at 28s (2s healthy codec/IO headroom toward 30s) under the per-farm lock. SQL failure
  is reported, not silently dropped; retry with bounded context, no tick burst.
  This is tick-time with a healthy scheduler/DB, not an unconditional latency
  guarantee. A failed/expired dirty actor remains bounded until retry.
- `CloseMovement(ctx, lease)` on socket close; `CancelMovementSession(ctx,
  owner,farm,session)` for verified logout/revoke, exact session only.
  `ExitFarmAtPortal(ctx, lease)` checks River's real portal proximity and
  reachability at the RAM pose, checkpoints and revokes under the farm lock.
  The server must serialize farm/town mode entry across sessions and prevent
  reconnect to farm while in town; this patch does not allocate rooms or
  perform a mode transition. Return-to-farm rules/authoritative town session
  remain a transport/room task. A client cannot use these Go methods directly.
- HTTP command handler must call `CommandForSession` (actual combined edge
  uses stricter `CommandForMode` with new-mutation mode admission) with authenticated
  session ID. Legacy `Command` remains for M1 with no movement actor; it
  cannot consume an active session's pose. If a client sees a newer revision
  from checkpoint/catchup, GET the owned committed snapshot and use that
  revision before issuing a new UUID. Replay of the same UUID is byte-exact across authenticated sessions of
  the same account, even after lease handoff. Only a new mutation requires
  the active movement session; a replay cannot read or attach its RAM pose.

## Transaction and collision invariants

Each farm ID has a reference-counted entry and exclusive lock, limited to
1024 simultaneously active/working entries. Untouched idle entries are
retired. Actor holds the validated committed revision's private River
collision view plus a RAM position. Sweeps check real water/ground/object
geometry, not sprite bounds or a point sample. Only cardinal walk/stop in
this first vertical slice; running, diagonal input, auto-detour, interior
and town travel are later contract work.

All reads/catch-up, commands, checkpoint and reconnect serialize per farm.
Before mutation the repository still owns identity, receipt replay and CAS.
Only the server-swept pose is installed in the detached callback, before
real-time settle and action reach/placement checks. Pose, economy, cursor
and immutable receipt commit together; M1 canonical hash is unchanged
because it hashes intent, not the server observation or pose. Duplicate
receipts do not reattach the current pose or reset the actor. A candidate
view becomes visible only after successful commit; failed candidates never
publish. An ambiguous SQL result suspends movement until verified read,
checkpoint or receipt recovery reconciles the committed revision. External revision change revokes stale geometry, requiring an
authenticated reopen from committed data. A merely stale client revision
does not revoke a still-current actor. Same-minute GET returns the last
committed snapshot, not a speculative RAM position; authoritative live
pose is a distinct message.

Surface resource respawn is a durable gameplay effect. Pure movement sweep
does not call River.Move (which can respawn resources). At durable pose
commit, the River implementation retries due resources using current feet
and required routes; settle sees the attached position. Crash may lose
uncheckpointed visual displacement, never committed economy. Recovery
starts at the database checkpoint, not a client pose. All updates remain
V12. No raw save, purchased art or credentials in source.

Tests: native and race tests for input flooding/seq, real sweep parity,
water and thin fences, placement safety, range before/after move,
receipt replay, failure, expiry, dirty-only checkpoints, catch-up,
two leases, portal, stale external CAS, and independently progressing
farms under blocked SQL. Optional PG witness checks actual atomic
pose/action, replay and checkpoint after reopening. 100-actor benchmark
is CPU-only and excludes network/HTTP/PG, not a player capacity claim.
