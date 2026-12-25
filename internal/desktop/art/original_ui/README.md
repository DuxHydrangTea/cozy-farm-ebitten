# Original UI V3 (integrated original asset package)

Manager approved art V3. Six semantic keys are **not** inventory IDs, unlocks, or commands. Validate, Names, and Load expose the approved icons. The desktop renderer caches engine textures and draws these icons with nearest-neighbor scaling on the intended order, collection, kitchen, market and affinity surfaces while preserving existing labels, shortcuts, touch targets, selected/disabled/focus and gameplay behavior.

Provenance: hand-authored source V3 PNGs, matched actual No Outline atlas style by description; no pack pixels copied. The original source generator and review manifest/grid are included, not embedded. To reproduce, copy generate.py to a fresh directory, run with Python 3/Pillow (DejaVu Sans used for preview only), compare the six PNG SHA256s with source_manifest.json and package constants. The generator creates a review sheet; do not run it in the repo or commit previews. V1/V2 are not included.

The six exact PNG paths are explicitly listed in web/embed-allowlist.txt; see docs/river-original-ui-icons.md for integration and validation details.
