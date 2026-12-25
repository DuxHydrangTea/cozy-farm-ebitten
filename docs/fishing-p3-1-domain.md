# P3.1: Fishing domain contract (draft)

This slice supplies rules for the River game under `internal/world/river`.
It is **not** a playable fishing feature: no world hook, NPC prompt, tool
selection, save adapter, item ID, atlas frame, or live spot has been added.
The default game has no way to start it. Existing inventory/world systems
are unchanged.

## Integrating after the shared base and assets have been approved

- The **canonical save adapter** is the only proposed construction site:
  `NewFishingAuthority(state, seed, config, progress, approvedItems)` once
  per canonical loaded `*river.State`. Keep that authority for the entire
  State lifetime and retrieve the session using `authority.Session(state)`;
  repeated retrieval and handle copies alias the same private session, so
  competing UI routes cannot fork its grant. Never rebuild or replace the
  authority on the same State from an earlier snapshot, or run it
  concurrently. Both the authority lookup and State-taking commands
  reject a foreign owner before input, clock or economy changes. Reload
  creates one new authority bound to the **new** validated State and its
  matching progress, with the same separate stable per-save fishing seed;
  do not derive that seed from River's weather-mutating seed.
- **Integration gate, not yet enforced by this draft:** State/save ownership
  is deliberately untouched. An arbitrary caller could construct two
  independent authorities for the same State from a stale snapshot; the
  domain has no global registry or cross-authority duplicate protection.
  The real adapter must own a single authoritative runtime session, never
  offer independent constructors to panels/renderer, and attach its
  progress to the canonical atomic payload. Before enabling the feature,
  test reopening two real UI paths to the same pending catch, stale
  snapshots and reload after a committed claim: exactly one transferred
  item/event, and no replacement of the authority on the old State. No
  command or renderer should mutate a copy of the live owner's State.
  `View()` and `Progress()` yield detached, read-only observations.
- `FishingConfig` contains approved spot IDs, tags, dry stance cells, facing,
  explicitly allowed water targets and cooldown (5–10 absolute game
  minutes); and species logical keys with bounded weights, tags, rain bonus,
  and optional local time window. Bounds are validated; gameplay never
  infers a spot from blue pixels. Stance uses the active scene's real
  movement sole, and the cast uses the current water collider and solid
  footprints. The reviewed test pairs below use the existing lake pier,
  town pond and separate river bridge, not a fountain. They do not
  register live locations.
  Production spot IDs, rod interaction, species-to-item IDs/prices and
  complete species/icon mappings remain with Dot-On and the mapper/audit
  owners. No commercial asset or reserved inventory/stock ID is supplied
  here. The optional
  `approvedItems map[string]FarmItem` is cloned on authority creation; its
  keys must be configured species and its values valid existing item IDs,
  distinct across species. Unknown keys, invalid IDs and aliases reject
  construction. Absence or an incomplete map permits pending data to load
  unchanged, but an unmapped catch cannot be claimed. Once the catalog is
  approved, verify each mapping's fish category/tag, price, persistence
  semantics and icon separately before passing it to the authority. The
  draft's valid-ID check does **not** establish a fish category: Egg/Milk
  are synthetic B0 test tokens only, not production mappings.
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
  release is needed before a later press. A context-canceling Update also
  consumes that active tick, preventing a second route from casting on it.
  Waiting is 2–5 seconds, bite is 1.5 seconds (assist 2.5), then two
  successful timing presses in three
  rounds (assist wider, easy lands on a timely bite). Windows are
  start-inclusive and end-exclusive. No stamina, bait, coins, per-day
  cap, or heavy penalty.
- An accepted cast consumes a monotonic `CastSerial`; use the stable seed
  and serial, not a tick, frame, tab, or wall clock, to derive its wait and
  eligibility roll. The selected species is frozen at accepted cast from
  the spot/current in-game minute/weather. With no eligible species in
  the current time/spot, `Cast` returns `ErrFishingNoFish` without changing
  the cast serial, clock, pending data or economy. On a successful reel,
  the pending catch is a fixed `{CastID, Spot, Species, Quantity: 1}` and
  reserves this spot's cooldown. No event is emitted at landing, cancel,
  release, view, or load. `Cancel()` only clears a not-yet-landed cast;
  leaving the valid stance cancels it without a loss. A successful pending
  result cannot disappear on hide, movement, or bag-capacity failure.
- Use `Claim(state, pending.CastID)` only for the current live pending
  catch when the player confirms. The command has no item parameter,
  callback or override. It resolves solely through the authority's
  immutable approved map; missing entries return `ErrFishingSpecies`
  without reward/event or pending loss. Never replace a pending catch's
  mapping from a UI selection, and do not enable a live cast catalog until
  every available species has its approved item. Claim previews canonical
  B0 bag capacity, including room inside an existing stack. It commits one
  item with `EventFishCaught` and `fishing:<spot>:<castID>` before consuming the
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

## Reviewed integration metadata (not registered in gameplay)

Mai/Dot-On approved these design coordinates against the current map,
using native **row, column** order (16-pixel cells). All face north.

