# River: ambient wind and falling foliage

River renders a slow, shared breeze across the farm and town. Nearby vegetation follows the same wind front but individual tips do not move in lockstep. Existing rain increases the breeze slightly. Annual crops keep the independent brush-through response when the player touches them; the combined displacement is capped. Woody orchard canopies, scenery trees, shrubs and planted pots keep their lower trunk, roots or container still. Art comes entirely from the existing atlases.

## Authoring and accessibility

The optional `wind` member of `content/river/terrain.v1.json` belongs to v1. Set `strength: 0` to disable ambient movement **and falling leaves** without disabling foot contact. Try `0.35` for a reduced breeze. Set `leaves.max_visible: 0` for sway without airborne particles. Existing packs with no `wind` keep the former still look. A profile's `tip_px` is native maximum travel before rain modulation (at most 3); `still_bottom_pct` is the fixed lower portion of the visible plant. Short annuals share their existing planting pivot. Extras in `town_sprites` select tree, shrub, flower or planter profiles by stable sprite ID.

Registered trees automatically inherit the tree sway. A tree sheds only when its species specifies a `leaf_sprite` explicitly included in `wind.leaves.allowed_sprites`; the shipped pack uses the native oak/birch leaf and spruce-needle particles; the fruit-tree definition shares the oak leaf. Crops, flowers and planters do not shed. Leaf births are rooted in opaque canopy pixels. Cadence and lifetime are defined in normal 60 Hz ticks. The renderer's fixed leaf list, visible region, native frame and local seed determine what gets drawn. No per-plant motion state is persisted, no simulation randomness is consumed, and assets, collisions, timing, economy and saves are unchanged. Survey art stays static.

## Reproduce

Use `--river-debug --scene wind-field` or `wind-town` for unsaved daytime views. Append `-off` to disable wind for the comparison only, `-f8` for collision views, or both in that order. Existing gameplay never opens these fixtures. For a 12 s, 30 fps side-by-side native replay, set `COZY_WIND_REPLAY_DIR` to a new empty directory under TEMP and run `go test ./internal/desktop -run '^TestRecordRiverWindComparison$' -count=1 -v` with the local assets present. The output file is 768×240 RGBA; each half shows one 384×240 crop of the actual native renderer from identical state. Both halves retain foot contact; only wind/leaves differ. Six seconds show the farm and six seconds the town.

The recording checks fixed roots and unchanged row texels on the native GPU for six existing art sources, compares F8 over unchanged art, checks that stationary and moving scenery both respond, and verifies leaf visibility in both views.
