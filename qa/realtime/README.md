# REALTIME V1 / C3 — independent QA, baseline 4040eb9

This is a QA-only source lane, not a game implementation. No save, licensed art,
credentials, or executable is committed. Run generator only on the exact **V9**
baseline (4040eb9, tree 44da23a), with a new isolated output directory.
Existing default tests skip these opt-in fixture generators with no env.

```sh
export MAI_REALTIME_FIXTURES=/absolute/isolated/qa
export MAI_REALTIME_STRESS_PATH="$MAI_REALTIME_FIXTURES/stress-10k-300.json"
go test ./internal/save -run '^TestMaiRealtimeBaselineFixtures$' -count=1 -v
go test ./internal/save -run '^TestMaiRealtimeStressFixture$' -count=1 -v
go test ./internal/save -run '^TestMaiRealtimeBaselineReadDefaultRegistry$' -count=1 -v
python3 qa/realtime/oracle.py
```

The generator uses existing baseline save-test helpers for old-format codec
witnesses, and actual game APIs for a rich V9 fixture. Coins/materials and
targeted crop stage/moisture values are explicitly synthetic QA setup; the
sample is not a user's progress. The stress generator places pens and buys
animals/seeds, cultivates/paints plots via actual gameplay API, validates the
route and all pen layouts, and requires 10,000 fields/300 animals.

## Baseline facts and acceptance (candidate adapter after A1/A2 contract)

- V1–V6 legacy wire stock length 26, V7/V8 length 27, V9 length 28; native and
  memory record both open without rewriting on baseline. V1 pre-economy raw
  backup exists, remains byte-identical when migrating a V9 primary, and a
  distinct V9 backup must be made before V10 write.
- Rich V9 fair/stall open at logical minute 9180: reserved eggs/flour,
  special order, stall escrow, pinned resident order, garden contribution,
  room, warehouse/silo, planted tree and two actual hives. Full bag at fair
  closing leaves unreturned escrow. Later rich fixture at minute 10439:
  wallet 19085, shipment = 3 eggs, old paid day = 6, last forage day = 6,
  transaction seq = 16, old fair reservations, uncollected stall revenue 42,
  silo 100; two station jobs, orchard .799999/.8/.800001/.92/1 and actual
  reap reset .8. At minute 10440 after baseline dawn, wallet 19100, shipment
  cleared, new paid day 7 and receipt 15 (3×5), transaction seq remains 16.
  These are **baseline** witness values, not new balance promises.
- Late-open market at 16:59 on fair day has historical stall sales and active
  fair escrow. Align to 08:59 or 20:30: no automatic sale/claim/reopen, keep
  immutable IDs/timestamps/score/claimed flags/slot+unclaimed revenue; close
  legacy session without replay; retain returns and lawful manual rewards.
  Carry consumed daily entitlement to mapped day, do not re-sell a used slot.
- V1 first logical care-day -1 (05:59), consumed forage and pending shipment:
  map to day 0 if real local time already passed 06:00, preserve entitlement
  and sentinel distinction, no payment/forage grant just from migration.
- V10 migration at sampled UTC 05:59:59 or 06:00:01 ICT must preserve
  everything durable including prior receipt/ledger/phase; migration itself
  cannot settle a dawn. Distinguish logical care day from Unix minutes;
  expected next 06:00 comes from explicit civil/logical anchor.
- Independent oracle verifies real elapsed duration, orchard phase-local
  progress, no future product debt, exactly-one logical dawn payout; configured
  durations are parameters and provisional until Dũng approves balance.
- In integration, compare batch catch-up to minute/event replay for 1h/5h/24h,
  week/30d and across dry→rain→dry; early expiry, caps, food shortage, ready
  and pending jobs, stall/fair/yard/garden ledgers must remain consistent.
- Fork two observed writers from exact V9 bytes, migrate concurrently. One
  wins; the loser cannot alter primary, old backup, V9 backup or cursor. Repeat
  crash before commit, after commit/reload, equal UTC, backward time, timezone
  change, hidden tab/Windows sleep-wake. Current V9 reader must reject a
  candidate V10 copy with no primary or backup byte changes.
- Fishing cooldown real duration preserved, pending catch/replay invariant;
  visitor travel 40px/s rather than 1.33; sprite pace independent of wall
  minute; 20:30 ICT player can purchase/sell with agreed local shop policy.
- Native Linux Go, WASM/Node, isolated browser and Windows interactive tests
  are separate gates. Do not label baseline fixture generation as V10 PASS.

No raw fixtures belong in Git. The generator should stay reviewed as QA source
only; after the new schema/API is available, write a separate adapter that reads
the existing isolated raw artifacts, not regenerated V10 inputs.
