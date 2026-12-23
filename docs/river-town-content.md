# Authoring the River town

The farm and town are separate scenes. Change `content/river/town.v1.json` to edit the town without editing Go or a save. The shipped **Phố Bến Sậy** is a 52×40 market town with eight complete buildings, three stalls and a fountain plaza. Only the seed greenhouse and produce counter transact. The player's arrival is below the square; walk south between the lamps to return to the farm.

- **Identity:** Keep the scene, venue and resident IDs stable if you rename or translate them. The `name` and resident `line` are display text. The optional `venue` association uses a fixture ID; for an independent resident set `venue` to `""`.
- **Coordinates:** Cells are `[row,column]`; 1 cell is 16 native pixels. `ground` entries paint `[top row,left column,height,width]` in list order on a grass background; use `road`, `plaza` or `grass`. The farm portal and safe return cell are separate; so are the town exit and arrival.
- **Plaza inlay:** Optionally set `plaza_inlay.asset` to an existing relative PNG and `plaza_inlay.source` to one native `[x,y,16,16]` crop. Without this field the plaza uses ordinary paving. The inlay changes artwork only; it never changes collision, routes, services or save data.
- **Fixtures:** `sprite` is a registered sprite ID in `objects.v1.json`, not a filename. The art's bottom center is 8 px below the cell center. `solid` is `[left,top,right,bottom)` in *native pixels relative to the cell center*, not the whole artwork or a tile count. Use `[0,0,0,0]` for pass-through decoration. A venue's `approach` is a nearby walkable cell. Ordinary decor has service `none` and omits the approach. A separate village attraction or information desk can use `talk`.
- **Town-specific framing:** Optional `frames` entries select an existing sprite ID and exact `if_asset` PNG path, a source rectangle `[x,y,width,height]`, and visual `draw_offset` in native pixels. A replacement PNG retains its own sprite crop. Omitting the list preserves the original frames. Do not change a global farm sprite to adjust only its town counterpart.
- **Residents:** Choose an existing `skin` (0–6); the person's home cell and optional venue are independent of farm NPCs. A vendor should stand near the approach to their venue; vendors at `seed_shop` and `produce_market` do different jobs.
- **Check before play:** From the repository root, run `.\cozy_farm.exe --river-content-check --content content/river --assets assets`. This checks known art, duplicate IDs, support for services, sane native bounds and paths a player with the configured foot size can actually traverse to **every** public venue, resident and exit. It never examines a live save.

The fourth document is optional only for packs from before towns: if `town.v1.json` is absent the loader uses the shipped town; an existing malformed document is an error. The pack digest includes the effective scene and dialogue, so that a future client and server can detect mismatched layouts. This is not a network service.

### Town-only native artwork and collision

The shipped layout is **52 columns × 40 rows** (832 × 640 native pixels), with eight buildings, three different market stalls and a fountain. The circulation loop connects the west glasshouse garden, northern inn and meeting house, east-side housing, southeast forge and southwest quay approach. The entrance and shop approaches are authored cells, not derived from a screenshot.

Define reusable town assets in the optional `art` array. Each entry has its own `town.*` ID, portable PNG `asset` path, native `source: [x,y,width,height]`, `draw_offset: [dx,dy]`, and `solids` list. Include any roofs, corners and partial-alpha shadows in the selected complete frame. Drawing is bottom-center at the fixture's cell center plus `[0,8]` and the authored offset. The optional `sort_y` adjusts the depth line relative to that same cell center, not the crop's top; normal PNG alpha decides what is visible behind and in front of a roof. F4 uses the same ordering and exact art.

Reference the local ID in a fixture's `sprite`, and keep that fixture's old `solid` at `[0,0,0,0]`. Each profile rectangle is a native half-open `[left,top,right,bottom]` relative to the cell center (the draw offset does not move the collider). Use multiple narrow rectangles where two visible posts leave a gap, or `solids: []` for an overlay. A profile's measured geometry is reused by every instance, and both movement and the F8 overlay read exactly those same world rectangles. Do not use opaque roof extents as the ground collider.

Packs without `art` continue to use their registered global sprites and per-fixture `solid` unchanged. Referenced town-local PNGs are required: missing files, crops outside their atlas, geometry outside a sprite, and profiles clipped by the map edge are errors, not an invitation to substitute another farm object. No global sprite, farm collision or save ID is changed by registering a town-only profile.

