# LIVESTOCK V1 — Lifecycle, real-time and retirement

Base: main `023fc9e`; desktop native only. This spec records the owner-approved direction and the engineering team's initial balance. No new species, custom juvenile art, changing prices, breeding, death animation, health, water or affection systems.

## Rules

- Purchased hens and cows begin Juvenile, each occupying one existing pen slot and using the original sprite. Existing animals, including three starters, begin Adult on valid upgrade/first start.
- A hen needs two successfully fed 6h care events (12h); a cow three 8h events (24h). Each funded care event spends one ration. Feed shortage skips that event, not accrued progress; no catch-up debt. Trough first, covered auto-silo second, stable rotating priority shared with adults. New purchases conservatively round the first deadline up by at most one minute.
- The final juvenile meal matures the animal at the actual event boundary, producing no item. The full normal hen/cow production period starts then. Adults retain one egg per 6h or one milk per 8h, three products per animal maximum, one ration per funded product. Missing feed/full storage skips the cycle as in V10. Existing per-farm production rules remain canonical.
- Adult production lifetime: hen 14 real days, cow 21. Clock runs even offline and is independent of hunger/full storage. Exact expiry wins over a coincident product event; no ration or new output. Retired animals remain owned, retain goods, and occupy a slot until deliberately retired. A player may collect goods first, then confirm **one specific expired animal** with no goods for retirement. No fee, income, auto-removal, or removal of living animals. Remaining trough feed stays at the pen and can be used by replacement animals. No ID reuse; stale/cancelled/replayed tickets are rejected. No fence layout requirement to retire an already expired animal.
- Near expiry warning at <=24h. UI reports stages with icon/text, progress (meals achieved/required), next event, life remaining, goods, feed; purchase preview earliest maturity and first product. Preserve standard/custom pen tiers and existing art, verify VI/EN and 960/1280 keyboard/mouse. Views are read-only, never advance in Draw.

## Save and time

- Save V11 explicit lifecycle schema/marker; preserve V10 reader compatibility in the new binary, but older binary must reject V11 before writes. Existing V10 herd is granted full adult lifespan on the reconciled upgrade moment; retain existing IDs, feed, goods, pending production deadlines, other farm systems. Old V1–9 use existing real-time migration then V11, with independent exact pre-upgrade backups and observed CAS. Any failure leaves prior durable data intact. No test on player saves.
- UTC realtime cursor remains source of truth; stored logical minutes are anchored to UTC by existing V10 clock; no DST/time-zone rebase. Catch-up one-shot/chunk/reload must be equivalent. Events are care due or expiry, exact minute. Age is independent of simulation frame rate. Retired next product due is zero. Markers and deadlines are validated on load. A retired herd cannot downgrade.
- Forecast counts funded meals separately from product count; growth includes maturation; expired animals no feed. Read-only projection covers staggered events, silo delivery and expirations. Products remain collectible even in an overcrowded or open pen.

## Shared API (L1 domain, L2 UI, L3 forecast)

`AnimalLifeStage` = legacy, juvenile, adult, retired. `Animal` adds `LifeStage`, `GrowthMeals`, `MatureMinute`, `RetireMinute`. `PenAnimalLifecycle(i)` returns value views with growth required, due/retire minutes, minutes until next event/expiry, near-expiry. `PenLifecycleRules(kind)` returns purchase timings. `QuotePenRetire(ref,id)`, `BeginPenRetire(ref,id)`, `CommitPenRetire(ticket)` mirror existing one-shot pen actions; cancel and replay fail closed. Forecast statuses grow/mature/retire/retired; counters Fed, Growing (incl. Maturing), Maturing, Retiring, Producing exclusively adult output.

## Roadmap (not implemented here)

Pigs: 18h growth via 3 x 6h meals, 10 days lifespan after maturity, no periodic product. A single confirmed live sale or meat transaction consumes one mature pig; preview exact price/yield and fail if bag full; no graphic animation. Prices, species/colour variants and pen design belong to another spec.

## Acceptance lanes

L1 domain/save/realtime/feed, L2 UI, L3 forecast/capacity/stress, visual review + independent QA. Migration V10 and old raw saves, strict old reader no writes, backup/CAS, maturity/expiry exact boundaries, mixed juvenile/adult shortage and silo, stored goods/bag full, retirement/replay/rebuy, feed surplus, pen shortage and 30-day offline equality. Final Windows desktop build/test/vet plus actual asset screenshots and independent exact-head review; no web publishing or purchased assets committed.
