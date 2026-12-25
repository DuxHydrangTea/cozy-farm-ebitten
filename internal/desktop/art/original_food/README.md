# Original P3.2 food art

Owner approved the four preview sprites on 2026-12-25 (Slack 1798212563.375369).
These self-contained project-original, hand-authored pixel grids contain no licensed pack or external pixels; see manifest.json. No recipes or item IDs are registered here.

Four exact keys are bread_loaf, salad_bowl, cooked_fish_dish, fruit_tart. Invoke originalfood.Validate() when validating art, then originalfood.Load(key) when building the renderer's image cache. Load errors for unknown keys or invalid art instead of supplying a fallback. Keep an Ebitengine image per approved key, using ebiten.NewImageFromImage and nearest filtering. Bind only coordinator-approved new IDs in farmIcon after recipe registration; do not replace existing atlas entries. Files are tracked separately from the ignored /assets/ pack, and embedded in the executable / WASM binary.

Generator: run python3 generate.py with a new existing output directory; compare generated PNG hashes with manifest.json. PNG source grids are manually authored. No Pillow required. Go tests verify exact approved PNG bytes and fail-closed decoding.
