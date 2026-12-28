# Native MMO global farm work (F2)

F2 retains the existing bag/shipment view. Click the Công việc tab (or
Tab) to switch to the farm work page; F2/Esc closes. The tab is available
only with authenticated current mode-bound command capability. No existing
shipping selection is automatically submitted. An unresolved command
returns to the shipment recovery view and uses only the same UUID replay.

- Farm processing: three actual V12 inventory recipes (wheat to ration,
  wheat to flour, milk to cheese), selecting 1/2/5/10 batches, current
  read-only PlanFarmBatch quantities and capacity. P opens explicit review.
- Daily fodder: F previews the current server day eligibility and exact
  authored ration amount; never a local clock skip.
- LocalOrder: O reviews the real current sequence, exact required lines,
  and authored reward. This is the actual farm-wide LocalOrder command;
  separate town resident orders are not impersonated.
- Watering upgrade: U reviews current level/capacity, V12 coin cost,
  resulting tier and full tank, only within the existing 0–4 limit.

Every confirmation is bound to the exact verified farm revision, live
atomic stopped witness and owner. Nothing updates local inventory, coins,
day, level or capacity before the verified server receipt and snapshot.
No offline interaction is invoked. Focus loss cancels pending review,
mode/revision/pose changes invalidate it, and no timed tool falls back to
a direct command.

Synthetic actual domain and strict receipt tests cover all three recipes,
daily fodder repeat denial, exact local order and repeat denial, watering
upgrade with actual capacity/fill and max-tier denial, and F2 work-tab
selection retaining shipment state while rejecting actions without a
live stopped lease. No actual GPU/PG claim.
