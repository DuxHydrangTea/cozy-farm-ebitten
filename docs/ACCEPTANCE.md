# Migration acceptance: what would count as parity?

**Reference:** Odin Git commit `d496b901e412a529a286a10bf687425c401c4342` (round 25). The source tree contains 450 entries; its actual `src/cozy_farm/data.odin` Panel enum has 36 named states. Coverage below is pinned to released Go M4 (`ff23ff3`), not the current working directory. **Partial never means complete.** Missing means no corresponding player-facing Go feature at M4, not that every underlying formula is missing. A working sandbox build is not permission to retire Odin.

| Original state | M4 | Working implementation | Remaining acceptance contract (representative behaviors) |
|---|---|---|---|
| None | Partial | Farm↔Town walk, collision, crops/animals, dusk, local art subsets | seed/grow/fertilize/harvest seven crops; all animal states; gate priority; object layering; visual/audio/accessibility, time/pouch/last-day boundaries |
| Seeds | Partial | Buy seeds and basic barter at a live counter | seasonal/level availability, community recovery seeds, buyback/vendor specials, seeded reference prices, blockers and counter prep |
| Animals | Partial | Purchase unlocked animals; check stock/capacity | all species and roster limits, feed and unlock advice, alternative flows and late-game recovery |
| Tools | Partial | Buy deeds via Land Office | exact land levels/caps/cost and speed improvements, preview without purchase, progression prompts |
| Market | Partial | On-site sales, daily supply, standard Courier | remaining buyback/surplus alternatives, sales receipts, exact co-fit and Town prep |
| Recipes | Partial | Actionable counter and source-backed offers | all recipes/unlocks, optional alternatives, truthful advice, exact quantity/resource blockers |
| Processor | Partial | Workshop singles and independently sized two-recipe batches | R24 reviews/releases, capacity and actual market follow-through, panel/input coverage across all variations |
| Inventory | Missing | Hotbar exists, not a full Satchel | tabs/pages, correct inventory and returned focus, eligible temporary equip vs explicit custom slot, controller and pointer |
| Map | Missing | Camera overview is not original Map | pins and temporary markers, Farm/Town maps, walkable route, festival/chore/errand links and route session |
| NPC | Partial | Mira/Theo schedules and two persisted quest slots each | R20 favors/stories; exact story order, deadline/capacity blocking, calendar interaction, dialogue variants |
| Ledger | Missing | Farm resources exist but not the journal | log real events only, category filtering, navigation, date grouping, receipts and restart semantics |
| Sleep_Check | Partial | Confirmed on-site sleep after dusk, terminal day, save callback | all blocker/advisory rows, Courier/orders/festival and final-day forecast; independent save behavior |
| Pause | Partial | Pause, continue, and basic confirmation routes | explicit safe quit/save+quit, exact focus loss and regain, controller reconnect, nested-panel return |
| Calendar | Missing | Day/season displayed in HUD | weather and seasonal windows, dated forecast spanning dusk/terminal day, accessible navigation |
| Save_Health | Missing | Protected Go profile plus read-only Odin import and backup | F6/F8 original compare/confirmation/failure behavior, deliberate Go-only recovery destination, stale/newer protection |
| Options | Missing | Language & overview can be changed for session | source five preference flags, large/contrast/diagnostics, explicit save/undo, independent config, protected and missing cases |
| Compost | Missing | Fertilizer is a real item | browsing never crafts, exact ingredients/fits, explicit Make, palette and reminders, last day |
| Pantry | Missing | Workshop makes supported products | full recipe planner/co-fit, shared chest/stock/cash/feed/animal/terminal-day constraints, guide handoffs |
| Farm_Profile | Missing | One independent Go profile, isolated data root | distinct named profile picker/create/empty/restart, protected paths, fresh vs continue, runtime identity |
| Guide_VI | Missing | Bilingual HUD/help only | first-day guide based on real stock/chest/season/area, large type, page return, controller shortcuts |
| Festival | Partial | NPC positions change during seventh-day festival | plaza bulletin, schedule, navigation, stalls/lore/read-only planning, preserve save semantics |
| Orders | Partial | Daily standard Courier two payouts, several co-fit gates | order board/change-source review; journal/bedtime/market/neighbor transfers, fulfillment receipts |
| Chest | Partial | On-site exact stock transfer, category filter, risky order review | R22 kept prep list pickup/undo, mixed deliveries, truthful shortcut, bulk/default focus |
| Animal_Care | Partial | Feed and partial-fit product+fertilizer collection in roster order | R21 eligible rehome vs ready/fed blockers, stable chosen animal and freshest review, multiple care views |
| Practice | Missing | Disposable Demo is not training | start/continue/free play, restart confirmation and progress independence; full R23 neighborhood delivery lesson |
| Controls | Partial | Basic F1 legend and standard input support | source contextual map across farm/town/save/navigation, reassignment, gamepad chords, focus and UI hit regions |
| Market_Outlook | Missing | Base market quotes are tested | future dates and purse limits, fair valuation vs saleable quantity, forecast controls without sale |
| Bag_Search | Missing | Not in M4 | R20 bilingual aliases, token+min/max ordering/ranges, empty/reset selection, no implicit action |
| Ledger_Summary | Missing | No journal summary | today/yesterday/older and actual totals, event links/filter/return, forget false events |
| Land_Plan | Missing | Deeds can be bought, no multi-level plan | read-only level targets/prices/field/clock gains, multi-level budget, return to counter |
| Field_Draft | Missing | Field mechanics exist, not the planning panel | season-aware sowing, crop and fertilizer allocations, time/capacity/stock, no spontaneous sow/buy |
| Town_Errand | Missing | Travel physical, not preplanned errands | up to five counters, collision-aware path/clock/cost, mark done/undo and return through gate |
| Field_Prep | Missing | No kept list in M4 | absolute prepared dates, due/past, seasonal shortage, R22 on-site 3-line atomic chest pickup with second fresh input |
| Farm_Chores | Missing | No chores board | R23 reachable plot/pen marker, follow and clear, nearest collectible, distinct from persistent map pin |
| Town_Bench | Missing | No bench panel | real interaction radius, duration, leaving restores input, location and bilingual entries |
| Town_Corners | Missing | Town locations exist, no lore panel | on-site corners, return/festival context, access/close and no unintended state changes |

