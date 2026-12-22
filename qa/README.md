# River

Use `go test ./...` and `./cozy_farm.exe --river-check` with local assets. The latter uses temporary data. Set COZY_GO_QA_EXE to the River executable to verify its command line.

## Historical Classic tests (older executables only)

# Parity and release checks

Run from the root of **Cozy Farm Golang** on Windows. Nothing here requires opening or copying an actual player save.

## First-day oracle

`go test ./qa -run TestDayOneOdinReference -count=1 -v` compares the Go state with 16 rows from the actual Odin simulation: the starting budget and bag, denied early sleep, movement and farmhouse collision, a locked slot, six planted seeds, half-growth at 42 seconds, denied unripe harvest, ripeness at 84 seconds, bag-full protection, six harvests, the following morning, a step straddling dusk, the capped clock, fertilizer growth and the last playable night. Each row compares 11 projected fields. Counts/IDs/flags must match exactly; movement allows 0.001 world units and projected clock/growth allows 0.000001 for Odin's f32 boundary.

`qa/odinoracle/main.odin` imports the old game as a library and **constructs its own temporary farm**. It never reads a player file. The reference was captured from the current Windows source with the original local field-layout and collision changes, not just from published source alone. Existing tests are expected to fail if either implementation silently changes. Do not update goldens before investigating the behavioral difference.

To regenerate into a **temporary comparison folder**, not over the reference:

```powershell
$source = (Resolve-Path ..\cozy-farm).Path
$out = Join-Path $env:TEMP ("cozy-compare-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $out | Out-Null
$oracle = Join-Path $out "odin-reference.exe"
odin build ./qa/odinoracle "-collection:cozyref=$source\src" "-out:$oracle"
if ($LASTEXITCODE -ne 0) { throw "Odin compiler failed" }
Push-Location $out
try {
  $utf8 = [Text.UTF8Encoding]::new($false)
  [IO.File]::WriteAllLines((Join-Path $out "day_one_odin.tsv"), [string[]](& $oracle), $utf8)
  foreach ($v in 6,7) {
    $rows = & $oracle "--v$v"
    [IO.File]::WriteAllText((Join-Path $out "synthetic-odin-v$v.json"), ($rows -join [Environment]::NewLine), $utf8)
  }
} finally { Pop-Location }
```

V6 uses untouched default field positions. V7 uses a deliberately relocated wheat plot. Both JSON fixtures come from the original production serializer using a newly created farm with day 2, 37 coins, 3 harvested wheat, 4 fertilizer in the chest, and one half-grown plot.

## Test the actual Windows executable

```powershell
$env:COZY_CLASSIC_QA_EXE = (Resolve-Path .\cozy_farm.exe).Path
go test ./qa -run TestReleaseBinary -count=1 -v
```

This opt-in test uses an empty launch directory, isolated configuration directories, and a separate disposable Go profile. It verifies the executable identity before/after, deterministic self-test, explicit V6/V7 validation, conflict rejection, one-time import and refusal to replace it, and native English/Vietnamese PNG captures. It checks dimensions, sampled colors, pixel differences, and that an existing screenshot cannot be overwritten. Set `COZY_GO_QA_KEEP=1` to keep a new private TEMP folder for manual screenshot review; its path is printed. Do not set these options to any actual player profile.

The model oracle's plot calls exercise rules directly; they are not hand-play, a physical controller test, or a pixel-parity claim for the entire old game. The release captures exercise the actual Ebitengine graphics path. GPU performance, audio and physical input are separate checks.
## Farm–Town market route and economy

`go test ./qa -run 'TestWalkMarketAndHome|TestTradeOdinReference' -count=1 -v` adds a full collision-aware simulated walk: enter the farm from the open north side, sow and harvest six plots via the actual target resolver, travel to town, sell five at the Market, return and sleep at dusk. Timing is accelerated only for growth and waiting for night. No teleport is used; this is not a physical input test.

`qa/tradeoracle/main.odin` generates `qa/testdata/market_odin.tsv` with 28 rows of all 27 item prices from the actual Odin `market_quote` plus 420 purchase outcomes from `trade_seed_count` and `buy_seed` (4 seasons × 5 levels × 7 seed types × 3 stock/funds fixtures). Test the corresponding Go offers on-site and compare success, quantity, resulting bag and coins; refused transactions must leave game state unchanged. To reproduce the reference, compile the `qa/tradeoracle` folder instead of `qa/odinoracle` using the same collection mapping and a fresh TEMP output, run its executable once and compare stdout as TSV. These comparisons cover those market/seed actions; they do not establish every shop or full UI parity.

