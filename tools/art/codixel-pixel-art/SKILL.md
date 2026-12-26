---
name: codixel-pixel-art
description: Draw and verify reproducible game pixel art, such as props, sprites, transparent sprite sheets, short animation loops, and pixel effects, with a local JavaScript renderer. Use when exact pixel sizes, controlled palettes, or frame-level exports are needed.
---

# Codixel Pixel Art

Use the bundled Codixel renderer and an agent-authored Node generator in an isolated workspace. This is a drawing library, not an AI image service or an asset pack. No npm install, internet, or Claude Code is needed.

1. Set target dimensions, palette, lighting direction, transparency, baseline/pivot, and frame layout. Inspect the matching project category at game size and enlarged. Reuse an appropriate existing sprite rather than redrawing it. Use only authorized references; do not redistribute a reference pack.
2. For a simple new prop, author a clear original silhouette and limited color ramps. Make it recognizable at 1× before adding detail. For reference edits or rigging, read [renderer notes](references/renderer.md). Ask for a reference if likeness is important and no appropriate one is available.
3. Draw fixed-size frames using [the pinned renderer](scripts/pixel.cjs); set an explicit seed when using randomness. For animation, check pivot, silhouettes and last-to-first transition. Keep functional cues legible in any optional static version.
4. Use [the exporter](scripts/export.cjs) for transparent PNG, frame metadata, and a separate numbered preview. Verify dimensions, alpha, frame count and duration, and inspect previews at native size and enlarged. Never use a checkerboard preview as a game sheet.
5. Deliver files through the conversation's attachment capability. Do not present scratch paths as download links, overwrite project assets, or publish anything unless asked.

Try `node scripts/smoke.cjs <new-output-directory>` for an original sample. The execution environment needs Node.
