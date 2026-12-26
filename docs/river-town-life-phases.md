# Town life V1 companion content
The runtime's TownLifeFrame and YardFrame remain clock-derived, read-only
projections. The additions below are optional; old authored layouts and saves
retain their old schedule and look semantics when the new fields are absent.
This schema implementation contains no new production routes, art or actors.

## NPC phases
An ambient resident's existing walk may specify `phases`, each with
`hours:[open,close]`, `stops:[[rowOffset,colOffset],...]`,
optional `dwell_ticks` (one per stop, default 48, range 12–540), and a
stable `activity` ID for authoring/documentation. Windows exactly partition
the resident's existing awake shift; at most four, each at least 90 game
minutes. The old stop array remains validated as the legacy reference.
Each route is a closed tour from/to the existing home, with at least one
complete tour during the phase. A phased leg uses 1–9 axis-aligned native
16px cells: at 40 ticks/cell the whole leg must fit in its assigned 360-tick
active slot. Longer legs remain supported by the unchanged legacy scheduler.
Wait at an actual waypoint if the next leg would cross the active slot,
pad each tour to a whole slot, and return home before changing phase.
No fade/teleport between routes, no per-frame pathfinding. The current
per-district cap, stationed merchants, work/night pose rules and real
greeting/affinity target remain unchanged. Work must still be reachable
at a fully visible stationary dwelling stop during its actual authored hours; validation checks the compiled timeline, not just route membership.

## Optional fauna and stationary water looks
`YardLook.optional` defaults false. Existing required atlases must retain
strict loader behavior. New optional looks with missing or invalid local
art may be omitted visually by the renderer; the pure projection cannot
touch gameplay, inventory, observation events or saves. `YardClip.asset`
and `sheet:[width,height]` can override the base atlas **together** for
one clip; dimensions and every frame still require validation, and the whole
document retains its atlas budget. `YardAnimal.visible_minutes` optionally
overrides the default 06:00–19:00 interval (half-open).

For opaque water sprites, `mode:"water-static"` requires an optional
stationary look (no stride/directional/night clips), no land route, and
`water:{anchor:[row,col],sequence:[{"clip":"idle","repeats":3},...]}`.
First clip is idle; repeats 1–8, max 12 beats, total ≤3600 ticks. The native
rectangle is footprint-validated with an additional 8px wet margin, not
just the anchor tile. No overlap with real fishing stance/target, service
approach, portal, scenery contact or another opaque water actor footprint. The pose keeps a fixed anchor and
uses authored clips only; complete cycles before closing, then idle.
Actual color, alpha, pivot, frame heading, water edge and timing require
native asset review before adding production rows. The water-static flag
allows renderer placement on the water layer; no new collision.

## Optional stationary land looks

An ambient actor may specify `mode:"land-static"` with
`land:{anchor:[row,col],sequence:[{clip,repeats},...]}`, an optional look,
no stride/night/directional motions, no yard/stops/travel and no water field.
The anchor's native foot must be dry grass, away from existing yard sweeps,
scenery, fishing, services and portals; the full art envelope stays in the map
and does not cover fixed scenery or another stationary land envelope. Water
and land visual rectangles may overlap at transparent edges, but the land
foot cannot overlap stationary water art. Author review must check **actual
union alpha** and depth order with neighbouring animals and buildings before
authoring production data; do not infer opaque coverage from a transparent
atlas rectangle. A land-static pose is ordinary depth-sorted (player wins a
tie), never drawn in the water layer. It does not change physics or saves.
The same bounded clip-beat/timing rules apply as water-static: starts with
idle, 1–12 beats, repeats 1–8, complete cycles then idle until closing,
max 3600 ticks. Quiet/RM uses the first idle frame, never a catch/croak frame.
Missing/wrong-size/corrupt or alpha-empty optional artwork omits the entire
look at its original index; required art stays strict.

The optional production frog has 32px frames, pivot [16,20], grass anchor
[31,116], idle/rest 2 frames, croak 8, catch-fly 10; no hopping or hit-flash.
Its 520-tick sequence is idle×8, croak, idle×3, catch-fly (06:00–19:00).
Only source-pack metadata is included; no new/redistributed art. The synthetic
fixture verifies the contract independently of the production entry.
