# REALTIME V1 A2/B — production V10 migration and QA

Historical V10 baseline: native desktop upgrades to V11 for [livestock lifecycle](livestock-lifecycle-v1.md). This document records the V10 timing contract and remains relevant to pre-upgrade reconciliation.

The A1 clock contract originated at `fc37c4e`. Normal desktop play now enables V10 with the current default production rules. Before gameplay input (and before the player presses F5), an old primary is migrated and persisted under the observed CAS writer, then elapsed time is reconciled. Pure reading, validation, and legacy debug/check fixtures do not migrate or write the real profile; preview has no persistent profile. Balance values below describe the current default snapshot, not a new tuning proposal.

## Clock and persistence

- `State.Realtime *realtime.Cursor` and `State.RealtimeRules *RealtimeProductionRules` are both required in V10 and absent from V1–V9. Cursor/state logical minute must match. Rules are snapshotted per farm; balance is not inferred from sprite or clock files.
- `StageRealtimeMigration(now, zone, rules)` returns a new validated owner; it never mutates or grants progress to the passed legacy state. Start with `DefaultRealtimeProductionRules()` for QA, the fixed `realtime.Vietnam` zone, and the injected clock's UTC.
- `StageRealtimeChunk(chunk)` produces a detached, validated snapshot from a pure A1 plan; no action or input is permitted while backlog remains. Persist returned state + cursor together using the observed CAS writer, then adopt the new State. If save fails, discard the stage. Do not calculate a fresh offset from file mtime.
- `ApplyRealtimeLive(chunk)` is only for an already-reconciled live session, no backlog, at most 1 minute. It updates the original State owner, preserving active fishing binding and other ephemeral state, including subminute observations. It rejects a different anchor or stale cursor; checkpoint updated cursor+state with observed CAS. If save fails, stop new economic actions and recover from last persisted snapshot. Do not stage/replace the owner every live frame.
- `ObserveRealtimeUnix(unix)` is a monotone transient observed UTC projection. Reconcile first and persist the cursor observation before publishing new economic actions. Client access to local UTC is not anti-cheat or server authority.
- Native separate immutable `%APPDATA%\CozyFarmGolang\river-v1.json.pre-realtime-v10.bak` contains the exact observed old primary, including whitespace, under the writer lease on first normal V10 startup. Existing `river-v1.json.pre-farm-economy.bak` is retained separately; the two archives serve different migrations and do not overwrite each other. Browser record has separate `realtimeBackup` in the same IndexedDB transaction; migration refuses a backend that cannot preserve it. CAS failure never advances the observed token. A different/corrupt prior archive or orphaned primary fails closed; no automatic restore.
- Initial partial minute at explicit migration is durably guarded once: calendar settlement still occurs at the exact next boundary (including 06:00), but no full soil/weather/growth minute is invented for <60 elapsed seconds. Reload and zero-second stages do not clear or recreate the flag. Subsequent complete minutes use the normal simulation.
- New crop/animal/tree/hive/batch actions round conservatively to full minute boundaries; actual duration is never shorter than configured, at most one additional minute on the initial interval. Subsequent production uses exact recurring deadlines. Fishing uses UTC seconds (provisional 14 seconds rounded conservatively to 15 whole seconds); hands-on minigame remains tick-based.

## Current default V10 rules (QA baseline)

| Feature | Default value |
|---|---|
| Wheat | 300 real minutes |
| Other annuals | 240–540 minutes, explicit per-crop array |
| First orchard | 1200 wet minutes, canopy:fruit weighted 8:5 |
| Repeat orchard | 420 wet minutes |
| Hen | 360 minutes |
| Cow | 480 minutes |
| Hive | 360 minutes |
| Timber | 1080 / 1440 / 1800 minutes (oak / birch / spruce) |
| Timed kitchen/workshop | retain authored minute durations for now; start rounded up |
| Legacy wood batch | 360 minutes, deadline not clock-hour crossings |
| Shipping | next local 06:00, no migration settlement |

Price/yield tuning requires separate approval. Every animal mẻ consumes exactly one ration only if successful, trough first then covered enabled silo. Each animal has a durable due minute; missed/full/short cycles advance without creating debt. Stable IDs and ordering plus rotating shortages are deterministic. Hives cap honey, no hidden backlog.

## Migration decisions

- Keep exact crop growth, moisture, objects, inventories, stable IDs, products, transaction sequence and authored history. Old orchard `.8+` unripe has no per-plot prior harvest flag: deterministic QA mapping treats existing unripe fruit-phase as recurring and preserves phase-local fraction. Ripe remains ripe. Actual first harvest/next sow records the durable flag. Moisture rate uses pre-minute moisture, same as legacy; ETA means adequate moisture.
- Preserve fractional remaining old pen/hive/wood cycle, round remaining time conservatively; no production at migration. Timed queues retain exact escrow, job IDs/counts and relative remaining start/ready time. At partial-minute migration, every working/queued job gets one additional minute conservatively; queued jobs remain sequential, ready jobs stay ready. Signed history before logical epoch is allowed only under migrated V10 queue marker; no outputs are recreated.
- Care-day -1→0 maps consumed daily entitlements without awarding anything; existing resident offer IDs/cycle days remain unchanged, one carry marker keeps the old book available through the mapped day. Keep historical shipment/collection totals and identifiers. Collection discovery/milestone display dates are midnight-based, not 06:00 care-days: V10 carries a bounded historical display-day anchor only when backward alignment would make an old date appear in the future, preserves FirstDay/EarnedDay/claim flags and event cursor, uses monotone labels until real display day catches up, and never emits a migration event. Legacy saves reject this anchor.
- Stall closes at migration without auto-selling. Original hourly receipt IDs/minutes are immutable, slots/revenue/unclaimed/used attempt count stay. Historical high-water allows receipts later than a backward-aligned logical minute; reopening does not replay used hours. Fair window incompatible with aligned time is marked legacy closed: same instance/day/score/escrow/claimed flags, manual returns/rewards only, no reopen. Pending garden construction explicitly remains next dawn; rebase only the scheduling anchor if necessary and retain original funded timestamp.
- Preserve fishing pending catch, consumed cast serial, seed and discoveries; old remaining logical cooldown ×2 actual seconds, expired proof retained; new UTC map is mutually exclusive with old logical minute map.

## Independent UI/QA hooks

`s.CropTiming(plot)` / `s.CropHarvestSchedule(crop)`: wet-day projection ×1440 = real minutes. `s.NextPenProductionMinute(i)`, `PenDawnForecast.Minute/Due`, `PenNotDue`, `PenSiloForecast.Minute`, `SiloView.Minute`: realtime forecasts, not the old next-dawn label. `s.HiveCycleMinutes()`, `s.TreeStage(o)`, `TreeView.MidMinute/MatureMinute`. Fair controls should use the instance `Phase` including LegacyClosed, not raw calendar reopening. Normal desktop startup integrates the real clock before input. In V10, opening F4/Help or resting does not stop or fast-forward elapsed time. F4 weather forecast is a snapshot from map opening; legacy/debug fixtures retain the old clock copy.

The dense path still visits fields per applied minute, but deterministic bounded chunking makes it resumable; no claims that 30-day WASM catch-up meets frame budget. Lock input, expose progress, use budget/yield and observed CAS.
