# Authoritative M2 town command bridge

A private farm's durable Player remains at its collision-valid farm gate when
the owner joins town (#74 ExitFarmAtPortal checkpoints and removes the farm
movement lease). Town actor positions are ephemeral in a separate room; no
per-frame database writes. TownVisit must not be persisted by the MMO bridge.

## Domain adapter
PreparedCommand.Location classifies every command explicitly as Farm, Town,
Journal, Interior or Unsupported. Missing/future policy is denied.
MutateTownAt accepts only Town or Journal actions and a trusted immutable
TownCommandPose captured by the server, never decoded from request.
Canonical fingerprint unchanged. Candidate is fully decoded/caught up in
private farm mode before invoking native TryTravel on the disposable State.
The exact checkpoint must be near the actual gate. Town pose must fit and
have a swept route to exit. Native TryTravel changes only Player, TownVisit,
transient treeZoneEpoch and version selection; V12 remains V12.
Actual command validates service reach and settled time. Bridge checks
unchanged temporary mode/position, clears TownVisit, restores exact private
Player (not preferred arrival anchor), and revalidates gate/routes before
normal encode. Failed actions return no candidate.

## Transport composition (separate patch owner)
1. Preserve strict principal verification, bounded rates, #74 account
   session admission gate plus reauthentication through mutation response.
   Join, leave, reconnect, revoke/logout also take the gate. Never hold
   global town mutex across database I/O.
2. Remove only pre-transaction town-membership blanket rejection. Strict
   PrepareCommand and the unchanged hash precede owned repo.Apply.
   Storage ownership, existing receipt replay/conflict and CAS precede all
   new-mutation mode checks. Completed receipts replay after movement,
   mode/session handoff or reconnect without a new pose.
3. Inside new-mutation callback, choose mode from server registry only.
   Any town membership (even reservation) denies Farm/Interior/Unsupported.
   Town/Journal require exact current connected same-account/session lease
   and no active farm movement actor. Capture under town.Service's short
   lease lock (lease generation, live socket, timeout, fits) then release.
   Capture is the action admission point; optional busy flag freezes this
   actor during the bounded transaction, without stalling room tick.
   Disconnect after capture forbids new actions but does not revoke this
   already-admitted operation. Account gate serializes mode changes.
   Do not use public snapshot coordinates, client actor IDs or generation.
4. Use MutateTownAt; never pass town coordinates to farm MutateAt or
   publish to farm movement cache. No town actor checkpoint. In no-town
   mode deny Town/Interior/Unsupported; retain #74's account/session/rev
   and farm pose checks for Farm/Journal. Reject corrupt persisted
   TownVisit/interior mode before any new private farm mutation (legacy
   direct domain tests use synthetic trusted snapshots but HTTP cannot).
5. Preserve immutable exact success receipt/time and CAS. Ambiguous
   failures cannot publish local candidate. GET farm during town keeps
   returning actual durable private gate and economic snapshot; client
   location comes from WS. Reconnect/restart safe, no room/lease IDs saved.
6. Interior actions disabled until independent authoritative indoor actor
   with native door entry/exit and collision/mode lease exists. Kitchen
   start/collect are town exterior inn actions, not house interior.
   Fishing remains separate cast authority surface; not a registry action.

The M2 domain base used Mutate(Farm); #74 introduced MutateAt(Farm, Vec).
Preserve both in composition with a separate optional town projection.
Farm pose applies BEFORE catch-up; town projection AFTER catch-up. Pose
and mode do not enter the canonical client hash.

## Transport tests required
- Actual #74 farm WS walk/gate admission, town WS walk/counter action;
  trade/forge/garden/NPC, same exact private gate and no persisted TownVisit;
  return at actual exit and reopen farm WS.
- Town blocks farm, no-town blocks town, reserved/expired/replaced/wrong
  session lease and fabricated pose/mode rejected; out-of-reach/blocked
  counter, wrong venue/NPC, clock rollback/catch-up reject unchanged.
- Replay across mode/session handoff, changed payload conflicts, stale rev
  and failed DB no publication, concurrent join/leave/reconnect/logout
  serialized without blocking other account movement during delayed DB.
- Restart and reconnect retain private gate; journal available in either
  admitted mode; interiors fail closed. No per-frame database I/O.
