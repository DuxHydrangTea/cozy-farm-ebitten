# P1.3 – Surface resource nodes

River's authored stone and ore deposits use an independent, versioned JSON
catalog, `internal/world/river/resource-nodes.v1.json`. The four initial
ground anchors are outside the reserved entrance, roads, crops, and pens, in
reach of the starter yard. Stone delivers 2 Stone after 2 hits; ore delivers
2 Ore after 3 hits. Both replenish two care days later at 06:00. Changing new
catalog cooldowns does not recalculate already saved absolute due days.
Ordinary generated `Rock` retains its own sprite, behavior, and +2 old Wood
ledger reward. No tool tier, stamina, warehouse or watering change is included.

| Stable node ID | Row, column (0-based) | Ground / output |
| --- | --- | --- |
| yard.stone.west | 60, 88 | Stone, 2 hits, 2 units |
| yard.ore.east | 59, 103 | Ore, 3 hits, 2 units |
| yard.stone.south | 65, 95 | Stone, 2 hits, 2 units |
| yard.ore.south | 64, 98 | Ore, 3 hits, 2 units |

## Integration and compatibility

- Dọn (5) switches to the pickaxe while facing a deposit. Release a normal
  use action (mouse/Space or A). Only the single existing Mine swing impact
  dispatches a hit, with locked node identity/damage, farm, range and solid
  approach checked again. Holding the input doesn't strike. Escape or tool
  reselection before the impact cancels; a refused/stale ore hit never clears
  a regular world object. The existing sparks and chips provide contact feedback;
  the notice reports the remaining hits or the quantity actually received.
- Direct, atomic reward goes to the Farm bag via B0: `StoneItem=70`, `OreItem=71`,
  `item_obtained`, source = authored node ID. At the last hit, no space means no
  event, no cooldown, and no lost hit. Stone and ore are non-sellable for now.
  Their real icons/quantity are visible under the Sổ nông vụ bag's All view.
- The same half-open native pixel ground rectangle feeds movement contact,
  construction/crop clearance, occupancy and F8. Held due nodes retry when
  player motion clears the block; placed objects/crops stay untouched. Both
  ordinary ticks and dense field sleep call the same settlement hook. A due
  node also defers if its solid would sever the player's (or town return's)
  swept route to a building or a previously reachable town gate. Each candidate
  is checked against earlier restores in stable ID order. A seven-fence ring
  with the depleted mine as its only exit now remains valid across dawn/save/
  reload; opening an alternate exit or walking out allows a later retry.
  Failed route checks are cached transiently until a structural edit, tile
  crossing, half-tile movement or dawn; no per-frame full route scan while
  standing within a blocked area. Old pristine catalog additions that alone
  block a legacy route are deferred without changing saved feet. Town
  player positions don't count as farm feet, but their real return is safe.
- The existing River save writer records a sparse additive `resourceNodes`
  field of partial/depleted IDs; no separate file, pointer, art or map data is
  saved. A legacy save's crop, object, or feet on a new site cause the deposit
  to defer instead of displacing anything. No generated rewards on loading.
  Removed node IDs, impossible damage or due days are rejected rather than
  silently reviving paid deposits. Any intentional ID removal or hit-count
  migration needs specific save migration. Don't downgrade a save after it
  contains B0 Stone/Ore IDs; older executables don't know those item IDs.

## Existing assets (Dot-On atlas verification)

- Authored Stone and Ore: `Outdoor decoration/Ores.png` (128×128), native
  16×16 gray Stone at (0,0,16,16) and brown/orange Ore at (0,16,16,16).
  These use the farm's shared y-sort, tile-base origin and nearest filter.
  Legacy `rock` retains `Outdoor decoration/Outdoor_Decor.png` (48,96,16,16)
  and its original reward path.
- `Icons/No Outline/Resources_Icons_NO_Outline.png` 96×96: Stone icon (0,80,16,16);
  Ore icon (0,16,16,16). No PNG or new audio bundled.
- Live authored node footprint: `(-6,-2,12,8)` (x,y,width,height relative to
  center), in the existing stone-footprint style. Confirm physical edges and
  source art overlap in F8, not against the full 16px sprite.

## Native no-save QA captures (Windows reviewer)

Use the exact PR build and the verified local art. These scenes start fresh,
exercise the real swing, B0 bag, movement and dawn update, and never open a
save. Without `--capture`, the window remains interactive on the same
prepared state; the scripted frames do not replace the manual playtest.

| Scene (`surface-mining-` prefix) | What to inspect |
| --- | --- |
| `ready` | Gray Stone near the western yard, full hits, F8 ground footprint. |
| `hit` | First real ore impact near the south yard, chips and two remaining hits, no reward yet. |
| `depleted` | Stone and Ore mined via normal releases; All bag shows both real icons and +2 each. |
| `full` | Capacity is filled between queue and impact; notice says full, ore stays at one hit and sequence is unchanged. |
| `respawn` | Played at the scheduled 06:00; standing on the depleted spot holds it, stepping off restores the deposit and its F8 collider without another reward. |

