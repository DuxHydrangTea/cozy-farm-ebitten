# Original UI V3 (standalone asset package)

Manager approved art V3. Six semantic keys are **not** inventory IDs, unlocks, or commands. Consumers can call Validate, Names, Load; cache an engine texture once and use nearest-neighbor integer scaling. Keep existing labels, shortcuts, touch targets, selected/disabled/focus and gameplay behavior; no renderer is wired here.

Provenance: hand-authored source V3 PNGs, matched actual No Outline atlas style by description; no pack pixels copied. The original source generator and review manifest/grid are included, not embedded. To reproduce, copy generate.py to a fresh directory, run with Python 3/Pillow (DejaVu Sans used for preview only), compare the six PNG SHA256s with source_manifest.json and package constants. The generator creates a review sheet; do not run it in the repo or commit previews. V1/V2 are not included.

Exact candidate web embed paths are in docs/river-original-ui-icons.md; web/embed-allowlist.txt unchanged.