### Clock-driven residents

Edit `content/river/town-life.v1.json` to change the cast's habits and short Vietnamese speech without rebuilding. Match each `resident_id` to a stable resident in the layout. The two `merchant` routines stay at their named counters at all hours. The five `ambient` routines cannot open transactions or catch the interact button: when the player pauses nearby they can speak in bubbles. Browsing a menu, surveying with F4 or checking F8 suppresses chatter. Nothing is deducted from a pocket or paid to an NPC during a routine.

A routine has a facing, 1–6 short lines and optionally a `walk` with `start_minute`, `end_minute`, `slot` (0–2), and `stops` in **relative [row,column] offsets from that resident's home**. Add cardinal legs only; the return to home is implicit. To retire indoors, put the home at a real doorway and set `retire_at_home`. The content checker rejects routes through obstacles, public counter cells or a portal. Keep two doorway spaces occupied only by staff and leave player approach lanes clear.

The clock deterministically determines position and pose; at most two residents walk at once, and only one nearby speech bubble can appear. All seven are outdoors at midday; after 20:00 the two residents assigned doorways retire. F4 draws the same positions as the street, without speech. Opening the inventory, trading and viewing the map pause the clock. No NPC-tick save writes, separate wallet or multiplayer service are introduced. A custom pre-schedule layout with no companion keeps its own static cast; a malformed supplied file fails validation.

### Native floor terrain

Town ground is painted in patch order, then resolved **by the material of each cell and its eight neighbours**. This is visual: neither a curb nor a cobble tile adds a collider or changes where villagers walk. `floor_materials` is optional for old town packs; their existing road/plaza renderer and optional `plaza_inlay` remain valid.

- A `brick_rim` profile has an atlas `asset`, a periodic `fill` rectangle (width and height divisible by 16), a native 32×32 `outer` rim and a 48×48 `inner` rim around a one-cell recess. Keep the transparent edges of the source art. One outline is formed around the entire connected shape, with distinct authored outside and inside corners. The brick bond keeps its phase across cell boundaries.
- A `cobble_3x5` profile uses a 48×80 native `sheet`: a 3×3 body above a 2×2 inward-corner donor. Bare exterior dirt uses the underlying native road/grass edge. The renderer does not remove all pixels sharing that dirt colour; enclosed stone highlights keep their real pigment.
- Set a ground patch's `kind` to the desired profile ID. Give each profile an explicit `open_to` list of other paved IDs (for example `["road","cobble"]`), or `[]` to retain a distinct edge. Connections work in both directions. The four cardinal and diagonal neighbours determine its actual straight edges, elbows, notches, narrow branches and T-junctions; grass is never implicitly another paved surface. All rectangles are native `[x,y,width,height]` relative to their own whole PNG. Do not include unused raised-wall or stair art in a level-floor profile.


### Linear scenery, protected streets and native animation

`boundary_profiles` declares a family and the exact native frame for each connectivity mask it needs. Use N=1, E=2, S=4, W=8, then declare boundary cells in `boundaries`. Adjacent cells of the same profile join even if authored in separate runs; different profiles never join implicitly. The post core and optional horizontal/vertical ground bands generate the same contacts for walking, validating routes and F8. Leave actual cells empty for garden entrances. Do not stretch an end sprite over a missing branch.

`clear_lanes` declares rectangles [top row,left column,height,width] with a minimum clear width (3 for lanes, 4 for primary streets). These are guarantees, not paint instructions: mark a connected walkable material underneath and move trunk bases, planters, benches, merchandise and fence ends off the promised width. `roadside_sprites` lists profiles whose feet may not spill onto the dirt-road travel surface, including when the anchor is just outside the street. A fountain or public seat belongs in a separate plaza island, not inside a signed travel band.

A town art profile's optional `loop` takes an existing PNG, the complete first native frame (`source`), `stride` between frame origins, `frames`, `hold_ticks` and a native `draw_offset` to align the painted base with the static variant. Reference image bounds are checked for every frame; the physics base stays unchanged. With `visible_minutes:[420,1080]` a purely decorative loop (e.g. the butterfly at the nursery) is displayed from 07:00 up to but not including 18:00. Blocking objects and services cannot opt out of visibility. No animations or art are downloaded.

See the [Vietnamese asset selection and visual QA notes](river-town-asset-audit.md).
