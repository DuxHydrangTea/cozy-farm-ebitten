# Local art coverage and fallbacks

The Git repository contains no game-art PNGs. Ordinary play loads approved sheets from the `assets` directory beside the Go executable. A verified file on its own does not count as a visible integration. These are the actual display roles mapped and tested so far:

| Role | M7 production path | When assets cannot be used |
|---|---|---|
| Player and townspeople | Up to six player layers plus seven named NPC/vendor sheets; documented idle/walk, directional facing and native feet. | Whole-character fallback if required costume layers are unusable. No guessed tool-action frames. |
| Livestock | Hen, duck, cow, sheep and bee; source-mapped idle/walk, duck wet/dry and bee flight where supported. | Distinct species silhouettes, readable hunger/ready cues; care and items always work. |
| Ground and field | Four seasonal grasses, globally aligned path, bare and planted soil, 16 N/E/S/W fence variants; fixed 16px map scale. | Original Go terrain/rail outlines guide movement; no change to collision or growing rules. |
| Crops and house | Wheat, berry, pumpkin, sunflower stages plus farmhouse, workshop and chest. | Unsupported/missing crops stay recognizable, plantable, harvestable and persist by the original IDs. |
| Pens | Coop, barn, sheep shelter, hive, duck pond shore/ripple/deck and conditional empty trough. Ripple removal must not remove the shoreline; pond position stays unchanged. | Per-layer fallback; feeding/collecting never depends on a PNG. |
| Town | Five market-counter surfaces, sign/planter details and fountain from known sheets. | Reach points, localized names, paths and water interaction are retained. A decorative frame isn't evidence of a new bench feature. |
| Scenery | Four tree species (oak, birch, spruce, fruit) drawn at 40 source-defined perimeter anchors per map, including the original gate openings. | Compact source-positioned canopy fallback, also used when high contrast needs it. |
| Inventory | 12 explicitly mapped resource icons on supported HUD, Satchel, Chest and trade surfaces. | Unmapped items show their name, stock and/or procedural glyph, not an invented commodity or deleted save field. |

Use `--check-local-world farm`, `--check-local-world town`, `--check-local-terrain` or `--check-local-art` for private checks. These do not upload or save an image. Normal source QA uses generated colored proxy atlases; a test screenshot of those atlases is not an asset preview. High contrast may deliberately switch off decorative images to preserve readability. No optional decorative omission changes game logic, movement, interaction stands or progress data.

**Owner-requested visual review.** Only an explicit "--review-local-scene farm-pens", "farm-cattle", "town-stalls" or "farm-terrain" run creates a whole game-view screenshot for the owner. The scene uses synthetic day-one data and the original local installation's art. It cannot select a raw sprite, live farm or output path. The game writes a PNG and revision/camera receipt in a new private TEMP folder and never transmits either. Ordinary Play, Demo, QA screenshots and no-capture art checks retain their existing safeguards. Do not publish these private previews in Git or release archives.


### Updated fixed private catalog

The four original M7 names above remain available. M8 adds `studio-clear` and `studio-rain` at the same dusk farmhouse camera plus `farm-pantry`, `farm-compost`, `town-favor` and `town-errand` at their actual locations. Each writes only a composed frame and revision/camera receipt under a new private TEMP folder; no asset sheet, live profile or arbitrary output path is selectable. The data are synthetic and vary by scene rather than always using day one.

M9 ordinary play adds a locally sourced cloud sheet and lantern sprite at the original positions. Runtime precipitation and time-of-day grading are not static textures. Farm review pairs: `weather-clear`, `weather-cloudy`, `weather-rain`, `weather-winter-clear`, `weather-snow`, `weather-dawn`, `weather-dusk`, `weather-night`. Town lamps compare `weather-town-clear` with `weather-lanterns`. Additional fixed real locations: `festival-plaza`, `town-bench-world`, `town-south-corner`, `market-outlook` and `land-plan`. Never publish these privately composed photos or their receipts; ordinary source QA uses generated fixtures.