For the Town UI build, also set `COZY_GO_QA_TOWN=1` before running the executable test above. In addition to the farm renders it captures the actual seed counter (960×600), market (1280×720 window; 1067×600 logical) and Mira (840×600) panels, each in English and Vietnamese, via the production target/interaction and draw paths. These fixtures start near the named counter/person; the no-teleport journey is tested separately. The harness checks the center of the panels for real pixel differences between languages, rejects unknown scenes and incomplete viewport requests, and confirms no default profile appeared during native graphics tests.

## R25 farmhouse storage and partial animal collection

`go test ./qa -run TestR25ActivityOracle -count=1 -v` checks **290 independently generated Odin outcomes**: 260 chest projections/transactions (all 26 items, both directions, five stock/location fixtures), and 30 pen scenarios (every species; exact partial rewards, no room, every reward fits, stale inventory, stale animal and remote access). Pen checkpoints include immediate replay rejection and the bitmask of animals still ready, so unrelated slots cannot accidentally be consumed.

The fixture came from `qa/careoracle/main.odin` compiled against only the tracked `src/` tree of Odin R25 `d496b901e412a529a286a10bf687425c401c4342`, **not** local uncommitted changes. For reproduction in a fresh temporary folder, export `git -C <odin-project> archive -o <temp>/src.zip d496b901e412a529a286a10bf687425c401c4342 -- src`, expand there, compile `qa/careoracle` against `-collection:cozyref=<temp>/src` and compare its stdout with `qa/testdata/activities_odin.tsv`. No real player state or art is needed.

For native R25 panel checks use `COZY_GO_QA_CARE=1` in addition to the EXE and Town options above: it requests bilingual chest (840-pixel logical width), partial pen (1067-pixel) and quest (960-pixel) frames.

Set `COZY_GO_QA_ART=1` to generate three geometric player calibration sheets in a fresh TEMP directory, run the actual EXE with `--assets` pointing only to that synthetic directory and count each distinct color at the player anchor. With the required shirt absent the entire frame must be pixel-identical to procedural fallback. This test neither reads nor captures commercial art; NPC sheets and animation selection have separate package tests.

## R25 daily Courier and paired workshop

`go test ./qa -run TestR25MarketWorkshopOracle -count=1 -v` compares **2,004 synthetic outcomes** from the same pinned R25 Odin source: 28 days × 5 land levels × cash/mixed payout × 6 fixtures = 1,680 Courier transactions. Cases cover empty stock, exact 130-unit market reach vs 0.25 beyond, tight coin pouch, full fertilizer stack, prior claim and second claim. An additional 324 cases cover all 6×6 ordered standard recipe pairs across nine fixtures with stock/capacity/proximity/count/day/ingredient changes. Every paired case compares all item needs, outputs, shortages, overflow and final stock as well as review/press/release/duplicate outcomes. Generate the reference from `qa/workshoporacle` using the same isolated `d496b901` source archive recipe above; compare stdout with `qa/testdata/workshop_odin.tsv`.

With COZY_GO_QA_WORKSHOP=1 (plus EXE/Town/Care/Art as desired), the native harness captures Courier and paired Workshop interfaces and the herd and crop world fixtures in English and Vietnamese. For world-only fixtures it compares the central farm against the ordinary start rather than treating a translated HUD as evidence of a changed scene.

## R22 retained field prep / staged pickup, inventory and search

`go test ./qa -run TestR22PrepPickupOracle -count=1 -v` compares 480 fixtures from the production Odin R22 pickup path at tracked R25 commit d496b901: eight dates including season boundaries and the final playable day × three mixed supplies × twenty conditions. It verifies all 27 offered quantities and both complete inventories, reviews, held/released/cancelled confirmations, wrong origin vs real house, remote/occupied chest, changed stock/position/day/profile/checklist, harmless unrelated changes, repeat refusal and no incidental state writes. Reproduce the reference with `qa/pickuporacle` against the same archived source described above; compare stdout with `qa/testdata/pickup_odin.tsv`.

`go test ./internal/desktop -run TestIndependentKeyboardCalendarWalkAndHousePickup -count=1 -v` follows one uninterrupted logical-keyboard route from normal spawn: open Calendar, select and amend wheat, add berry, keep the two-crop list, close back to the farm, walk to the farmhouse, open the real Chest, review three pickup lines, prove held confirm cannot transfer, release and deliberately confirm once, reopen and prove no duplicate. No direct menu opening, teleports or foreground input. With `COZY_GO_QA_PLANNER=1` the actual Windows EXE harness captures Inventory, Bag Finder, Calendar, Draft, Prep and Pickup at varied viewport widths in both languages.

