# P1.1 — Timed farm processing (Riverside)

## Play
Buy/place an existing Mill or Windmill (no new world object/atlas). Interact near its door, open **Chế biến → Máy chế biến**. Pick a recipe and cycle the eligible fruit, choose ×1/5/10, read ingredient stock, output, exact start/finish day and time (including queue wait), and intended sale value. **Nạp mẻ → Xác nhận nạp** consumes the input once. Close the panel to let game time advance. Two jobs per machine, processed sequentially. On a ready job, **Nhận → Xác nhận** transfers all goods once; if the produce bag is full the full output stays safely at the machine. A busy or uncollected machine cannot be moved/reclaimed. Empty machines may move or use the existing return-building workflow provided legacy payload is also empty. The three instant workshop recipes and old generic material batch remain unchanged.

| Item ID | Recipe | Input/output | Game minutes per batch | Sell price |
|---|---|---|---:|---:|
| 72 BerryJamItem | preserve_berry:<crop> | 2 purple or 2 red berry → 1 berry jam | 60 | 20 |
| 73 FruitJuiceItem | juice_orchard:<crop> | 2 same orchard fruit (apple/cherry/peach/pear) → 1 juice | 45 | 30 |

Both products price at 125% of their respective 8xu or 12xu raw ingredients. Strawberry has a different raw price and isn't offered in this first fixed-price recipe. Butter and grain snack stay disabled because their art isn't verified. No new assets were shipped.

## Asset verification
Dot-On inspected local Windows PNG `Icons/No Outline/Food_Icons_NO_Outline.png` (128×192, 16×16 cells), explicitly approved reuse of generic orange jar `(112,128,16,16)` as labeled berry jam and orange liquid bottle `(112,112,16,16)` as fruit juice. The canonical atlas is already loaded as `hotbarFood`. Existing `mill`/`windmill` art and collision registry remain unchanged. Missing optional product icon renders text-only, not a fabricated image. Native Windows capture with those local assets is required before LGTM; cloud lacks licensed PNGs and CLI capture fails closed at missing town hen asset, so no art screenshot is claimed.

## Save and transaction
Object gets optional `processing` queue, with globally unique `station:<n>` identity allocated only at first successful start and optional `nextProcessingStationId` counter on State. Jobs hold stable recipe/ID, snapshot ingredients/outputs, start/ready absolute minutes, batch count. Save validates supported station and recipe/item identities, unique counters and ordered queue without recomputing historical amounts or durations. Legacy saves omit these fields and remain unchanged. B0 ticket commits input escrow or output collection together with queue mutation in same synchronous state update. Quotes are transient, range rechecked on confirm; changing selection, losing focus, navigating, cancel or stale inventory does not spend. Job readiness derived from existing game clock; no wall-time credit or simulated reward on load.

## QA and reviewer capture
Run `cozy_farm.exe --river-debug --scene timed-workshop-idle|preview|running|ready|full|collected|juice-ready|queue-preview|queue-running|queue-second --capture <new PNG under TEMP>` (replace `|` with one suffix). Ten synthetic scenes exercise actual game UI and B0 commits without real saves. For native manual play, place a Mill/Windmill, approach door, open panel and confirm/cancel using mouse, keyboard and simulated pad; check visible source rects, queue, full bag, 06:00 crossing, move/reclaim after collection, and legacy regression. Capture idle, preview, waiting, ready, full, collected, juice-ready, the second-job preview, running/waiting and ready/working from the actual Windows build. Test 1280×720 and 960×600. Nothing in this branch merges main or overwrites the owner's EXE.

Pinned gamedev-agent skills checked: Ebitengine `text-and-ui`, `assets-and-animation`, `architecture-and-testing`, and `save-systems` at 47ad654…; no guessed asset coordinates; pure domain vs presentation, immutable saved job snapshot, bounded transaction, explicit focus/confirm and isolated saves.
