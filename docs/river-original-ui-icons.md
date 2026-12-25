# River original UI icon integration (visual only)

Original approved V3 16×16 PNG assets restored from the exact checkpoint
archive. Each draw uses the established cache, integer coordinates and nearest
filtering. No item IDs, world or item art, commands, focus, enabled states,
controls or pointer targets are added or changed. Existing label is fallback.

Slots: resident board and review title; collection title and reward milestone
cards; market stall/fair title; kitchen recipe-list heading (stove and food art
retained); only enabled actual gift action and single-item confirmation.
Disabled gift buttons remain muted text only. Gift list keeps actual item art,
cancel/default focus and notice/receipt layout unchanged.

Exact six additional browser embed paths (shared allowlist coordinated elsewhere):
```
internal/desktop/art/original_ui/affinity_gift.png
internal/desktop/art/original_ui/collection_journal.png
internal/desktop/art/original_ui/kitchen_recipe.png
internal/desktop/art/original_ui/market_stall.png
internal/desktop/art/original_ui/milestone_reward.png
internal/desktop/art/original_ui/resident_order.png
```

Run `go test ./internal/desktop/art/... ./internal/desktop`. The opt-in
TestRecordOriginalUIFixturePanels uses the real renderer on synthetic no-save
QA states, with the approved Noto Sans Vietnamese font and only approved
embedded icon art. Set COZY_ORIGINAL_UI_FIXTURE_DIR to a disposable empty
directory. Outputs 1280×720 and GPU-scaled/letterboxed 960×600 frames, both
normal and reduced. No proprietary pack or physical input used.
