# In-game toolbar review

Reviewed the Ebitengine and Game UI/UX references at 47ad654288b1dfa9056d8109af64e0e337e9e4d9 for pixel scaling, shared pointer geometry, hover versus selection and modal input. The dock uses the existing 9 slot bindings, item sheets and gameplay actions. The selected slot rises while hover shows the item name. Buttons commit on release inside the control.

Checked Go tests including simulated mouse selection, planting, harvest, cancellation and pause, plus non-overlap at logical widths 840, 960, 1200 and 1440. Ran the isolated Windows executable with synthetic farm-start and farm-terrain scenes. No physical controller test.

## River default entry point

Reviewed Ebitengine and Game UI/UX at 47ad654288b1dfa9056d8109af64e0e337e9e4d9 for Update-only input edges, pointer coordinates, hover versus selection and modal capture. Tested the five tools, upgrade, build commands, help and cross-boundary drags with simulated mouse input. The Go suite and isolated Windows --river-check passed, including a temporary save round trip. Inspected unsaved --river-preview frames with a temporary capture overlay for the toolbar and construction panel. No physical controller test.

## River hotbar artwork

Checked Ebitengine Game and Game UI/UX at 47ad654288b1dfa9056d8109af64e0e337e9e4d9 for integer icon scaling, nearest sampling and legible slot labels. Verified the local outlined tool strip (160 × 16), seed and produce mappings, an isolated --river-preview frame, tool target tests, Go suite and Windows --river-check. The original glyphs remain a fallback if optional art is absent. No source artwork is bundled.
River No Outline update — checked integer scaling and slot readability against the pinned Ebitengine and Game UI/UX guides. Matched 22 field crop pairs and two berry products against the Food sheet. Checked local River preview. Orchard and bush planting icons use their native crop art where no equivalent exists.
