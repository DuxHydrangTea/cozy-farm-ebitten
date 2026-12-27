# Private fishing controller (not an exposed route)

This package composes the existing real River/domain fishing bridge with the
owned storage transaction. It does not implement network dispatch, auth, a
second town/farm actor, game timing from packet traffic, renderers, or a public
fishing protocol. **Do not wire a public route until the gate integration below
is independently tested against the real movement/session/checkpoint adapter.**

- `Action` admits introduction only at a current town lease and authored
  pond-facing stance. Claim/release use the existing durable pending catch
  policy, at either authorized stationary mode (no client species/qty/reward).
- `Start` requires a canonical client UUIDv4 and expected revision; a new
  request consumes serial and immutable receipt in a single `storage.Apply`.
  Farm uses the trusted swept actor pose (`CheckpointPose`); town uses the private
  farm gate projection. No temporary town location is persisted. Only the
  exact successful transaction candidate activates the live attempt. A replay
  never creates a runtime or rerolls a fish. It may recover a live handle only
  for the original session with the original still-valid lease witness; receipt
  bytes themselves remain account scoped and byte-identical.
- `Input` accepts only the exact start UUID + local generation / monotonic sequence / held boolean. The durable UUID is never reused for a successful new cast, even if a process restart resets its local generation. It does
  not tick, write, query SQL or accept a clock, coordinates, RNG or result.
- The trusted server worker enumerates `Active()` and calls `Tick` at fixed
  60Hz (or three fixed substeps of 20Hz). No elapsed client time, backfilled
  packet ticks, or client-controlled scheduler. `Tick` compares the complete
  authoritative pose, scene, lease generation and revision each step. No DB
  reads per frame. Maximum 128 active/staged attempts in the single controller,
  max 2 minutes / 7200 trusted steps (River's own shorter deadline controls
  the game). Size/concurrency/worker latency need measurement before raising cap.
- On landing, one internal `__server_fishing_land:<start-UUID>` receipt is
  committed at start revision and exact start snapshot digest/schema/cursor. All public command adapters must retain strict
  canonical UUIDv4 validation (never accept internal namespace). The hash binds
  the exact private candidate. No species/pending snapshot published until the
  exact committed candidate passes `ConfirmLand`. Transaction rollback, stale
  revision, ambiguous commit, invalid receipt, auth/mode mismatch, timeout or
  backward clock discard RAM. If commit was ambiguous, a subsequent authorized
  owned read reveals whether durable pending exists; do not recreate the cast.
  `Action` claim/release consume it transactionally and replay byte-for-byte.

## Required integration (not supplied by this package)

Construct one controller per single-process server. `Identity` and `Authority`
are trusted internal structures, not DTOs. `Gate` must acquire the SAME account
mode/write gate as #82, with the exact authenticated session for input/start,
then capture a coherent RAM witness from the live movement lease or town room.
It must serialize the whole callback and return its result, with no asynchronous
callback or lock inversions. `Admission.Admit` is a local detached witness or
error, usable after owner/replay/CAS inside a new row mutation; do not perform SQL,
call auth over SQL, or enter room/actor locks from that callback. `Publish` must
locally synchronize the installed farm actor's geometry/revision or town bridge
revision from the committed snapshot (not a replay); `Invalidate` suspends stale
actor/cache on ambiguous result. These callbacks must be synchronous/non-failing.
Capture/reconcile actor state outside the SQL row callback, and do not hold a
room-wide lock across storage work. Gate must honor context cancellation.

Movement scheduler, checkpoint worker, sync reads that write, non-fishing
commands, mode transitions, logout, takeover and lease expiry must all use the
same account gate. Before a competing write or actual move/pose change, the
owner calls `CancelFarmHeld(owner,farm)`; before session-specific disconnect,
`CancelHeld(handle)` or `ExpireDeniedHeld(handle)` only for the
correct old session. Never clear a replacement session. A tick whose session has
expired must still enter the account gate so `Admit` denies and discards that
runtime. If the gate cannot invoke the callback for an expired session, the
server must invoke the explicit expiry hook while holding that gate; otherwise
idle revoked entries could consume the bounded pool. No internal attempt lock
is held around another account's DB. Registry mutex protects only insertion,
routing snapshots and removal; attempt fields are guarded by the account gate.
The scheduler must serialize the same account, not overlap ticks or deliver a
catch before the storage receipt. An integration may skip checkpoint/sync while
fishing rather than cancel the attempt, provided the resulting durable game
clock and checkpoint guarantees still pass. It cannot write concurrently and
merely rely on eventual CAS (CAS is the last defense against a superseding write).

Current tests use actual River town pond/farm pier with synthetic V12 snapshot,
a fake atomic owner/replay/CAS repository and synchronous fake account gate;
this is not proof of real PG/HTTP/WS/room/movement integration or performance.
