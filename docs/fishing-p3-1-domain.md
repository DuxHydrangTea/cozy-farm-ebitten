# P3.1: Fishing world, economy and save contract

First playable slice: free rod introduction, three audited places, three stable
fish species, deterministic waiting/bite/reel, pending catch, and the existing
River inventory and atomic save. The core below is wired into the real River
`State` and observed save API. The original standalone domain tests remain;
desktop input, art, native window acceptance and balance are separate gates.
This is not the final complete species roster or a new fishing economy.

## Player interaction contract

- **First rod**: go to the residential district pond beside Chú Đức. On the
  marked dry south-bank tile at `[32,119]` face north toward `[31,119]`. Any physically valid standing position within that tile works without
  aiming for its center. Invoke the explicit fishing selector and confirm **receiving the free rod saves
  progress**. The rod becomes available only when the existing observed
  whole-State writer succeeds. No wallet charge, hotbar item, bag space,
  separate stock, automatic grant when approaching, or ambient NPC E/X
  takeover. A failed save leaves fishing locked; the same introduction can
  be retried once writing is possible. No-save QA is a separate deterministic
  synthetic fixture, never substituted for a real gameplay save.
- **Select/stow**: approved desktop contract is F or explicit `Cần câu` HUD
  button; controller uses existing Menu → Túi → select Cần câu → A. F is
  unused in River world input; 1–5 tools, 6–8 QuickSlots, E/X interactions,
  existing shoulder cycling, watering/refill, mining swing and build/save
  preemption retain their meanings. Do not auto-select the rod near water.
- When equipped, one fresh merged Space/A/world-pointer action casts/hooks;
  held action through bite does not hook. Wait 2–5 active seconds, bite
  window 1.5 s (Assist 2.5 s), then two timely presses in up to three windows;
  Assist widens the target, Easy lands on one timely bite. End boundaries
  are exclusive, start inclusive. No stamina, bait, coins, button mashing,
  daily cap or extra penalty. Move away, change context or cancel before
  landing without loss; a consumed cast serial stays consumed.
- After landing, a pending fish is exact and durable. Keep it until an
  explicit claim succeeds, or explicitly confirm release of that exact
  fish. A full bag is not a failure that deletes a catch. Free capacity or
  space in an existing matching stack permits the same pending fish to be
  claimed. Walking away, hiding a panel, pausing, travel, or save/reload
  must not lose or reroll a pending result. Cooldown is reserved after
  landing, not after claim. Claim grants one item and one B0 event.

## Authored stances and provisional balance

All coordinates are native **row, column** (16-pixel tiles); all face north.
The same active scene terrain/water mesh, sole, current solid-object foot
rectangles and active surface mining `Ground` rectangles gate casting and
landing. An arbitrary water tile/fountain, blue art pixel, occluded ray,
wrong facing/scene or wet/blocked sole never authorizes fishing. Depleted
surface deposits do not block rays.

| Stable ID | Scene | Dry stance | Wet target | Approach |
| --- | --- | --- | --- | --- |
| `lake-pier` | Farm lake | `[94,145]` | `[93,145]` | West approach `[94,141]`, east along deck away from boat |
| `town-pond` | Town residential pond | `[32,119]` | `[31,119]` | Actual town gate, public path east; only introduction here |
| `river-bridge` | Farm flowing river | `[55,170]` | `[54,170]` | Starter `[59,93]`, via `[56,93]` and `[56,170]`, then north one deck cell |

`FishingSpotAt` returns the approved cell only if its physical stance and ray
are currently valid. The in-world marker shows the entire authored tile:
there is no hidden 7-pixel circle. The actual feet must still be inside that
dry tile, not on a neighboring tile or a walkable fringe of the water tile.
The sole and ray checks use the actual off-center player location. `FishingSpots` exposes detached metadata for wayfinding;
it does not itself authorize a cast. A custom layout incompatible with an
existing fishing payload must fail validation rather than silently deleting
pending data; choose the compatible content. Legacy saves with no fishing
member remain valid without inventing a seed.

Current measured-tuning starting point (not shipping lock): cooldown **7 game
minutes per spot**, absolute game time. Fish catalog entries are the only new
IDs, with the approved semantic names and prices. Weather bonus means the
existing `State` rain intensity is positive; local-hour intervals are
start-inclusive/end-exclusive, and repeats by 1440 game minutes.

