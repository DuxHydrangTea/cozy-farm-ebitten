# Coverage ledger

The table follows the Odin runtime's main panel enum and groups only panels with the same status. It describes the **checked-out Go milestone**, not an estimate of the percentage of source lines translated. Additional windows and modal behavior can be nested inside a panel.

| Original panel(s) | Go behavior | Important remaining differences |
| --- | --- | --- |
| None (world) | Playable farm/town movement, rolling day, gates, plots, pens, growth, rain/road speeds, camera and target resolution | Four source-mapped crop species and three structures use local art when present; other crops use procedural fallback. Visible herd has state cues. Full environment, effects, audio and settings parity not certified. |
| Seeds, Animals, Tools, Market, Recipes | Visit each counter in Town. Select, inspect and complete a source-based offer subject to stock, funds, capacity and on-site confirmation. | Advanced market outlook, buyback/receipt history, special policy and route-planner interactions are not all present. |
| Processor | On-site farm Workshop, single-recipe and supported alternative production. | Paired Workshop is playable from its counter: two different recipes, 1–5 each, shared needs and output caps. Advanced pantry/accessibility shortcuts are tracked separately. |
| NPC | Mira/Theo schedules, two actionable neighbor slots each, reward, inclusive expiry, renewal and private save/reload. | Full neighbor stories/favors and all Daybook/UI context not yet equivalent. |
| Sleep_Check, Pause | Pause and confirm, separate sleep at reachable bed after dusk. | Compare exact preferences/recovery/panel return and persistence shortcuts individually. |
| Chest, Animal_Care | On-site transfer with exact stock/room, action review, filtering; pen partial-fit and single-use collection across five species. | Full mixed-stack transfer, rehome, batch care and shortcut behavior require feature-by-feature verification. |
| Inventory, Bag_Search | Hotbar and item quantities serve core loop. | Inventory and Bag Finder now support two pages, EN/VI category/stock/ranking filters and explicit equip/slot assignment. Exact controller device and UI accessibility parity remain under review. |
| Map, Calendar, Farm_Chores, Land_Plan, Field_Draft, Field_Prep, Town_Errand | Basic world overview and collision-aware travel. | Calendar, sowing Draft and kept Prep list are playable with on-site R22 pickup. The overview is not a routable Map and does not replace Land Plan, Farm Chores or Town Errand. |
| Ledger, Ledger_Summary, Orders, Market_Outlook | Basic turnover and normal exchanges. | Daily Courier at the Market is playable with two payout choices. Journal history, forecasts, buyback and comprehensive order planning still need dedicated UI and parity checks. |
| Save_Health, Options, Controls, Farm_Profile | Protected standalone Go storage and import, CLI diagnostics, basic keyboard/controller support. | No full settings, binding/profile management or recovery screens yet. |
| Compost, Pantry | Some inputs and outputs already exist in the farm/trade model. | Model data alone does not mean their panels or input paths are playable. |
| Guide_VI, Practice, Festival, Town_Bench, Town_Corners | Bilingual help and festival-aware positioning; no claim these older panels are ported. | Audit in-game guide, practice scenarios, festival interactions, bench and lore individually. |
| Photo Studio and nested screens outside enum | Not certified. | Camera framing, filters, snapshots and Photo receipt need a distinct port and tests. |

**Regression evidence:** [QA instructions](../qa/README.md), [migration baseline](MIGRATION.md). Keep current status separate from plans and future acceptance.