Create a **new** temp folder and capture both actual framebuffer sizes;
replace the asset path with the local installed art directory:

```powershell
$qa = New-Item -ItemType Directory (Join-Path $env:TEMP ("river-mining-" + [guid]::NewGuid()))
foreach ($size in @("960x600", "1280x720")) {
  foreach ($state in @("ready", "hit", "depleted", "full", "respawn")) {
    .\cozy_farm.exe --river-debug --assets "C:\path\to\assets" --growth 1 --scene "surface-mining-$state" --size $size --capture (Join-Path $qa.FullName "$state-$size.png")
    if ($LASTEXITCODE -ne 0) { throw "Mining QA failed: $state ($size)" }
  }
}
```

## Windows reviewer replay (isolated, actual art only)

1. Build the PR SHA in a clean worktree; use the real assets folder with
   `--river-preview --assets <existing-folder>` for a fresh unsaved farm.
   Start at row 59/column 93; F6 identifies grid cells. Walk west to stone
   (60,88), east/north to ore (59,103), or south to the other pair. Check that
   roads and doors stay open. Toggle F8 before/after depletion to confirm the
   shape agrees with real movement.
2. Use Dọn; see the pickaxe icon and mine animation, first two ore hits, and
   final two Ore in the All farm bag. Try holding and Escape during the
   swing, then keyboard/mouse/controller release and wrong tool. Check one
   queued hit per release and cancel/no replacement after switching.
3. Full bag and saves: use the checked synthetic fixtures/tests or a new
   disposable River slot, not the normal player save. At remaining 1 with a
   full bag, retry does not pay or start a cooldown; after room opens it pays
   once, including after save/reopen. Sleep across two 06:00 boundaries.
   Block a depleted spot with a crop/prop or the player's feet at dawn; it
   stays clear, then returns once the whole footprint is free. Confirm charged
   watering and Shed supply have not changed.
4. Only after Dot-On verifies the exact artifact natively and merges, capture
   actual gameplay with the verified atlas, hit notice, Bag count and F8; do
   not pass synthetic atlas tests off as an in-game art capture.

Project references: `AGENTS.md`, `DESIGN_ENV.md`, River B0 contract and the
[pinned Ebitengine skill](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/SKILL.md).

### Mining feedback polish (separate from the core mining PR)

A successful non-final impact gives the authored rock a brief one-pixel recoil
and shows remaining strikes as notches. The last strike reuses the existing
Stone/Ore inventory sprite for a short arc into the player. Its actual credited
count appears under the Bag shortcuts. Stone and Ore have separate positions so
rapid mixed rewards do not cover one another; a second reward of the same type
updates that brief subtotal. Receipt feedback lasts 72 farm ticks (about 1.2 s).

Use the same capture command above with scene name
`surface-mining-polish-rapid` at 960×600 and 1280×720 to inspect the two receipts
and the short arc. It primes two authored nodes, then runs
from the final stone strike to the ore using actual movement and pointer aim.
`surface-mining-hit` shows a real hit and notches, and `surface-mining-full` must
show the capacity message without a success effect. On a live build, try
successive hits, cancel before impact, fill the bag before the final impact, and
save/reopen after a reward. The visuals never change collision or rewards.

Reviewed the repo-pinned Game Feel and Ebitengine skills: use committed events
rather than polling, keep recoil on the rendered sprite, step it outside Draw,
use nearest pixel-art sampling, and keep the clock untouched.

Opening Bag, Map, Help, crop picker, Jobs or a save-exit overlay settles
the transient mining visuals without changing the transaction watermark or
game clock. When save/exit or an observed focus loss interrupts any held Clear gesture,
its authorization to release on a surface node is revoked regardless of
its original or current aim. A stale release on a node cannot strike;
releasing on a legacy tree or ordinary rock retains the existing behavior.
A fresh press after release can mine again. Scheduled Mine impacts that
have not hit are canceled, while committed hits and Bag counts remain
committed with no delayed feedback replay. Reduced motion uses the existing desktop preference; it suppresses
sprite recoil and the pickup arc but retains the remaining-hit notches and real
credited quantities. In the no-save capture fixture `surface-mining-polish-reduced`,
the preference is enabled only for that QA scene.

Use `surface-mining-polish-pin-f8` and
`surface-mining-polish-pin-f8-reduced` for composition captures at both
960×600 and 1280×720. They open a real resident offer, pin it, set its farm
route, perform the normal rod cast/hook/reel and hotbar stow without a stale
mining release, then generate both receipts through the normal mining path.
After the swing settles, select the rod again while both receipts are visible. The fixed
receipt lane is below the waypoint card and F8 legend, above the tool
tray. Its position does not jump when the legend is toggled.