| Scene | Dry stance | Allowed wet target | Approach |
| --- | --- | --- | --- |
| Farm lake pier | `[94,145]` | `[93,145]` | Western approach `[94,141]`, walk east on deck; cast north, away from moored boat. |
| Town residential pond | `[32,119]` | `[31,119]` | Real town gate and public walkable path; cast north from the dry south bank. |
| Farm flowing river bridge | `[55,170]` | `[54,170]` | From `[59,93]` via `[56,93]` and `[56,170]`, then north one dry deck cell; world `(2728,888)` to `(2728,872)`. Separate habitat from the lake, avoids the reported existing detail. |

`TestFishingReviewedNorthSpotsReachCastAndLand` verifies native walking,
not teleporting to these fishing stances. It traverses from the starter
farm `[59,93]` to the west approach in 83 cardinal cells, then four deck
cells; walks through the actual town gate, from arrival `[32,24]` to the
pond; and follows the audited 81-cell cardinal route from `[59,93]` via
`[56,93]`, `[56,170]` to `[55,170]` across the native bridge. For all three,
it checks the dry sole fits, the wet target is physically inaccessible
through native `Move`, and the cast's segment has no solid foot-collider
intersection. It rejects an unaudited neighbouring target, stages one
exact synthetic pending catch, walks away, and verifies no item or B0
event was granted. `TestFishingReviewedBridgeRejectsShiftedFootprintAtCastAndLanding`
also uses a temporary adjacent wet-cell lamp footprint (fault injection,
**not** legal player construction or a registered world change). Its native
collision rectangle crosses the north ray without touching the sole;
it rejects pre-cast and newly obstructed landing without rewarding or
reserving cooldown, then restores the clear ray and catches next time.
The older east-facing `[95,147]` to `[95,148]` physics fixture is intentionally
**not** an approved live spot. Revalidate all three approved pairs against
the final integrated base; no new terrain, NPC placement, colliders or spot
registry is added here.

Asset audit metadata reported by Mai/Dot-On, for the later renderer only:

- Fish inventory icons: `Food_Icons_NO_Outline.png` (128×192), eight
  16×16 cells with top-left x = `0,16,32,48,64,80,96,112`, y = `32`.
  These are reported candidate icon cells, not species-to-item assignments;
  do not confuse a water animation with an inventory fish icon.
- Fishing rod sheet reported as 576×384: rows `0–2` cast (9 frames per
  row), rows `3–5` reel (8 frames per row). Matching player base rows
  `44–46` cast (9 frames), `47–49` reel (8 frames). Confirm exact direction,
  alignment/pivot and frame pairing in the approved local asset pipeline.
- No atlas rectangle, sprite, asset bytes, renderer or item IDs changed
  in this slice. Asset contents were audited by the mapper/manager; these
  recorded dimensions do not establish a rendered or animated fishing
  feature on this cloud checkout. Final native Windows visual/interaction
  checks are still required.

## Balance remains provisional

The current domain accepts per-spot cooldown parameters of 5–10 game
minutes and reserves cooldown after a successfully landed catch. These
bounds and the geometry test fixtures are **not** locked shipping values;
no fish prices are set by this slice. With separate cooldowns, the Easy
mode's quicker catch and rotating between the lake, river and pond can
change actual reward rates even without a daily cap. Do not infer a final
income rate from the synthetic timing tests. Before choosing item prices
and cooldowns, run real five-minute wall-clock play sessions in the final
integrated game: Standard and Easy, staying at one spot versus cycling
multiple reachable spots. Use comparable initial seed/time/weather, record
attempts, successful claims, released/pending results and elapsed world
minutes including travel, and compare income at the proposed prices with
other farm activities. Review measured results with Dot-On/Pauli before
locking balance. No provisional tuning, global cross-spot cap/cooldown,
or changes to the current mechanics are introduced by this draft.

## QA boundaries

- Native Go cases cover actual dry pier/town pond and collision-ray
  refusal, modal/facing/scene cancellation, held/double/same-tick input,
  timing boundaries, alternative sampling cadence, seeded catalog
  time/weather eligibility including no eligible species, persisted
  sequence through canceled/failed casts, owner isolation, cooldown,
  corrupted pending, full bag versus matching partial stack, synthetic
  reload, immutable one-to-one catalog with invalid/missing mappings,
  detached views in all five phases, and exactly-once B0 delivery across
  handles from the same authority. Also checks a cast becoming obstructed
  before landing (including a synthetic bridge ray blocker), and native
  route/cast/landing at all three reviewed north-facing sites. The real
  owning State/save adapter and Windows input
  path are still required acceptance work, not claims made by this draft.
- Verify the eventual wired interaction with keyboard, mouse, controller,
  high contrast, real Windows input and disposable saves. Audit exact art
  and world placements before that. A Windows cross-build or pre-existing
  Linux synthetic graphical regression does not prove Windows fishing
  gameplay.
- Reviewed repository-pinned gamedev-agent references at `47ad654…`:
  save-systems and Ebitengine architecture/testing and gameplay-systems.
  The slice keeps fixed-tick rules and simple saved IDs separate from
  rendering and uses existing B0 rather than new inventory storage.
