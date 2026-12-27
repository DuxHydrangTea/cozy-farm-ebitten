# Original project-owned food art

Owner approved the four cooked-food preview sprites on 2026-12-25 (Slack 1798212563.375369).
Dot-On reviewed the original flour sack against the actual Food/Resources atlas style and approved variant A in Slack 1798218586.803719. Variant B is not included. The first five icons are self-contained original hand-authored pixel grids; no licensed atlas/external pixels copied. See manifest.json for exact approval, provenance and hashes.

Six exact keys: bread_loaf, salad_bowl, cooked_fish_dish, fruit_tart, flour_sack, honey_jar. Honey jar V3 was approved by Dot-On in Slack 1798352762.220979 and is generated separately from custom-sprites/items/honey/source/honey.cjs; runtime bytes are identical. Invoke originalfood.Validate() during art validation, then originalfood.Load(key) to build the renderer cache; retain one Ebitengine image per approved key with nearest filtering. The existing flour item 67 uses the new original icon through farmIcon; its metadata key processed.flour and all economy/save semantics remain unchanged. This package does not register recipes/items or replace any atlas cell. Files are tracked separately from the ignored /assets/ pack and embedded in executable/WASM builds.

Generator for the first five icons: run python3 generate.py with a new existing output directory; compare generated PNG SHA-256 hashes with manifest.json. No Pillow required. The flour rows use explicit PNG filters to preserve the exact approved A bytes. Go tests verify exact approved PNG hashes and fail-closed decoding.
