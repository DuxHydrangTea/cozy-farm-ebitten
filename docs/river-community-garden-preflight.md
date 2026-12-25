# P5-C community garden preparation and A+C integration

Original C checkpoint: base 1fc2cf37, no bundled town changes. The staging registry was constructed only
by `CommunityGardenQARegistry` (explicit QA); the live desktop wrappers passed
`gardenVisualOff`. The visual phase selector is presentation only, not a
second gameplay state or persistence schema. P5-A/B must provide the real phase
and transaction UI before the garden is exposed. That checkpoint was not a live feature.

- Authored reserve rows 1–4/columns 36–44, existing assets and native half-open
  ground contacts, board community_garden_board [3,43], approach [4,43].
  Fixed 8 hard props / 10 foot rectangles in every phase. Only ground/flowers
  change; no phase-specific physics, save, or mutable global registry updates.
- Explicit registry test appends fixtures/landmark through normal strict pack
  decoder and validates routes, existing residents, clearance, service goals,
  and all 20 residential doorway coordinates. Runtime test checks both
  western/eastern routes, row4/c39, front vs behind board and saved position
  behavior. Old valid feet remain unchanged; an actual invalid overlap recovers
  using the existing validated town arrival [32,24], not an invented nearest
  search.
- Explicit render entry points: `drawTownFrameWithGarden`,
  `townSurveyWithGarden`, `drawTownMapWithGarden`. Soil drawn below actors;
  flowers composed in existing town layers without rebuilding the ground cache.
  Static first pennant frame for funding/construction or reduced motion; only
  garden fixture changes, not the original market flag.
- Existing source profiles: Signs [2,152,27,40]; Benches [33,6,31,21]; lamp
  Lanter_Posts [0,0,16,48]; pennant Pole_and_Bunting_1 [0,0,32,32] eight
  native frames; pot barrels [16,32,16,32]; lumber Outdoor_Decor [1,197,14,24];
  crate Crate_Anim [17,18,15,14]; basket Picnic_Basket [0,0,16,16];
  soil FarmLand_Tile_Squared_01 [0,0,16,16]; Flowers [64,64,16,16],
  [0,96,16,16], [48,64,16,16]. Source crops are re-used from the existing audited
  town profiles, not downloaded/generated. Original licensed PNGs are absent
  on cloud and not included.
- F4 skips duplicate board pin and links landmark 4 to the real approach.
  Current cooking B brings 12 rows after garden; retain normal 18/14 logical
  labels by shifting legend rows to y195–536, footer to y585, rather than
  shrinking fonts (logical 1280x720). Both logical viewport tests cover pin
  separation and legend bounds; actual font legibility at 960x600 remains
  native acceptance.
- Final gates: typed Cloud phase adapter and Pink board panel; actual native
  alpha/occlusion/lighting and 960x600 + 1280x720 images; complete integrated
  normal-controls F4 → close → walk via west/east → E/X, donation/claim through
  B, exact state transition and F8; actual ordinary save/reopen. No fake
  screenshot or reclassification of QA geometry as playtest.


## Integrated A+C candidate (third isolated checkout)

The actual A typed `State.CommunityGardenView().Phase` now directly supplies
the walking, survey, and F4 render helpers; no second phase enum, no Draw
reward, clock changes, registry mutation, or ceremony marker. The bundled town
adds the eight approved fixed fixtures and single fourth landmark. B is not
implemented here: actual E/X panel actions, confirmations, UI cancellation,
ceremony detection and native interaction acceptance remain Pink's scope.

Public route invariant from the inherited full suite requires every venue
approach to connect to existing paved streets. Add exactly 19 previously
grass-only cells of the existing warm cobble profile:
[2,51,9,1], [2,44,1,7], [3,44,2,1], [4,43,1,1] (r,c,h,w).
This connects Apricot Road [10,52] to [10,51], [2,51], [2,44],
[4,44] and board [4,43], without painting over old paved cells or old fixture
art AABBs. The adjacent board's new art may overlap its own approach-side
paving by 6 px (rows 2–3); its two foot contacts remain clear of the route.
The original west access remains walkable over grass. Native cobble trim/
grass rim, board alpha, lighting and actual viewport labels remain Dot-On's QA.

The inherited market/fishing pin regression uses the same fixture pin filter
as the real renderer. Preserve F/3/Q/H/G/B and single marker 4. Normal legend
fonts remain 18/14 logical units. Actual path witness uses ordinary State.Move
from real arrival via paved F4 landmark to authored board stance. Real A
domain donation, dawn and claim flows run at this stance in world/save and
desktop copy-only visual tests, including ordinary/dense advancement and
v1/v2/v3 saves. The old no-board failure and old overlapping position are
reconstructed with a stripped temporary registry, never a replaced merchant ID.

Web allowlist adds the exact app-owned QA fixture JSON, no image/source
art. Both native and WebAssembly builds use the same actual bundled map.


### Durable save compatibility
The incoming A v5 protection delta is applied on this isolated A+C tree.
Only the first confirmed material contribution upgrades the save to version 5;
render/preview/cancel/failed contribution/ceremony checks never upgrade. Once
durable, travel, room visits and claim keep v5. Strict old and malformed inputs
fail closed; v1/v2/v3 without progress remains compatible. The future affinity
v4 lane is separate and must retain v5 precedence when combined. The actual
board tests and old-position recovery remain unchanged.