`go test ./qa -run TestBagBilingualOdin -count=1` compares 279 actual Odin Bag Finder results: full and partial bags plus a full chest with an empty bag, 93 EN/VI names and search expressions each. The reference from `qa/bagoracle` contains every matched item ID, its bag count and exact rank in order; stock in the chest must never appear. A second image gate compares the center of the ordinary Prep table to the armed Pickup screen to catch viewport initialization clearing the review; a translated HUD alone is not success. The native livestock probe creates independent geometric chicken/duck sheets under TEMP and checks for three chicken markers plus one duck actually drawn at separate screen positions; never capture real commercial sheets.

## Rehome, Save Health, preferences and terrain

`go test ./qa -run TestRehomeOdinReference -count=1` compares the R25 production model via `qa/rehomeoracle` against 200 cases: five species, two real roster positions, proximity exactly at the pen and beyond, locked or changed species, status priority for a paid ration/product, stale revision or changed animal, repeated confirmation, and harmless changes. It verifies that a valid rehome affects only the named slot and revision, never coins, items, or a neighboring animal.

Set `COZY_GO_QA_HEALTH=1` to capture synthetic Preferences, high contrast, Save Health, its confirmation, Rehome preview and Terrain scenes. The terrain probe writes synthetic test tiles only in TEMP and counts five distinct calibration colors in the actual world frame, covering grass, path, empty and planted soil, and fences.

## R25 farm chore filter and collision-aware walking routes

`go test ./qa -run TestFarmChoresAndWalkingOdin -count=1 -v` compares 25 production Odin surveys, 4,500 ordered plot/filter/marker combinations and available direction changes; includes inventory blockers, shared fertilizer limits, and Farm vs Town. Six travel fixtures compare reachability, forbidden straight lines and final approach points. Every reachable Go route is then replayed without teleporting via the normal farm actor's movement/collision, including detours behind the farmhouse, shop and fountain. `qa/choreoracle` used the same isolated tracked R25 source as the earlier oracle packages.

Add `COZY_GO_QA_MAP=1` for native bilingual Map, Chores, chore flag, walking line, Town overview (normal and high-contrast), pond/pens and tree scenes; these captures use the procedural game when no explicit synthetic art exists.

To reproduce the cumulative M7 native suite in PowerShell (all files synthetic/fallback; never use a live save root):

```powershell
$env:COZY_CLASSIC_QA_EXE = (Resolve-Path .\cozy_farm.exe).Path
foreach ($feature in 'TOWN','ART','CARE','WORKSHOP','PLANNER','HEALTH','MAP') {
  [Environment]::SetEnvironmentVariable(('COZY_GO_QA_' + $feature), '1', 'Process')
}
$env:COZY_GO_QA_KEEP = '1' # optional: retain main harness screenshots under TEMP
go test ./qa -count=1 -v
```

The release harness writes 66 PNGs with all seven feature flags. In addition, the standalone native tests `TestNativeTownAndItemArt` and `TestM7NativePenWorld` use their own generated fixture directories and the same `COZY_CLASSIC_QA_EXE`: independent source-role markers verify the actual town/pen/HUD draw paths rather than the existence of output files. The main harness distinguishes the temporary white farm flag and gold walking line by counting their expected pixels *outside* the HUD in fixed windows. These are synthetic native graphics and collision simulation tests, not a hands-on hardware input, audio or frame-pacing certification.

## Photo Studio: subject choices versus real Odin output

Run `go test ./qa -run TestR21PhotoSubjectsAgainstOdin -count=1 -v`. The 1,820 anchor rows were generated by compiling `qa/studiooracle` against **tracked R25** (d496b901e412a529a286a10bf687425c401c4342), isolated in TEMP. There are 140 Farm anchors (5 levels, 7 crop/animal populations, 4 subjects) and 1,680 Town anchors (28 days, times 119/120/300/419.75/420, 3 tracked-favor conditions, 4 subjects). Verified: 140 tracked Mira and 140 tracked Theo entries, 36 festival midpoint choices, no simulation writes. Static and actor anchors have a 0.06-world-unit tolerance for the f32/f64 implementations.

The owner's later Odin field layout moves the plots. The test does **not** skip any of those 35 field shots or blindly compare them to the obsolete grid. `qa/studiooracle --plot-points` prints the original program's `plot_pos(i)` for all 36 slots. Build this same harness twice in TEMP, once against R25 archived source, once against the owner's source-only local Odin checkout; join those two tables by slot to make `testdata/studio_farm_local_odin.tsv` (slot, old x/y, current x/y). The Go test proves the membership selected by R25 (all unlocked / planted / ripe) reproduces R25's exact centre, then checks the port's subject against those same plots in the independent current-Odin geometry. All 36 default Go plot positions are checked as well. Source oracle generation and gameplay tests use new in-memory state, never a real save, art directory or OS input device.