| Stable species | FarmItem ID | Display | Base weight | Habitat/time | Rain bonus | Sale coins |
| --- | ---: | --- | ---: | --- | ---: | ---: |
| `common` | 74 | Cá thường | 70 | All three, any time | 0 | 6 |
| `river` | 75 | Cá sông | 25 | River only, 06:00–22:00 | +5 | 10 |
| `rare` | 76 | Cá hiếm | 5 | All three, 12:00–22:00 | +5 | 20 |

Weights are normalized only over the eligible species for that actual spot,
hour and weather. Catalog category `fish`, logical icon keys `fish.common`,
`fish.river`, `fish.rare`. Existing shipping and produce-market sell paths
use the canonical item and price; no separate wallet. Fish do not become
resident order requirements, old recipes or seed-shop products. No other
persistent ID or inventory range is repurposed. The cooked/collection/etc.
future content must coordinate with the catalog rather than bypass it.

Before locking prices/cooldowns, compare actual five-minute wall-clock
Standard/Easy journeys at one spot versus rotating multiple reachable spots,
with comparable seed/hour/weather. Record attempts, earned claims, pending /
released fish, travel and game minutes, and compare resulting coins with
other farm activities. Separate balance from renderer/FPS and don't impose
an unapproved global cap or per-day penalty.

**Internal-test rebalance:** prices 6/10/20 replace the earlier 8/14/25
starting point, equally in Standard, Assist and Easy. Cooldown stays 7 game
minutes and all species keys, RNG, weights, habitat/hour/weather eligibility
and save data are unchanged. Already paid historical receipts and wallet
balances retain their actual old unit prices and totals; an unpaid shipment
contains quantities, so its displayed estimate and next dawn settlement use
the current catalog prices. New counter quotes use the current price and a
stale preview must be reconfirmed. This is not a shipping-price lock.

## Canonical authority and saves

The only production mutation entry is `*river.State`: private
`newFishingAuthority` is used by the State-owned binding and pure domain
fixtures. Desktop/renderer cannot construct a second independent authority.
`State.Fishing` is an optional member of the same saved `State` (the pointer
is serialization state, not an editing API); `fishingRuntime` is private and
transient. One binding is created on confirmed first introduction or after
successful `ValidateLoaded` on a newly decoded State. Loading/validation
never rerolls pending, and an absent legacy member remains absent. Same
State pointer persists through farm↔town travel. A replacement or in-place
edit of the durable member, stale binding, shallow State copy with a foreign
runtime, malformed pending, unknown species/spot, future cooldown beyond
supported bounds, or unbound nonempty payload submitted to the writer fails
closed. Do not replace a live authority from an earlier snapshot.

Save shape: optional `"fishing":{"version":1,"seed":1234,"progress":{…}}`.
`FishingProgress` stores unlocked rod, consumed monotonic `CastSerial`, spot
cooldowns, claimed discoveries and exact pending `{CastID,Spot,Species,Quantity:1}`.
The separate stable seed is generated by `save.NewFishingSeed()` only for a
confirmed actual introduction, never from weather-mutating `State.Seed`,
UI tick, map, draw, save load or open. Deterministic no-save fixtures inject a
fixed positive seed. The private adapter stages the candidate in the same
`State` during the synchronous `SaveRiverObserved` writer; all gameplay
commands remain blocked during that writer. A failed observed write rolls
back the absent member and retains that seed for the next explicit retry in
this session. It cannot enable any cast. If the process exits before a
successful introduction write there was no accepted roll; normal observed
revision/reload semantics remain authoritative for uncertain write failures.

`save.decodeRiver` uses `MigrateFarm` and `ValidateLoaded`; `SaveRiverObserved`
uses the existing State validation, full JSON marshal, observed revision and
atomic replacement. During intro pass that actual writer; never use a no-op
writer for live gameplay. No second save/journal or save-format/zone-version
bump. After a successful cast the consumed serial is copied immediately to
`State.Fishing`; in-flight timing is transient upon load. Landing copies the
exact result and cooldown, no grant/event. Claim commits a B0 transaction
for the one fixed approved item, consumes pending/discovery, and publishes
matching progress synchronously before returning the single `EventFishCaught`
(`SourceID=fishing:<spot>:<castID>`). Failure, stale claim, cancel, release,
view and load emit no event. No fallible callback or separate write between
B0 grant and the synchronized progress. Ordinary saves persist both as one
payload. A competing process with a stale observed revision cannot overwrite
the committed file. Independent in-memory unsaved sessions are not a shared
online economy. Avoid a downgrade: older builds may reject new item IDs or
ignore/remove the new fishing member. Keep a real backup before opening an
older executable; rolling back a new progress format is unsupported.

## State API and desktop integration seam