## Beyond the Panel enum

- **Startup and platform:** Demo/Play/Continue/named farm selection and damaged save prompts; title and window lifecycle, DPI scaling, fullscreen/borderless, pause/unfocused pacing, shutdown, close/cancel and restart. Demonstrate on a clean install and an existing disposable profile. Source-only publication does not distribute local assets or the Windows executable.
- **World geometry/rendering:** validate terrain layers, fenced plots, moved/open slots, gates, water/road collision, all item/prop/actor animations, selection/hover/HUD and accessibility cues. Record native captures on representative EN/VI sizes and compare controlled crop/sprite landmarks, not screenshots from unlicensed copies. Verify renderer fallback without art; no raw premium art or derivative real-art evidence published. Reference source mapping does not justify guessing an unlabeled tool-use animation.
- **Field, livestock, workshop and economy cross-feature flows:** play through sow/grow/harvest/sell and return, every farm level/season/cap; maintain/feed/collect/rehome, deliver two neighbor requests and a Courier from shared stock, craft two products then sell, prep at a live counter without executing a purchase. Pure formulas alone cannot close the panel.
- **Profile & save:** actual read-only V1–V7 imports work; target native storage stays separate on purpose. Exercise independent named profiles, concurrent sessions, manual save/quit, backups, failed writes, failures on reload/recovery and future/corrupt/unknown formats with synthetic progress only. Make deliberate differences explicit rather than claiming wire-format compatibility with writing Odin saves.
- **Input:** individually verify keyboard, mouse click/press/release and held keys, controller seat/combos/disconnect and nested mode return, resizes/focus changes and high-DPI. Scripted or virtual input must not be labeled physical playtesting.
- **Photo Studio, sound and private assets:** confirm real player-visible entry, framing/subjects/filter/sky, no overwrites, filename feedback and licensed content treatment; establish supported local audio and reduced-motion preferences. No screenshot of proprietary art is published by this repo.
- **Language & onboarding:** EN/VI glyph coverage and numeric controls, broad screen lengths, readable UI scaling and dynamic device hints, meaningful first-day directions with actual state. Test distinct mouse/keyboard/pad flows on supported viewports.
- **Performance, QA & packaging:** tests/build/vet + independent reference oracles on every release, native UX and interaction tests, paced frame reports/resolution/DPI probes when obtainable; don't infer a 60fps guarantee or physical-controller certification from logic tests. Sideloaded Windows EXE is rebuilt from the exact source commit; source-only remote push with no live saves, private images, artifacts or settings.

