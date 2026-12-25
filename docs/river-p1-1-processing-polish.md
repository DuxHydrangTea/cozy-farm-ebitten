# P1.1 — Processing presentation polish (stacked after #5)

This branch preserves the reviewed processing gameplay and save schema. It adds presentation-only feedback with the existing jam/juice art, farm palette and actual transaction outputs:

- Waiting: empty track, exact scheduled start; working: real percentage and absolute finish time; ready: full track, explicit text and green outline.
- A 20-update blue outline acknowledges a committed load. A 36-update soft gold pulse marks a finish that the running game actually observed. Ready jobs loaded from disk show the static ready state without replay. An unseen live finish waits for its first station visit. Once its pulse starts, closing, switching tab/station or covering the panel settles it immediately rather than replaying it; enabling reduced motion clears pending motion and leaves the static Ready state.
- A successful collection slides the real product icon and quantity along a reserved rail below both queue cards for 30 updates (roughly half a second at 60 TPS). The last eight updates outline the bag readout without covering it. Simultaneous receipts remain individually readable: the latest enters from the right, older chips pack left with at least 8px horizontal gap, without changing receipt timing. The rail is wholly between the queue cards and start button, never over the headline, bag label, tabs, or pointer targets. Both amounts and identity come from the committed receipt; the bag is already updated. There is no input lock, delayed transfer, new sound, asset, or persistence. When reduced motion is active, the animation is suppressed; text, progress and state remain legible. No verified optional art means quantity only.
- Presentation is tied to the current State and stable station/job IDs; sequence checks prevent duplicate committed effects. Navigation, close, toggle, state replacement and elapsed animation clear transients. A full bag, cancel, preview, stale ticket or unsuccessful commit never shows collection success.

## Review

On the Windows machine with actual assets, build an isolated candidate from this branch and capture the following QA scenes at 1280×720 and 960×600 using `--river-debug --scene <name> --capture <new TEMP PNG>`:
- `timed-workshop-polish-progress` — 50% working, correct time
- `timed-workshop-polish-pulse` — actual finish pulse at peak
- `timed-workshop-polish-flight` — mid-flight icon (+5) after real collection
- `timed-workshop-polish-rapid-early` , `timed-workshop-polish-rapid`, `timed-workshop-polish-rapid-late` and `timed-workshop-polish-rapid-last` — jam +5 and juice +1 collected four ticks apart from row 0; verify both chips are independently visible early, mid-flight and at receipt ages 25 and 29; verify the reserved rail does not cover queue cards, controls, bag or header.

For video, use ordinary native gameplay: select a recipe, confirm loading, leave the panel, advance time and reopen, collect twice, check bag; close/reopen during an effect, cancel a confirmation, and repeat with a full bag. Confirm no input latency or duplicate gains and compare the unchanged #5 save/queue behavior. The cloud lacks the licensed sprites, so these scenes are prepared and mechanically tested, not claimed as visually reviewed. Dot-On owns native capture, playtest and merge sequencing.

Pinned gamedev skills checked: Ebitengine text/UI, assets/animation, architecture/testing at 47ad654…; actual icon reuse, normalized timing, bounded session-owned effects, update/draw separation, non-blocking UI, legible state independent of animation.

Backup integration verification: main already cancels armed workshop input before save-exit Stay; its existing six regression cases and an independent failed-close/release witness pass after normal merge. F5 persists the real committed bag and sequence, not FX. Rail geometry checked against live control bounds and all feasible two-receipt ages; check native two-size captures before merge.
