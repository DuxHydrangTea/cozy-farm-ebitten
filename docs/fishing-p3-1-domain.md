# P3.1: Fishing domain contract (draft)

This slice supplies rules for the River game under `internal/world/river`.
It is **not** a playable fishing feature: no world hook, NPC prompt, tool
selection, save adapter, item ID, atlas frame, or live spot has been added.
The default game has no way to start it. Existing inventory/world systems
are unchanged.

## Integrating after the shared base and assets have been approved

- Construct one `NewFishingSession(state, seed, config, progress)` per
  canonical loaded `*river.State`; do not copy it, share it across saves, or
  run it concurrently. The constructor requires a non-nil owner pointer;
  commands with another State are refused before input, clock, or economy
  changes. Reload binds a new session to the **new** validated State and
  its matching progress, using the same stable fishing seed. No command or
  renderer should mutate a copy of the live owner's state. Returning
  `View()` or `Progress()` yields detached data.
- `FishingConfig` contains approved spot IDs, tags, dry stance cells, facing,
  explicitly allowed water targets and cooldown (5–10 absolute game
  minutes); and species logical keys with bounded weights, tags, rain bonus,
  and optional local time window. Bounds are validated; gameplay never
  infers a spot from blue pixels. Stance uses the active scene's real
  movement sole, and the cast uses the current water collider and solid
  footprints. Test fixtures use the existing lake pier and town pond, not
  a fountain. Those fixtures do not register live locations. Exact live
  spots, rod interaction, species-to-item IDs/prices, and atlas/rect
  mappings remain with Dot-On and the mapper/audit owners. No commercial
  asset or reserved inventory/stock ID is supplied here.
- `UnlockRod()` is idempotent, called only by the approved introductory
  interaction (proposed one free wooden rod). The domain has no new hotkey
  or bag slot. The adapter dispatches `Cast(state, spotID, target, input,
  mode, tick)` only on a **fresh action edge**, not every frame a binding is
  held. Pass the actual combined action-down sample, actual facing, and
  currently blocked UI/build/transition state. Do not forward the same
  cast edge directly as a second hook edge.
- Call `Advance(state, tick, input)` only from the foreground **60 Hz
  fishing-active Update counter**. Do not increment that counter while
  paused, during focus loss, or under unrelated modal UI. Never pass wall
  clock, draw frame counter, or a global counter that advances during pause.
  The caller should explicitly cancel on travel/build or route conflicting
  UI input away from fishing. The fishing down sample is for one merged
  action, not a per-device call. Same-tick updates cannot add an edge;
  release is needed before a later press. Waiting is 2–5 seconds, bite is
  1.5 seconds (assist 2.5), then two successful timing presses in three
  rounds (assist wider, easy lands on a timely bite). Windows are
  start-inclusive and end-exclusive. No stamina, bait, coins, per-day
  cap, or heavy penalty.
- An accepted cast consumes a monotonic `CastSerial`; use the stable seed
  and serial, not a tick, frame, tab, or wall clock, to derive its wait and
  eligibility roll. The selected species is frozen at accepted cast from
  the spot/current in-game minute/weather. On a successful reel, the
  pending catch is a fixed `{CastID, Spot, Species, Quantity: 1}` and
  reserves this spot's cooldown. No event is emitted at landing, cancel,
  release, view, or load. `Cancel()` only clears a not-yet-landed cast;
  leaving the valid stance cancels it without a loss. A successful pending
  result cannot disappear on hide, movement, or bag-capacity failure.
- Use `Claim(state, pending.CastID, approvedFishItem)` only for the live
  pending catch when the player confirms. The resolver is a read-only
  **approved species-to-FarmItem catalog mapping**, not a UI-selected or
  arbitrary item. Claim previews canonical B0 bag capacity, including
  room inside an existing stack; it commits one item with
  `EventFishCaught` and `fishing:<spot>:<castID>` before consuming the
  pending value and marking discovery. A stale/failed claim emits nothing
  and does not change the result. `Release(castID, confirmed)` is an
  explicitly confirmed opt-out for that exact pending result, no event.
  Never serialize a B0 ticket or invoke it from Draw.
- Save `FishingProgress` (rod flag, consumed serial, spot cooldowns,
  claimed discoveries, exact pending catch) in the **same atomic save
  payload and update as the existing River State/B0 economy and event
  consumers**. Perform no fallible spinoff update between B0 commit,
  pending consumption, and the existing save boundary; no second journal
  of event grants. Do not wire claim/release or enable live fishing if the
  real save path cannot preserve pending results. In-flight timing is
  transient on quit; retain its already-consumed serial, and never
  create a new roll from a loaded pending catch. Old saves need an additive
  empty default validated by the future real adapter. The tests use an
  in-memory synthetic combined JSON payload only; no live save or format
  change is included in this draft.

## QA boundaries

- Native Go cases cover actual dry pier/town pond and collision-ray
  refusal, modal/facing/scene cancellation, held/double/same-tick input,
  timing boundaries, alternative sampling cadence, seeded catalog
  time/weather eligibility, persisted sequence through canceled/failed
  casts, owner isolation, cooldown, corrupted pending, full bag versus
  matching partial stack, synthetic reload and exactly-once B0 delivery.
- Verify the eventual wired interaction with keyboard, mouse, controller,
  high contrast, real Windows input and disposable saves. Audit exact art
  and world placements before that. A Windows cross-build or pre-existing
  Linux synthetic graphical regression does not prove Windows fishing
  gameplay.
- Reviewed repository-pinned gamedev-agent references at `47ad654…`:
  save-systems and Ebitengine architecture/testing and gameplay-systems.
  The slice keeps fixed-tick rules and simple saved IDs separate from
  rendering and uses existing B0 rather than new inventory storage.
