# P1.3 — Blacksmith tool upgrades (domain slice)

This draft does not add an interaction to the live game. It adds the rules and
regression tests for the axe and hoe, based on the B0 economy transaction
contract. Resource nodes are tracked separately in PR #2. The existing
watering-can levels and charge, Shed wood ledger, bag size, and tool inputs
are unchanged.

## B0 contract and upgrade data

- Durable tool IDs are `axe` and `hoe`, independent of action/hotbar enums.
  Each has a separately configurable tier-1 price. Defaults are 120 coins,
  10 Wood ledger units and 4 OreItem (ID 71); no free or negative prices.
- `ToolProgress` uses plain validated numeric tiers 0 or 1. Absent progress
  defaults to 0. This draft exercises a synthetic snapshot containing the
  existing world and new progress; it does not modify the live save schema.
  Later wire one optional field into the same atomic save as the existing
  economy, not a separate file or a second materials ledger.
- Show the offer even when unaffordable. Preview with the current blacksmith
  eligibility (scene, station, and reach); recheck that eligibility and the
  live catalog/tier on confirmation. The ticket is transient, tied to the
  economy and progress, and invalidates on cancel, a stale offer, or one use.
  B0 atomically charges the bag/coin/wood, then progress is set before
  returning the successful `upgrade` event to any consumer. Neither preview,
  refusal, reload, nor abandoned tickets produce an event.
- Tier 1 axe saves a single strike on multi-hit trees, e.g. mature 3 to 2.
  Existing damage counts unchanged; an upgrade never grants wood or fells a
  tree without a new hit. When connecting this rule, use the same remaining
  count for capacity preflight, impact and interaction labels. Keep the old
  range, final wood-drop count and small-tree one-hit behavior.
- Tier 1 hoe shows one extra cell directly ahead only for cardinal facing.
  Planted or already tilled cells are skipped, and the second cell must be
  reachable without crossing collision. Target validity is recomputed at
  impact; no living plant is removed. Tier 0 uses the existing single-cell
  code. Reuse the existing swing input and locked target/facing, not a new
  input handler.

## Integration gates

After the mining source is reviewed, connect the blacksmith panel to the
existing `town.forge` and reuse the validated interaction route. Show current
and next tier, price, and have/need quantities with the verified Ore icon;
show hoe footprint and tool effect before confirmation. Keep the existing
tool sprite until an upgraded frame is actually verified. Do not invent
atlas coordinates, sell ore independently, add stamina, or add tiers to
watering. Shed remains a scalar wood ledger; further warehouse capacity
requires a separate compatibility design, not a new cap in this change.

Native Windows acceptance should use a disposable save and include the
sufficient/insufficient and stale price/reach cases, upgrading during a
partly chopped mature tree, the two-tile hoe with mixed eligibility, all input
methods and the same full-state save loaded after restart. Verify blacksmith
focus and clear feedback at 960×600 and 1280×720. No art, world placement,
desktop UI, live save, or binary is included here.

Reviewed pinned [Ebitengine architecture and testing](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/references/architecture-and-testing.md)
and [save design](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/disciplines/save-systems/SKILL.md):
pure rules, stable scalar IDs, defensive load validation, and one atomic
world snapshot before publishing events.

## Playable candidate and native QA

The existing Lò rèn phố Đông building (`kiln-yard`, row 33/column 39)
now uses the existing clear `town-forge` QA vantage, row 34/column 40,
as its authored front approach. No art, building, collision or tile changed.
The F4 map marks it as R. Approach the front and press E/X or the town
interaction button. Pick Rìu or Cuốc, review the price and counts, then
confirm. Review starts focused on Quay lại; cancel does not debit. Existing
axe/hoe icons and text communicate tier; no unverified Iron_Tools crops.
The single observed save happens after the tier, B0 stock, Wood and coin
transaction have committed. A failed write uses the standard save warning
and retains the state in the current window; no repeat purchase is possible.
Old saves omit the optional `toolUpgrades` field until a tier changes.

- Tier-1 axe: a large tree now takes two hits total, and a prior hit remains.
  No Wood appears merely because of buying a tier. Young trees still take
  one hit. Tree contact art and the remaining-hit hint read the actual tier.
- Tier-1 hoe: hover shows the first cell and the next in the facing direction
  within reach. An existing crop is not destroyed and is not a wall. Geometric
  blockers (including real ore/fence footprints) stop the strip. At release
  the swing locks its footprint; impact rechecks eligibility, never adding
  a cell that was already invalid on release. Cancel/slot change before
  impact does not till or fell anything.
- Tier 0, watering Level/Can and charge, Shed ledger and scalar balances are
  unchanged. No warehouse capacity change is in this candidate.

Native review commands (run with the exact candidate EXE and existing local
asset pack from a disposable directory; no save argument):

```powershell
$scenes = 'forge-shop','forge-review','forge-bought','forge-hoe-preview','forge-hoe-impact','forge-axe-hit'
$qa = New-Item -ItemType Directory (Join-Path $env:TEMP ("river-forge-" + [guid]::NewGuid()))
foreach ($size in @("1280x720", "960x600")) {
  foreach ($scene in $scenes) {
    .\cozy_farm.exe --river-debug --assets "$assets" --growth 1 --scene $scene --size $size --capture (Join-Path $qa.FullName "$scene-$size.png")
    if ($LASTEXITCODE -ne 0) { throw "Forge QA failed: $scene ($size)" }
  }
}
```

These scenes use the actual town route and interaction, real B0 purchase
and tool impact; only stock and the QA farm stance/site are synthetic.
Check the forge dialog at both sizes, the default cancel focus, and the
impact matches hover across the two ground tiles. In a disposable interactive
save, try the forge from behind, confirm with mouse/keyboard/controller,
save/reload after purchase, check that the tiers remain and cannot be bought
twice, and verify a real ore node and fence stop the hoe. Final native
Windows captures/playability are for the reviewer; cross-building does not
verify actual art or physical controller input.

### Forge feedback polish (separate local candidate)

Pointer hover/press feedback keeps all hitboxes fixed. A successful upgrade,
not preview or a stale confirmation, adds a brief inset highlight and a
stationary +1 level marker to the purchased tool. The active tool's receipt
shows the actual coins, wood and ore debited by that B0 transaction. Buying the
other tool immediately can show both markers without overlapping or holding
input. No marker is serialized or replayed on reopen.

Capture `forge-bought`, `forge-polish-rapid`, and `forge-polish-reduced` at both
native sizes using the same command above. Both rapid fixtures purchase axe
and hoe using the normal confirm path within one receipt window; the reduced
fixture suppresses the press dip and brief highlight but retains static facts. Then try Back/cancel, stale
resources, duplicate release and reopening in a disposable save. The purchase
tier and debits must persist, but the flash/marker must not.

Reviewed the repo-pinned Game Feel and Ebitengine skills: use committed events
rather than polling, keep recoil on the rendered sprite, step it outside Draw,
use nearest pixel-art sampling, and keep the clock and input untouched.

Reduced motion suppresses the two-pixel button-label dip while leaving static
purchase markers and payment facts intact. An intervening save-exit overlay
settles those markers without changing the paid upgrade or receipt sequence.
Focus loss and a handled manual save also settle the visual receipts and clear
the pending review, without replay after return. A full bag permits an exact
upgrade debit (it has no output item); an invalidated input cannot emit a marker.
Mouse and normalized keyboard/standard-pad events use the same live input
handler in tests at both motion settings. Physical controller and native visual
acceptance remain separate reviewer gates.