## Preserved source inventory, not a test-pass count

- [Original named route suites and diagnostic/scene identifiers](ODIN_QA_INDEX.md): generated read-only from the exact pinned source. An identifier in that inventory is a **candidate to map**, not a claim that a corresponding Go check exists or that the name must remain an identical CLI command.
- Historical R20–25 docs define specific deltas: R20 bilingual Bag Finder, Town prep and neighbor favors; R21 rehome, first-day guide, Photo subjects; R22 kept-list pickup; R23 reachable chores/practice delivery; R24 independent workshop quantities; R25 partial animal collection. Track player-facing results plus guard failures and end-to-end routes, not just the pure models.
- Owner-local delta is a separate overlay: working state included V7 moved plot cells, 16-pixel world/plot geometry, and additional terrain, prop and scene work. Go already imports V7 and follows active grid, optional local player/NPC plus selected crop/structures; other edited or untracked files are **not automatically accepted** as parity. Do not inspect actual saves or package private photos/PNG to check a box.
- Acceptance to close each row: concrete original reference, named Go tests, production entry/control path, successful and blocked actions and resulting state, fresh native UI proof where relevant, and explicit exceptions. Update this ledger with the release commit when a material part moves; unknown is never complete.

**Execution order:** finish verified ports of existing behavior first. Only after feature-by-feature parity is demonstrated, start independent rounds of 30 proposed enhancements. If time expires first, deliver the last green EXE and outstanding rows rather than treating an incomplete port as ready.

## M5 update over the M4 baseline

Inventory, Bag_Search, Calendar, Field_Draft and Field_Prep above move from Missing to **Partial with an ordinary in-game route**. Chest now includes R22 reviewed multi-line pickup; animal rendering adds five source-mapped species; Go progress refuses stale writes. Quantified native and source-based evidence lives in [QA](../qa/README.md). No other Missing row is promoted by this update.

## M6 update over the M4 baseline

Options and Save_Health move from Missing to **Partial with reachable controls and actual disk guards**. Animal_Care gains reviewed R21 rehoming for one eligible named slot, with ready/fed/changed protection. Four seasons of grass, path, bare/planted soil and N/E/S/W rail atlas now render from optional local tiles at original 16px coordinates. Normal-scene synthetic draw checks cover five visible roles; private checks never export the actual commercial tile images. Accessibility still needs complete game-wide verification. Optional unsupported cosmetic clutter may be left out only if it does not affect navigation, item IDs, recipes, economy, quests, collision, visual input cues, progression or original-save compatibility. No functional object is removed as a substitute for its artwork.

## M7 update over the M4 baseline

Map and Farm_Chores now have active native routes: guide pins, walkable routes to a gate/counter, temporary exact-target chore marks, filters and explicit Visit. Marking never moves the player or performs work for them. Independent original-Odin comparisons cover chore resource co-fit, target direction/selection and source route end-points. Town Errand, narrative progress and full map/pin equivalence are not claimed here. See [routes](navigation.md), [verified visual replacement coverage](LOCAL_ART.md) and [QA](../qa/README.md).


## M8 update over the M4 baseline

Compost, Pantry and Town_Errand move from Missing to **Partial with ordinary interactive entry**. Near the actual Workshop, the player can commit either two crop blends or six prepared-dish scraps against exact ingredients and fertilizer headroom. Pantry is a *read-only* recipe forecast: shared plot/fertilizer/feed/order and inventory constraints are reflected, but Pantry itself does not withdraw goods from the Chest. Town Errand compares up to five counter stops and a return leg, uses ordinary walking and manual done/undo, and never purchases or teleports for the player. See [Town Errand](town_errands.md).

