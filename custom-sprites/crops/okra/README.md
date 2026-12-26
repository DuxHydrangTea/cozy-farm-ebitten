# Okra (Đậu bắp) — original crop art V7

Approved growth, seed and produce sprite files only. No purchased asset or reference image is included or reconstructed. The underlying V6 ground shadow is translated 2 native pixels down in V7; all opaque plant pixels, pivot and icons remain unchanged.

- Growth: four static 16×32 frames in a single horizontal 64×32 PNG, zero padding, pivot (8,29), last row transparent.
- Seed and produce icons: transparent 16×16 PNG, independent.
- Art only: no runtime crop ID, price, timing, mechanics or game changes. The exporter animation delay is preview-only.

## Reproduce

From the repository root, run these commands, selecting new output directories:

    node custom-sprites/crops/okra/source/okra.cjs /tmp/okra-growth
    node custom-sprites/crops/okra/source/okra-produce.cjs /tmp/okra-produce
    node custom-sprites/crops/okra/source/okra-seed.cjs /tmp/okra-seed

The scripts use the existing pinned Codixel renderer in tools/art/codixel-pixel-art/scripts by default. Set CODIXEL_DIR to an alternative absolute scripts directory if needed. Upstream mankidev/codixel commit 604a9dcbcc4e386bc48188b5f7f49099f5d04db7, MIT. No npm install required. The checked-in PNG and metadata are authoritative; generated previews are not part of this folder.