- `FishingStatus() (FishingView, bool, error)` and `FishingSnapshot()` give
  detached view/rod committed flag/durable snapshot. Read-only, safe in Draw;
  never allocate a new binding or advance the clock.
- `FishingSpots()`, `(*State).FishingSpotAt(facing)`,
  `FishingItemForSpecies(key)` provide detached/immutable metadata. Verify
  actual fish category/tag and approved icon mapping, no per-claim resolver.
- `FishingCanIntroduce(in)` checks the actual pond stance/facing/ray/blocked
  context. `FishingIntroduce(confirmed,in,seed,write)` only after explicit
  confirmation, where `seed func()(uint64,error)` and
  `write func(*State)error` is the existing observed whole-State writer.
  Returns changed only on successful commitment.
- `FishingCast(spotID,target,in,mode,tick,fresh)` requires actual fresh
  merged action-down, valid dry stance/wet target/ray and stable approved
  species. `FishingAdvance(tick,in)` uses the separate **60 Hz fishing-active**
  clock; do not increment during unrelated menus, focus loss or pause and
  never pass raw global elapsed ticks. Do not forward a cast edge as a
  second hook. `FishingCancel()` clears unlanded active attempt only.
- `FishingClaim(castID)` returns the one B0 event only on successful transfer;
  `FishingRelease(castID,confirmed)` explicit exact pending opt-out. Check
  actual focus/action ownership before these commands. Never call from Draw.

The desktop adapter owns one `riverFishingInputGate` per current State and
one `riverFishingConfirmation`. Pass one merged physical keyboard/pad and
world-owned mouse-down sample after modal/HUD routing. A duplicate/stale
active tick is rejected; require every physical action source neutral after
selection/focus/modal/exit/scene interruption before a fresh edge. A mouse
press begun on HUD never becomes a world cast by dragging onto the map.
Exact preview binds State pointer, pending catch and Claim/Release action;
interrupt on save-exit (before Stay/Discard), focus, other menu, tool/context
or owner replacement. Reopening requires fresh preview and confirmation;
old pressed mouse release cannot spend or release. Keyboard/pad acceptance
uses a fresh action, consumes preview and disarms pointer. Keep F5/HUD save
preemption consistent with existing world updates so a same-frame mutation
is not falsely described as already saved. Pending remains through all
these UI transitions. Existing watering/rain, B0, resident orders, mining,
workshop and save-exit behavior remain separate, not replaced.

## Art and acceptance boundaries

Prior mapper/manager audited candidate food atlas `Food_Icons_NO_Outline.png`
128×192: 16×16 cells x 0/16/32/48/64/80/96/112, y 32; use only the exact
approved per-species cells. Water fish animation is not the inventory icon.
Rod sheet reported 576×384 rows 0–2 cast 9 frames, 3–5 reel 8 frames; player
base rows 44–46 cast 9 and 47–49 reel 8. Confirm actual local filename,
direction/alignment/pivot, clothing pair, rod icon and same existing y-sort
foot anchor in the desktop asset/renderer gate. No licensed art bytes or
real saves are supplied here.

Core evidence includes pure domain timing/input/window and immutable
catalog tests, exact actual `State.Move` routes through all three places on
the merged surface-mining base, real sole/water/ray refusals, synthetic
injected solid-object and active/depleted surface-node ray blockers (not
legal production placements), wrong-location intro, same-State alias and
stale payload/copy rejection, actual same-seed hour/weather results and
frozen accepted roll. Actual disposable observed writer tests cover a busy
writer rollback/retry, legacy absence, active cast sequence reload, pending
full bag reload, one item/event with free slot or matching stack, stale
writer conflict, shipping and real V2/V1 travel/reload, malformed file
refusal without rewriting. Desktop helper tests exercise one merged edge,
neutral rearm, exact preview stale release on simulated save-exit/focus/menu,
and feed the actual State commands in a no-save fixture. These are not
native Windows manual/physical gamepad/asset render acceptance.

Core checks:

```
go test ./internal/world/river ./internal/save ./internal/desktop -run '^(TestFishing|TestRiverFishing|TestEconomyCatalogPersistentIDs)' -count=1
go test ./internal/world/river ./internal/save -count=1
go vet ./...
```

Run exact-head Windows CI, real-asset native smoke/visual checks at 960×600
and 1280×720, and real input/play/balance acceptance separately. Reviewed
repository-pinned gamedev-agent references at `47ad654…` (Ebitengine
architecture/testing, gameplay systems and save systems); deterministic
rules stay out of rendering and the existing B0/observed writer stay the
single gameplay and persistence boundaries.