Photo Studio is a cross-cutting mode, not a 37th Panel value. A deliberate Play-only photo captures the composed world before interface controls into a new local file. Sandbox previews never save. Studio has an actual physical presentation-size test, not a physical HiDPI or gamepad certification. R21's actual 1,820 subject cases were compared; the original tracked layout and the more recent owner-local field coordinates are documented separately in the independent oracle. Current Go world F2 outside Studio remains the language toggle. Generated screenshots are private and not part of Git.

The fixed owner-requested visual review catalog includes a **same-camera, same-clock, same-dusk-light** clear/rain pair at the farmhouse, the Workshop Pantry and Compost panels, and a Town itinerary at the fountain. These are composed native game frames using adjacent optional local artwork and synthetic state; no actual saved farm, arbitrary atlas export, public output or automatic sending.

### M8 source and R20 clarification

M8 `093cc5c` also connects an active accepted Mira/Theo favor with its moving person, their Stories and a Studio subject. A changed, expired or delivered request invalidates tracking. Tracking cannot accept or deliver. The screenshot oracle checks the true top-banner and mark above the Town NPC, not an unrelated center panel.

## M9 update over the M4 baseline

Ledger, Ledger_Summary, Practice, Market_Outlook, Land_Plan, Town_Bench and Town_Corners now have ordinary player entry points. The Daybook records observed actions only and holds the latest 36 events in the current session. Practice uses real farm/shop/quest actions in a disposable simulated farm and does not write to Play. The Town stroll guides but never moves the player; the festival bulletin and reachable bench use the actual day/clock. Calendar weather and daylight now appear during ordinary play.

Outlook compares up to seven real unit prices and the best achievable payout with the existing bag and purse. Land plans all four deeds with shared recipe inputs, separates Chest and bag stock, and gives a real Wool Cake next step at full level. Neither screen executes a transaction. 1,440 original Market examples, 180 Land plans and 37 examples covering every terminal optional goal were compared against the source.

**Counting:** 34 of the 36 original named states now have at least a partial player-facing counterpart. Farm_Profile and Guide_VI are still missing at this snapshot. This is not a percentage of full-game equivalence; remaining behaviors in the source matrix, hardware, accessibility, performance and owner-local overlays must be checked separately.


## M10: named categories, not feature-complete

Farm_Profile and Guide_VI now have actual player-facing entry points. F10 is read-only in Demo; the named-farm switch uses create-only ID reservation, current-state/disk checks and isolated progress in Play. The real guide includes its original three chapters, separate controls, and large print. All **36 of 36 named categories now have at least a partial player-facing equivalent**; this is not a completeness percentage. The full behavior, resource and platform matrix remains open. Focus, buyback, reserve-aware trading, sponsored deeds and an explicit two-tile crop transplant also deepen previously partial rows. See [M10 evidence and boundaries](M10_PARITY.md).

Next acceptance order: visible correctly composed ground/roads/field instead of flat texture fills; source-defined Breakfast/Specialty parcels, accurate dusk/terminal review; reviewed ingredient pickup from Pantry; verify remaining normal gameplay and persistence/mode differences. No completed-equivalence or physical-input certification is implied.

## M11: ordinary landscapes and Market parcels

Compared the first Demo frame, Farmhouse road, field, pens and Town plaza against the previous executable with the same local art, clock, camera and layout. After two visual passes, normal play renders seasonal turf and blades, authored grass/dirt shoulders and corners, connected cultivated soil, and a joined stone fountain forecourt. These are intentional visual improvements; none changes a save, route, collision boundary or planting target. Procedural and high-contrast modes remain available. See [landscape review and limitations](LANDSCAPE_REVIEW.md).

At Harvest Market, open Courier and choose the crop order, Breakfast (level 2), or Specialty (level 4, alternating by day). Each uses the same saved daily claim. Only the crop can take a mixed fertilizer payment. The Daybook records actual parcel items and payout. The comparison against Odin has 1,558 contexts; an impossible injected day after the last playable day is intentionally refused in Go rather than replicating the legacy crop-sale inconsistency.

The next parity checks are the dusk/terminal review, Pantry ingredient pickup, remaining normal actions and input/platform differences. Neither a count of CI checks nor a count of panels establishes full parity.