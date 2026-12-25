# P4.1 • Nội thất nhà chính (MVP)

One 12×10 native-tile room, one existing protected farmhouse, no combat/
dungeon, no new art, no other house interiors and no new FarmItem,
outdoor Kind, currency or produce bag. The user-approved P4.1 spec sets
scope; Dot-On approved the B catalog, prices below, seven floor items,
and exactly-one starter single bed on first entry.

## Play
- Stand **on** the current outdoor doorstep and press E / controller X to
  enter. Aim at the existing adjacent sleep approach to use original sleep;
  explicit existing mouse HUD sleep remains unchanged. Neither portal
  advances the clock or implies sleep. Missing/incompatible interior art
  shows an explicit message rather than sleeping by accident.
- Inside, the actual doorway is at the bottom centre (outlined), E/X to
  leave. Normal movement uses established River speeds and the same sole,
  normal clock/dawn settlement. Build and review panels pause the clock.
  The bed is a decoration/accessible anchor in this MVP; sleeping remains
  the existing outdoor interaction, not a new timer.
- B / pad Y opens/closes decoration. Order furniture directly from the
  interior catalog for existing coins. Pieces enter keyed interior build
  stock, not the 36-slot produce bag. Starter bed is placed exactly once
  on first entry, free, with no reward event or transaction sequence.
- Mouse hover/selects position, item and fixed controls. WASD/arrows move
  the cursor, Z/X cycles catalog, P previews purchase, Space previews
  placement, M selects a piece to move, R previews reclaim. Standard pad
  LB/RB cycles item, left stick moves cursor, D-pad up/down selects action,
  A previews, B backs out. In review, left/right move between default
  Back and Confirm; Enter/A commits only when Confirm is selected. Mouse
  confirms with matched press/release. Esc/Back, focus loss, F5 and
  save-exit invalidate old reviews.
- Move retains stable ID; reclaim returns one furnishing to build stock,
  never a coin refund. Reclaiming starter cannot regenerate it. Buy/place/
  move/reclaim atomic, no negative stock, duplicate confirmation or item
  loss. A full produce bag is irrelevant to furniture stock, never
  bypasses the coin/stock check. Additional bed costs 60 coins; P2 fair
  outdoor Bench reward stays distinct.

## Content, art, geometry
Dot-On inspected actual licensed PNG frames on Windows and provided
complete crops and full atlas dimensions on 25/12. Cloud lacks licensed
sprites. Runtime checks exact atlas dimensions, nonempty alpha, physical
foot contact and opaque floor; native audit and render need local art.
No image bytes are in Git.

Native source coordinates (x,y,w,h); pivot relative to crop; Foot is
half-open (minX,minY,maxX,maxY) relative to pivot. Collider dimensions
are authored geometry for native F8 acceptance, not a claim that cloud
measured every source pixel contour. The native table alpha bounds are
(8,8) through (41,40) inclusive, i.e. Go half-open rectangle
(8,8)-(42,41); both the original 48×48 crop and authored foot are unchanged.

| Asset (Buildings/House_Decor/) | Atlas WxH | Source | Pivot | Foot | Snap | Xu |
|---|---:|---|---|---|---:|---:|
| Beds.png — single bed |112×192|(32,0,16,32)|(8,28)|(-7,-12,7,4)|16|60|
| Chairs.png — chair |224×448|(16,0,16,32)|(8,28)|(-6,-4,6,4)|4|18|
| Tables.png — square table |336×896|(64,16,48,48)|(24,36)|(-15,-8,16,4)|16|40|
| Furniture_Other.png — double cabinet |192×352|(0,80,32,32)|(16,28)|(-14,-5,14,4)|16|45|
| Furniture_Other.png — small cabinet |192×352|(0,0,16,16)|(8,12)|(-6,-4,6,4)|4|22|
| House_Plants.png — yellow potted flower |208×640|(64,0,16,32)|(8,28)|(-4,-3,4,4)|4|12|
| Kitchen_Furniture.png — decorative oven |112×96|(0,0,16,32)|(8,28)|(-6,-5,6,4)|16|45|

