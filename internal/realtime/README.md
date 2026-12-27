# REALTIME V1 A1 — clock core contract (QA only)

This pure package does not change the production game loop or its saves by
itself. A2 owns V10 migration/production; the integration lane owns save
transactions and the application update loop. No balance value is embedded
in the clock.

## Units and invariants

- `ClockSource.Now()` reports a UTC instant. `SystemClock` is local-wall-clock
  offline; `FakeClock` is deterministic and can be explicitly set or advanced.
  A future authoritative server supplies its own implementation and must not
  trust a client-supplied observation for production.
- `Cursor.AnchorUnix` and `Cursor.AppliedUnix` are whole Unix **seconds**.
  `AnchorUnix` is an absolute minute boundary; `AnchorMinute` is the River
  *logical* game minute (int, portable to WASM), not Unix minutes.
- `LogicalMinute()` reconstructs the applied logical minute. The stored
  `State.Minutes` MUST match it: call `ValidateStateMinute` after load and
  after a candidate transaction.
- The farm's timezone is a **persisted fixed offset** (`Vietnam` =
  `Asia/Ho_Chi_Minh`, UTC+420 minutes). V1 intentionally has no DST changes.
  Changing the OS timezone does not change the farm clock or dawn. Future
  server farms may use a different validated fixed offset at creation.
- `CareDay(m)` matches River: -1 before minute 360, then
  `(m - 360) / 1440`. Display day and care day are different at midnight.

## Migration

`NewCursor(oldMinutes, clock.Now(), realtime.Vietnam)` returns a cursor and
`Migration{OldMinute, NewMinute, MinuteShift, CareDayShift}`. Aligning the
wall-clock minute of day preserves the old logical care day whenever it is
representable. The sole exception is a legacy pre-first-dawn care day (-1)
migrated at/after 06:00, where the logical minute would be negative; the
migration result explicitly reports CareDayShift=1. The migration owner
rebases real day ledgers and minute timers, preserving sentinel semantics
and phase/remaining duration; it must not run dawn during migration.
`MinuteShift` is not a universal timer conversion when production rules change.

Examples (ICT):

- At 05:59:59, the next actual second crosses 06:00 and yields one minute.
- At 06:00:01, migration aligns to 06:00 and no dawn is replayed. The
  next eligible dawn is tomorrow.
- Legacy relative progress is migrated explicitly; no historical time is
  granted from before `AppliedUnix`.

## Reconcile

Given an observed state+cursor, calculate a bounded plan without mutating
either:

    plan, err := cursor.Plan(clock.Now(), 60)

The caller applies `plan.Minutes` with the new settlement rules to a
candidate copy, checks `plan.After.ValidateStateMinute(candidate.Minutes)`,
and commits candidate state + plan.After together under observed-revision
CAS / a single database transaction. A failed transaction discards both
candidate and cursor; retry from the last committed snapshot. A stale
browser tab must reload rather than overwrite. Never save the new cursor
separately from its economic effects.

`plan.RemainingMinutes` supports progress and bounded scheduling. A partial
plan's After stops at the applied minute boundary; a complete plan includes
the elapsed fraction in whole seconds. Multiple chunks to a fixed observed
UTC instant end at the same cursor as an unbounded plan. For performance,
the integration may pin that observation through a catch-up session and
update again once caught up.

If local UTC goes backwards, Plan returns ClockBackwards=true, zero minutes
and the original cursor. Freeze production until observed UTC reaches the
high-water mark; do not replay or move care days backwards. Offline clock
manipulation cannot be fully prevented. `AppliedLocalTime` reads the settled
calendar time for UI, not the animation clock.

## QA and limits

Tests exercise every minute of a local day across 10 legacy timestamps;
UTC offset parity; 1h/5h/24h/7d/30d chunk parity; migration either side of
06:00; JSON roundtrip; rollback; a toy transactional crash/revision oracle;
invalid or corrupt clock fields and portable logical-minute overflow.
The toy oracle does not replace actual Windows/IndexedDB CAS, migration
backup, or independent domain production tests. The pure package does not
add a runtime dependency on a database or a network. No assets or actual
user saves are included.