Add `COZY_GO_QA_STUDIO=1` to include the Studio/clean/preview-weather, Pantry/Compost and Errands native frames. Hiding Studio UI must remove its two control bands while preserving the identical in-world patch, and the entire clean image aside from the world-space bilingual Farmhouse sign must be identical between locales. The photo-mode dusk and rainfall are a preview at the original Farmhouse, not changes to live farm simulation or real-time weather.
M8 also includes the equal-farmhouse-position, same-dusk Studio clear/rain pair. Native checks compare the tinted scene plus connected bright rain marks across fixed world-space windows, not simply screenshots of different locations. Pantry, both Compost panels, both Errands modes, active Neighbor Favor and Stories use genuine UI controls and independent EN/VI comparisons. With all seven previous feature switches and STUDIO, the main native harness retains 88 images; additional swatch/FPS/input caveats above remain in effect.

`TestR25CompostAgainstOdin` loads 540 results produced by actual `compost_quote`, `compost_make`, `compost_prepared_status` and `compost_prepared_make` calls from the same tracked Odin source using `qa/compostoracle`: seven market dates, both blends, invalid and 99/100-limit quantities, shortages, fertilizer room, all six prepared foods, and workshop interaction radius either side of the boundary. Checks market terms, batch limits, the exact successful inventory change and every unrelated world field. A price estimate is never a sale.
## Ordinary weather, market outlook and cumulative land planning (M9)

`go test ./qa -run 'TestR25MarketOutlookAndDeedPlan|TestR25MaxLandGenuineNextGoals' -count=1 -v` compares read-only reports with outputs from the original tracked Odin R25, using `qa/outlookoracle` (normal and `--terminal-goals`). There are 1,440 Market Outlook cases across eight dates, all three lot sizes, invalid/unsellable stock, season boundaries and the last playable day. All seven actual unit prices and peak flags, earliest ties, current and best gross value, and the greatest payout the existing coin pouch can *actually* take are compared. A lower unit price produces a strictly greater achievable payout in 116 fixtures; a stocked full pouch pays nothing in 291. No sale takes place.

The 180 land plans check valid/already owned/next status, cumulative step costs and coin gap, all 27 items' direct and recursively resolved needs, chest vs bag, stock held for a due order, plot and animal capacity, real wheat growth time, and the terminal recommendation. Another 37 authored situations reproduce **all 24** distinct actionable final-level goals, including a partially progressed animal with no paid ration versus legitimate paid residue, full/shared pens, exact fertilizer space, and cake sale with exactly enough coin room. The complete state is compared around every forecast.

Set `COZY_GO_QA_WORLD=1` with `COZY_CLASSIC_QA_EXE` to exercise the new native panel/world scenarios plus `TestM9OrdinaryWeather`. The latter captures clear, cloudy, rain, winter-clear, snow, dawn, dusk and night at one Farmhouse viewpoint, plus the same Town fountain at noon/night. Check the optional scene/fixture output using only generated progress and artwork. The two seasons have separate clear-day baselines: comparing winter snow directly with spring grass would not isolate the flakes. The player color calibration now takes a third generated midday baseline; morning grading remains enabled in ordinary gameplay. This is engine/pixel evidence rather than physical-controller, audio or frame-pacing qualification.
Verified focused Windows example (M9 candidate SHA `cad1aa2631801dd9dbd3efe427dfd29409ab2e899a23aec2e73d2b30a1525890`, 960×600, normal contrast, no local art): in the unobscured playfield the 7 expected rain streaks and 8 expected winter flakes were present at 7/7 and 8/8 of the at-rest pixel positions derived from R25. Clear-sky reference of the same season, viewpoint and clock: >55 summed-channel highlight over the adjacent-control median at all intended positions, 0 control outliers. This distinguishes real particles from globally tinted grass or translated signs. `qa/weatheroracle` produces those 15 positions using the actual original 18-particle seed table; the native gate repeats the check both in English and Vietnamese. This was not a high-contrast weather or GPU performance test.

## Market Spare, Courier Deed and Buyback (M10)