Approved provisional prices are in content/river/interior.v1.json; tune
after gameplay review, not by editing existing resource values. Oven is
**decor only**, no station/recipe overlap. Verified wall picture in
Indoor_Decor.png is deferred, not placed as floor furniture or rotated.

- Buildings/Houses_Interiors/Wood_Floor_Tiles.png 128×128: native light
  wood 2×2 repeat (32,0,32,32), x32/48 and y0/16 tile origins; full repeated
  pattern, no guessed edge/corner tile.
- Buildings/Houses_Interiors/Interior_Walls.png 224×96: peach native
  3×3 patch (0,48,48,48), columns x0/16/32, rows y48/64/80. Upper wall
  repeats actual middle strip with end caps, sides repeat verified edge
  tiles; bottom trim leaves two cells open. No invented door sprite.
- Room 192×160; walk rectangle [16,48,176,144), door stand (96,132),
  reserved doorway [80,120,112,144). Wall tiles do not overlap walk.
  E/X at opening returns to CURRENT House.Door approach, validated by
  farm route and sole. Starter bed (48,80) leaves access (48,96).
- Foot collision separate from art frame; normal mover and 4px route
  graph share the continuous swept-sole test. Reject overlaps, wall/door
  placement and inaccessible feet or configured interaction approach.
  Route runs at preview/commit/load, not each frame; UI caches verdict
  by snapped request and transaction sequence. Props and player share
  the ground-depth list, nearest uniform integer 3× camera. F8 draws
  physical rectangles and player sole.

## Durable state
One State.Interior (protected singleton house ID, room ID, stock map,
stable monotonically increasing placement IDs and optional local visit).
The canonical farm Player is parked safely at the outer door while local
visitor feet move; no duplicate clocks, inventory or avatar. Exit resolves
the current House door including after building relocation. Old v1 farm/
v2 town saves retain version until first entry. Once interior exists,
v3 covers farm, town and interior; older builds reject rather than
silently overwrite furniture. Observed atomic save writer unchanged.
During loaded-state validation invalid local feet alone recover to
reserved door; corrupted placements/missing catalog reject, not erase.
No migration grants stock except one starter on initial entry.

Stock-only placement commits share canonical TransactionSeq and emit
EventDecorPlaced with SourceID interior:2:<decorID>:<placementID>; buy
uses B0 coin-only debit, move/reclaim EventTransaction. Starter emits
none. No FarmItem/Bench conversion, no collection progress from preview
or render. This is the event seam for collection follow-up.

## Reproduction and native verification
Headless domain, observed save and UI tests cover full bag, full decor
stock, stale wallet/tickets, cancel, invalid grid/wall/door/overlap,
swept collision, closing a real corridor, protected house relocation,
v1/v2/v3 and local feet repair, starter reclaim and re-entry/reload,
dawn settlement, normalized keyboard/mouse/standard-pad input,
1280×720 and 960×600 geometry. Headless scenes use real authored catalog
and transaction path; source decoder/native draw are separate. No
physical controller or actual user save used. Cloud skips native PNG audit
if licensed art absent. On Windows, set COZY_QA_ASSETS to licensed asset
root and run go test ./internal/desktop -run '^TestNativeInteriorAuditedFramesAndSoleGeometry$' -v -count=1.
Then run the existing isolated executable with flags --river-debug
--assets <assets> --growth 1 --scene <scene> --size <size> --capture
<new TEMP PNG>, for each of these scenes at BOTH 1280x720 and 960x600:

- interior-starter
- interior-empty
- interior-decorated
- interior-decorated-f8
- interior-preview
- interior-blocked
- interior-review

Inspect actual floor seams, complete wall caps and open doorway, source
alpha, perspective/feet, occlusion and F8, clear bed approach, all seven
furnishings, readable VN text, unchanged outside hotbar, safe default
confirm and red doorway preview. Use disposable saves for actual play,
purchase/reclaim/move and reload. No native visual or play acceptance
claimed by cloud; Dot-On owns those gates.
Reviewed project-pinned Ebitengine architecture/testing, assets/animation,
text/UI, level-design/game-UI/save-system guidance at 47ad654…: separate
Update/Draw, verified source regions and pivots, focus and safe logical
canvas, same mover/route geometry, versioned atomic saves.
