# P1.3 — Surface resource nodes (domain slice)

This slice adds deterministic deposits without activating them in the game.
It adds no item IDs, world placements, renderer, input routes, save fields,
tool upgrades, or warehouse changes. The old `Rock` stays on the existing
`Clear` path and yields two materials into the original Wood ledger.

## Domain contract

- Author each deposit with a stable lowercase ID, unique dry grass cell,
  material key, 1–32 hits, yield 1–99, and a cooldown of 1–365 game days.
  These are validation bounds, not chosen game balance or registered items.
- A partial hit changes only damage. On the final hit, a committed inventory
  grant must succeed for the full yield. A rejected or missing grant leaves
  the deposit at one hit and pays nothing. Capture saves and publish events
  only after both inventory and depletion have committed.
- Pass the zero-based River care day (`careDay(State.Minutes)`). At or after
  the due day, a deposit respawns only when its occupancy callback says the
  anchor is clear. A blocked deposit remains due and can be retried without
  changing the cooldown. Check at dawn and again when eligible occupancy
  changes; a repeated check is harmless.
- Persist only `Snapshot()`, in stable ID order. A missing delta means
  pristine. Invalid or orphaned deltas are rejected instead of silently
  recreating mined deposits. Rebalancing or removing a node with live saves
  may require an explicit content migration.

## Integration after B0 review

1. Resolve material keys with the B0 item catalog. Use a full-capacity atomic
   B0 grant, not a preview or a second items ledger. No production material ID
   is allocated here. Keep old balances and old-rock behavior.
2. Author locations after checking the terrain, spawn requirements and route
   clearance. Before first placement and on respawn, check the player,
   crops and placed objects against the actual footprint. Route only a
   validated mining input (farm scene, range, obstructions, current target)
   into `Strike`, not desktop render ticks.
3. Wire the versioned save adapter and use disposable fixtures for migration
   tests and the Windows playtest. Check exact `Ores.png` frames, source scale,
   foot anchoring and collision before authoring art metadata; this PR claims
   no atlas coordinates or native visuals.
4. Preserve the existing watering-can Level/Can history and Shed Wood ledger
   pending the tier/warehouse design decision. Neither system is changed here.

## Verification

Tests exercise failed and successful final grants, damage and cooldown JSON
round trips, due/blocked/late respawn, deterministic ordering, malformed
content/state, repeated hits and the real tier-0 rock action. Review references:
repository `AGENTS.md`, `DESIGN_ENV.md`, and pinned
[Ebitengine game skill](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/SKILL.md).
