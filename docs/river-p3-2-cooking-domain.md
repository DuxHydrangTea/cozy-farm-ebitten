# P3.2 — cooking catalog candidates (domain only)

Based on B0 (`51bf46e`). This draft deliberately does not add any FarmItem ID, asset registration, save field, kitchen interaction, output creation or gameplay. Dish keys are symbolic recipe identifiers only, not inventory IDs. Do not expose these as playable recipes or use them in NPC offers until Dot-On confirms output art, IDs, price and station, and prerequisite P1/P3.1 is merged. Fish dish is deferred completely until P3.1 catch IDs and art are established.

| Stable candidate ID | Inputs per batch | Symbolic output | Game minutes | Unlock context | Proposed unit price |
|---|---|---|---:|---|---:|
| omelette | 2 eggs | trứng chiên ×1 | 20 | MetChef | 13 |
| bread | 2 flour | bánh mì ×1 | 30 | FlourRecipeKnown | 20 |
| salad | choose two vegetable slots, same/different allowed | salad ×1 | 20 | MetChef | 18 |
| fruit_tart | 1 flour + 1 egg + 1 fruit | bánh trái cây ×1 | 45 | MetChef + restaurant milestone | 32 |

Vegetables: tomato, carrot, white carrot, cabbage, cucumber, red/yellow/green pepper, beetroot. Fruit: apple, cherry, peach, pear, strawberry, purple/red berry, grape and watermelon. Fixed proposed prices reflect maximum permitted raw value rounded to approximately 125%, and all allowed combinations remain above raw value and below 2× raw value. No outputs can be purchased/sold/consumed by this draft, preventing a recipe economy loop. Product sell prices and progression triggers need coordinator balance approval before allocating new IDs.

`CookingCandidates()` and `CookingCandidateByID()` produce fresh data slices in stable order. `PlanCookingCandidate(state,id,choices,batch,unlocks)` takes exactly one valid existing item per input slot (fixed or variable), batches 1–10, and explicit unlock context. It aggregates duplicate input selections through the B0 canonical amount helper, previews quantities owned/needed, duration, raw and proposed product value, `CanSupply` from the bag only (no shipping/stall/job escrow). `CanSupply` is **not** a commit authorization or output capacity promise. Preview never consumes, grants, saves, creates a B0 ticket or emits an event. Future integration will map verified output item and icon to `RecipeDefinition`, then use the established timed queue with B0 transactions, full capacity/claim checking, exact station reach and durable unlocks. No new queue/save/UI in this PR.

Tests exercise invalid/gap/seed choices, duplicate aggregation, missing one ingredient, unlock gates, 1/5/10 boundaries, stock vs shipping, no mutation or event, all allowed combinations and bounded premium. No art/scene capture at this stage; after assets and kitchen are verified, test full bag, job wait/collect/reload, NPC restaurant orders, keyboard/mouse/controller and native screenshots. Review references: pinned gamedev-agent Ebitengine architecture-and-testing and gameplay-systems (47ad654…), deterministic data isolated from presentation, no synthesized art.
