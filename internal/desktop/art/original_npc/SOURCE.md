# V3 final original portrait source • eight residents, 24 PNGs

Native 64×64 pixel art, original hand-authored integer-coordinate polygons and strokes, not upscaled V2. Faces/age/expressions are proposed character design; costume and hair identity reflect Dot-On's actual FRONT idle Look atlas audit (Slack 1798222322.216689) and registry. No licensed pack raster, outside image, tracing, template face recoloring or production source is included.

- Liên/Buba: bright straw hat, blonde side hair, blue overalls; rounded cheek, soft eyes and open distant gaze.
- Hải/Bruno: bald, dark jaw beard, reddish-brown shirt, white collar; broad lower skull, moustache and lip separated.
- Thảo/Katy: dark high bun, rust-brown top; slender left-facing oval, arched nose and longer neck.
- Hoa/Chloe: white three-lobed toque, dark orange hair, dark top; narrow jaw, differing eyes, curved confident smile and downcast but open thought.
- Nam: silver parted hair, white/brown shirt; long slim mature face, low-key smile.
- Bình: thick black hair, purple royal shirt with gold/yellow accent, no glasses; heavier brows and wider face.
- Sơn: orange mohawk/undercut, blue shirt; angular younger face, lively winking grin.
- Tư/Bob: wide low yellow straw hat, dark hair, blue overalls; older weathered complexion, broader jaw, relaxed smile. Distinct from Liên despite overalls/hat.

Three stable silhouette expressions each (`neutral`, `smile`, `thoughtful`), names in the manifest. Clothing below the bust is intentionally invisible. `generate.py` contains original V3c Liên, Hải and Hoa revised only for Hoa expressions; `new_five.py` separately draws independent five facial silhouettes, clothes, hair and expression clusters.

## Reproduce
Pillow plus system DejaVuSans. Run `python generate.py` in an empty directory containing the two source files; PNGs and new manifest are deterministic (Pillow PNG encoding version may affect hashes). To reproduce original V2 comparison sheet, optionally use `python generate.py --v2-dir /path/to/authorized-owned/32px/original_npc/portraits`. V2 is used only for the optional review sheet, never for V3 drawing. The ZIP includes the original 24 PNGs, source, manifest and README; it excludes the V2 source assets and all licensed content. Side-by-side previews and size proof are separately shared. Simulated nearest-neighbor 32/64/72/96/128/192 sizes, not screenshots.

## Quality checks
All 24 unique PNGs, 64×64 RGBA, alpha only 0/255, one-pixel transparent perimeter, same silhouette per resident across expressions, exact byte regeneration using same environment, manifest validation, archive CRC test. All 8 independent silhouettes. Visual review of all 24 at 128px, 8 neutral portraits at 64 and 192, all 8 simulated 32–192. 32 thumbnails carry wardrobe and silhouette but not reliable facial emotion. Larger renders more readable.

The complete art set is approved for the proposed integration. This historical source package is art-only; a draft PR and its native full-pack/CI/coordinator acceptance are separate. The generator retains the historical draft marker to reproduce the approved manifest byte-for-byte.

## Final-review refinements after full team critique
Liên/Hải/Hoa are preserved byte-for-byte from complete V3 review draft (the revised Hoa smile is not replaced). Thảo head is drawn 2px lower, with softened chin and slightly parted relaxed thoughtful mouth; Nam forehead and cheek age lines are reduced only; Bình jaw/neck broader and slight mature eyelid/cheek lines; Sơn eye opening narrowed, lower jaw/neck/shoulders widened and subtle cheek planes; Tư brim lowered 1px while remaining very wide, age preserved. Exactly those five resident ×3 expression files changed. V3-before/V3-after review sheets were generated using the prior full V3 original artwork, not the source pack; the review sheets and comparison-only helper are not included in this repository. The refined 24-frame set is approved for the candidate; final integration acceptance remains pending.
