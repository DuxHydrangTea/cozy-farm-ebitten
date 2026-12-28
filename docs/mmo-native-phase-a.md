# Native MMO phase A — fresh plain farm actions

Base: shared 08719bc (town/focus handoff) plus selected transport stopped witness, native shell only.
The existing F2 transfers and timed farm tools keep their established paths.

- `plainFarmView` exposes an ephemeral read-only farm snapshot reference,
  authenticated owner, revision, connection and generation, exact confirmed
  stationary feet and facing from the atomic FarmSocket.StoppedWitness (fresh, desired and successfully written Stop, fully acknowledged sequence, no in-flight write). It requires a live farm lease, correct loaded
  profile/farm, acknowledged floor, focus and no unresolved action. Never
  invoke an offline mutation on this snapshot, including a shallow copy;
  use read-only projections only.
- `sendPlainFarmAction` rechecks that exact view at deliberate confirmation,
  then builds the canonical registered non-timed payload. The existing
  `sendFarmCommand` owns the immutable UUID, strict clientreceipt validation,
  server reread and revision floor. Uncertain delivery remains retry-same. A structurally valid refill receipt must match the exact pre-tank delta and same-revision GET capacity/tank; contradictory or missing evidence locks new actions until an explicit authenticated GET reconciles or a newer verified revision recovers without claiming old success.
  This is not a new server-authoritative quote API.
- Farm E: while stopped and in the current farm lease, target the nearest
  actual well door within 25 native px and valid foot, or water cell within
  76 px, matching server refill reach. No generic Interact fallback.
  The HUD shows tank amount/capacity and E hint only for a useful legal target.
  Full tank, invalid target, focus/modal/pending/lease guard consume no water,
  coins or time. The only change follows a verified server receipt and reread.
- Town/indoor integration must supply their own authenticated live mode/pose
  view, not reuse the farm gate by manufacturing a TownVisit or mutating the
  checkpoint. Their modal routing must consume E before this farm binding.
- Next phase uses typed exact building/tree/hive references from the read
  model, no client-computed costs or offline tickets. Any preview depending
  on the live pose must be read-only and revalidated at confirmation.
