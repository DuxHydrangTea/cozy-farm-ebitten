# P1.3 — Surface resource nodes (domain slice)

This slice adds deterministic deposits without activating them in the game.
It adds no item IDs, world placements, renderer, input routes, save fields,
tool upgrades, or warehouse changes. The old `Rock` stays on the existing
`Clear` path and yields two materials into the original Wood ledger.

## Domain contract

- Author each deposit with a stable lowercase ID, unique dry grass cell,
  material key, 1–32 hits, yield 1–99, and a cooldown of 1–365 game days.
  These are validation bounds, not chosen game balance or registered items.
- `groundFootprint` is a native-pixel, half-open collision rectangle relative
  to the center of the anchor, not sprite bounds. Omitted/all-zero values
  reserve just the legacy anchor tile; production must use verified ground
  metadata. Actual bounds must intersect the anchor, stay in the world and on
  grass, and not overlap other nodes. Touching edges is legal.
- A partial hit changes only damage. On the final hit, a committed inventory
  grant must succeed for the full yield. A rejected or missing grant leaves
  the deposit at one hit and pays nothing. Capture saves and publish events
  only after both inventory and depletion have committed.
- Pass the zero-based River care day (`careDay(State.Minutes)`). At or after
  the due day, a deposit respawns only when its occupancy callback says the
  entire ground footprint is clear. A blocked deposit remains due and can be retried without
  changing the cooldown. Check at dawn and again when eligible occupancy
  changes; a repeated check is harmless.
- Persist only `Snapshot()`, in stable ID order. A missing delta means
  pristine. Invalid or orphaned deltas are rejected instead of silently
  recreating mined deposits. The stored absolute due day is used unchanged if
  the catalog cooldown changes; the new cooldown is used on future strikes.
  A removed/renamed ID or incompatible partial-hit count needs an explicit
  migration; it is never silently revived or discarded.

## Integration after B0 review

1. Resolve material keys with the B0 item catalog. Use a full-capacity atomic
   B0 grant, not a preview or a second items ledger. No production material ID
   is allocated here. Keep old balances and old-rock behavior.
2. Author locations after checking the terrain, spawn requirements and route
   clearance. Before first placement and on respawn, check the player,
   crops and placed objects with their ground collision shapes against the
   actual `Footprint`, not by anchor equality. Route only a validated mining
   input (farm scene, range, obstructions, current target) into `Strike`.
   Dispatch once per accepted action edge; held input and parallel device
   bindings must not call `Strike` each frame or duplicate the same action.
   Test those paths against B0's real inventory grant during integration.
3. Wire the versioned save adapter and use disposable fixtures for migration
   tests and the Windows playtest. Check exact `Ores.png` frames, source scale,
   foot anchoring and collision before authoring art metadata; this PR claims
   no atlas coordinates or native visuals.
4. Preserve the existing watering-can Level/Can history and Shed Wood ledger.
   Do not retrofit watering tiers or convert the ledger to slots in this PR.

## Verification

Tests exercise failed and successful final grants, damage and cooldown JSON
round trips across cooldown edits, the 06:00 boundary, due/blocked/late
respawn, deterministic ordering, world edges and half-open footprint overlap,
malformed content/state, repeated hits and the real tier-0 rock action. Review references:
repository `AGENTS.md`, `DESIGN_ENV.md`, and pinned
[Ebitengine game skill](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/SKILL.md).