`go test ./qa -run TestR25MarketVariantsAgainstOdin -count=1 -v` replays 1,181 old-engine outputs generated by `qa/variantoracle`: reserve-only previews, sale activation with the real original dispatch, actual delivery/deed purchases, and real one-time buybacks following a recorded sale. 864 surplus fixtures distinguish reserved from sellable bag stock, including claimed vs open delivery and nearly full purses. 245 deed fixtures include exactly enough coins and materials, overlapping materials, the physical counter's boundary, claimed/unavailable deliveries, missing stock in the bag despite a full chest, and max deed. 72 buyback fixtures prove that reviewing cannot spend money; exact restore requires the entire reversible lot, the right day, room in bag and purse, and cannot be repeated. The rest of the farm state is unchanged in every check.
M10 precision control: `TestR25FocusCommandsAndTown` checks all 256 physical-edge combinations as *logical* inputs (keyboard plus simulated pad; no physical-device claim). Another 720 source-generated Town observations cover the gate, all five counters, Mira/Theo throughout ordinary and festival days, and the festival board at/beyond reach. The original candidate order and positions must match; after stepping out of range an old target cannot be selected even if a different location is now reachable. Returning to the same in-range area restores the *same* chosen identity. 138 sample locations have no target; 24 overlap more than one. No crops, favors, trades or save data are modified by selection. The Farm field itself uses the owner's newer free-layout 16px grid, not the obsolete R25 static plot geometry; the source-Town comparison does not silently equate those layouts.
For Windows release acceptance, set `COZY_CLASSIC_QA_EXE` to the absolute path of the exact candidate and `COZY_GO_QA_ACTIONS=1`; run `go test -p 1 ./qa -run TestReleaseBinary -count=1 -v`. This adds 17 named scenes in both languages: Focus first/next/stale, four Vietnamese Guide pages, Farm/Town Controls, spare Market/buyback/Courier deed, three transplant states, and Go Profile/picker. The Guide itself stays Vietnamese under either shell language. The source and moved transplant use the same world pose/lens and check the old and adjacent cells separately while a distant patch remains unchanged. Use the previous release flags plus `COZY_GO_QA_WORLD=1` and `COZY_GO_QA_ACTIONS=1` with the unfiltered QA package for the cumulative 165 stored generated-image matrix, plus separate authored-swatch checks. Screens and profile examples here are disposable fixtures, not user progress. Use `COZY_GO_QA_KEEP=1` only to retain the synthetic evidence.

## Authored terrain and optional Courier parcels (M11)

Set `COZY_GO_QA_GROUND=1`, `COZY_CLASSIC_QA_EXE=<absolute candidate EXE>`, and optionally `COZY_GO_QA_KEEP=1`; run `go test -p 1 ./qa -count=1 -v`. The new main scenes are cultivated-field, town-lanes, pen-yard, courier-breakfast and courier-specialty, each presented in EN and VI. `TestM11NativeSeasonalGround` uses only original geometric swatches generated inside its own temporary folder: four season cases at the same midday house position; six physically located source-neighbor signatures (N/S/W/E shoulders and two inward T-junction corners); an undisturbed dirt core; three meadow variants; a normal absent-art control and two high-contrast controls. High contrast with these optional swatches must be byte-for-byte identical at the pixel level to high contrast without them, and perceptibly different from ordinary no-art mode. Cumulative switches retain 182 images (165 previous, ten bilingual, seven seasonal/control), plus other independent pen/Town probes. Exact native surface material identity is not proof that an artist's real installed assets look attractive; visual approval requires inspecting the composed actual game at the same position. No physical device, audio or frame pacing is implied.

`TestR25ActualParcelsAndSharedCourierClaim` compares 1,558 disposable output rows generated by `qa/parceloracle` against tracked Odin R25: 1,430 parcel tier/price/stock/venue/wallet/dates; 112 paired handoffs among ordinary cash, mixed, Breakfast and Specialty on seven real playable dates; and 16 impossible post-terminal reference cases. The 132 successful baskets and 1,298 rejections assert complete bag/wallet receipts, no chest or unrelated world writes, no replay, clear payout rounding and the 130-unit market boundary. 84 cross-kind attempts after a success were rejected, 42 involving mixed crop rewards. Both games reject post-terminal premium baskets; the raw R25 ordinary crop dispatcher could pay on injected day 1,000,001, while Go intentionally refuses every impossible-day transaction. The test verifies this guard rather than reproducing the old discrepancy.

River follow-through views use disposable or in-memory data: `--river-debug --scene order-journey` replays planting, an optional order, next-dawn shipment, F5, reopen, and rejecting a stale window. `recovery-journey` legally spends starter resources, then replants via daily fodder and egg sales; `seed-recovery-hint` shows the guide at the seed shop. `legacy-recovery-journey` verifies a pre-pen farm can craft a stall and trade materials for its first replacement seed. Add `--capture <new PNG path under TEMP>` for a real frame.
