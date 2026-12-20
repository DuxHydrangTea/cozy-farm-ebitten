# Migration status and reference baseline

This project ports behavior, not a mechanical translation of every Odin file. No Odin program, DLL or embedded old executable is required to run the Go game.

**Reference for this migration:** Windows working checkout under sibling `cozy-farm`; local Git HEAD `3e9e73ad045684020a298297af2013cc4f096902`. GitHub `origin/main` verified as `d496b901e412a529a286a10bf687425c401c4342` (round 25). The active local source also includes owner changes not represented in that commit; the migration follows the working terrain, current camera/field grid and V7 moved-plot save schema where applicable. The check used read-only source and generated data, not the real save, backup, or proprietary art. There were 207 dirty/untracked status entries at the start; the original checkout was not edited.

| System | First playable slice | Still not a full port |
| --- | --- | --- |
| Farm / clock | Day 1, six wheat seeds; daylight, weather, growth, fertilizer, harvesting, slot limits, pen timing, sleep and terminal day. | Full Almanac, advanced management and planner panels. |
| World | Farm/Town geometry, active and moved plot cells, gates, collision, camera, overview. | Optional local player and NPC sheets are connected; full scenery, creature art, sound and parity across assets remain incomplete. |
| Desktop | Native Ebitengine Windows window, optional local actor art plus procedural fallback, HUD, keyboard, mouse, controller mapping, help/pause/sleep; bilingual shell. | Exact pixel parity and full localization of every domain message. |
| Persistence | V1–V7 Odin read/import; Go-only store, explicit saves, create-only import, previous Go save backup. Active, completed and expired neighbor orders survive load/save, as does market supply. | No writes to Odin saves. No automatic search for old progress or settings. |
| Town / economy | Farm → town and back; Seeds, Animals, Land, Market, Recipes and the farm Workshop have actionable offers, plus scheduled NPC approaches and dialogue. | Some specialty offers, journal and other Town panels remain pending. Mira/Theo have two actionable, persisted quest slots each. |
| Other screens | No promise of one-to-one equivalence. | Practice, preferences/rebinding, festival, Photo Studio, advanced order planning, route planning and late-game features need port and individual acceptance proofs. |

**Evidence.** `qa/testdata/day_one_odin.tsv` is output from an actual compiled Odin reference, with source repro in `qa/odinoracle`. Go acceptance compares the same checkpoints. Unit tests for timing, resource changes, targeting, and save codecs do not establish pixel equality, device/DPI certification, or a complete-game port. The runnable build remains side-by-side; do not switch or replace the original unless the owner requests it.

**Structure:** `cmd/cozyfarm` launch and safe flags; `internal/farm` pure deterministic progression; `internal/world` geometry; `internal/save` compatibility + segregated storage; `internal/desktop` Ebitengine adapter, input and rendering; `qa` cross-engine acceptance fixtures. New features should add source-matched tests, observable UI/CLI paths, and a native smoke before being marked ported.

**Second milestone.** See [porting checklist](PORTING.md). The source reference additionally covers 756 date/item market prices and 420 seed-purchase outcomes. Scripted game-state walking exercises sowing six plots, a five-wheat sale in Town and returning to bed. Save files remain segregated and the live owner save was never used.

**Third milestone.** At the farmhouse Chest, transfer bag/stock with exact limits. At a pen, see partial fit and collect only the animals whose full reward fits. Visit Mira/Theo to accept and deliver orders; live records and payout survive a private Go save/reload. Local actor art is opt-in by provision of licensed files next to the executable; no commercial image is part of the source. Cross-engine coverage adds 560 generated neighbor offer rows and 290 Chest/pen comparisons. See [full panel ledger](PARITY.md) and [third-party notices](../third_party_licenses/README.md).

**Fourth milestone.** From the Workshop open paired production; from the Market open the daily Courier. Quantities, shared inputs and output capacity are checked before publishing any change. Chest deposits that would make an available due order impossible require review. The farm renderer now draws a herd with hungry/ready and shelter behavior, four mapped local crop species and the farmhouse, workshop and chest when licensed art exists. The graphical regression cases use synthetic data only; no private asset bytes are included. The independent Odin oracle covers 1,680 Courier cases and 324 paired-recipe cases.
