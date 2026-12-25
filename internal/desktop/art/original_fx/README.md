# Original FX V2 (integrated approved asset package)

Four five-frame strips, 80x16 RGBA, plus three distinct 16x16 Reduced Motion stills. The four FX V2 visuals, including warm steam recolor, passed final visual review. The cooking steam reduced still equals strip frame 0 byte-for-pixel, so no redundant PNG. Other stills are separate original static art. No individual frame PNGs, GIFs, licensed sprites, or audio are embedded.

Spec values are the art review clock metadata (60 Hz, 6 or 9 ticks per frame), not a new gameplay clock. The desktop renderer uses the reviewed frames and anchors with existing cosmetic presentation only: hoe retains its 16-tick contact lifetime, forge and discovery are 30-tick one-shots on confirmed actions, and steam loops every 45 ticks only while a cooking job is working. Reduced() supplies the static cue. None of this art drives gameplay. PNG decoding is cached once; frames are read-only views; create engine textures once and use nearest-neighbor sampling.

To reproduce, copy generate.py to a fresh directory and run Python 3/Pillow (DejaVu Sans only used for generated previews). The original source_manifest.json lists original review paths including frame PNGs and the equivalent steam static; these are generated in the scratch folder but omitted from this package. Compare retained strip/still SHA256 with manifest, or compare steam static against strip frame 0 pixels. Do not run the art generator in the repository or commit preview PNG/GIF or duplicate single frames. No external pixels copied.

The seven exact PNG paths are explicitly listed in web/embed-allowlist.txt; see docs/river-original-fx-visual.md for integration and validation details.
