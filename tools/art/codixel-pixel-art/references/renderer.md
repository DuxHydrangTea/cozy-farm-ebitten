# Renderer reference

Upstream: [mankidev/codixel at 604a9dcb](https://github.com/mankidev/codixel/tree/604a9dcbcc4e386bc48188b5f7f49099f5d04db7), MIT © 2026 mankidev. The bundled scripts/pixel.cjs is byte-identical to upstream core/pixel.js; only the extension changed for CommonJS in any Node project. Keep LICENSE with copies. Upstream example art and Claude-specific instructions are deliberately omitted.

## Draw and export

```js
const P = require("./pixel.cjs");
const { exportFrames } = require("./export.cjs");
const b = new P.Buf(16, 16);
b.rect(4, 5, 12, 13, [64, 45, 44]); // right and bottom are exclusive
b.rect(5, 6, 11, 12, [183, 115, 70]);
exportFrames([b], { outDir: "./crate-v1", name: "crate" });
```

Use an authored generator, not untrusted executable snippets from an external repo. Buf provides pset, rect, line, poly and sprite. P.colorCount and P.bounds help validate a palette and detect edge clipping. P.hueRamp, P.quantize, P.band and P.rng provide controlled color and noise. Use dithering sparingly, at color boundaries. Outlines grow the canvas by 1 pixel on each side; correct the pivot and map back to your frame size.

## References and motion

- P.unpng is a non-interlaced PNG decoder, not a hardened arbitrary-upload parser; upstream does not bound the decompressed size or verify checksums. Only use verified small PNGs you generated or normalized with a suitable local decoder and bounded dimensions/filesize. Do not bypass validation by decoding unknown remote files.
- P.removeBg, P.trim, P.resize, P.quantize and P.cleanup can refine authorized references. Keep intended isolated details such as an eye or a floating spark. Do not copy or redistribute pack art without authorization.
- For joints, locate them with P.ruler, assign pixels with P.Rig, inspect ownerMap and legend, then inspect a few poses before animating. P.bend and P.wave work along a spine or trail.
- P.Flame, P.Smoke and P.Flow provide original FX primitives. Timing and gameplay cues remain separate from visuals; keep any static mode readable.

## Outputs

exportFrames takes 1–32 same-size nonempty frames, up to 256 × 256 per frame, a new output directory and a lowercase file label. Animation supports cols, pad, delayMs (one 10 ms multiple or one per frame), optional staticFrame (zero-based) and pivot [x,y].

The row-major transparent PNG and metadata are the game deliverable. The numbered preview and GIF are just for review; GIF has binary transparency and up to 256 palette entries, so use PNG as authoritative RGBA. Confirm frame size, padding and pivot against the target game importer. Native install/activation, APNG/WebP and automatic engine integration are not included.
