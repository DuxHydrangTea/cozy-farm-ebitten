# XP-01 — Player experience and level (offline + MMO)

Status: implementation contract v1 (2026-12-29); tuning values initial, not production balance promises.
User scope: discuss and implement XP/level, **no level rewards, perks, unlocks, skill trees or gates**. Common gameplay on offline `main` and online `main-mmo`. This is not MOVE-02, Storage V2, or a deployment.

## 1. Rules and data

- One general character level; new character starts Lv1 with 0 cumulative XP. No profession-specific XP.
- Single source of truth: `river.State.TotalXP int64` serialized as `total_xp` (zero omitted if existing save/strict canonical convention permits). Level and current-in-level are derived, never separately persisted. Old saves/snapshots missing field load as 0, no retroactive awards. Do not discard an old save, silently rewrite existing balances or use the owner's real save for QA.
- Level L→L+1 requires integer `100 + 40*(L-1) + 5*(L-1)^2`. L1:100; L2:145; L5:340; L10:865. Total threshold at level L is sum of prior steps; e.g. 100 reaches L2 with 0 current XP, 246 reaches L3 with 1. Positive XP may cross several levels; surplus retained. Do not scan all levels on Draw: integer cumulative formula/binary search or bounded cache; no floating-point rounding. Technical maximum cumulative XP = 1,000,000,000,000, saturating positive awards; invalid negatives rejected on persisted decode (not treated as gameplay reward). This is an overflow guard, not an intended gameplay max level. Core handles exact thresholds, overflow, negative/unknown events and zero. User-facing level balance can change later; no unlocked capabilities.
- Existing `river.State.Level` is already the legacy watering-can/farm upgrade field (0–4). Preserve its exact semantics, validation and capacity; it is NOT player XP level. Do not rename or repurpose it.
- `CollectPenYield` supports partial drains per animal; award only when a positive pre-collection goods balance is genuinely drained in full, never for legacy goods or partial amounts. Keep existing herd order and inventory behavior.
- Shared package `internal/world/river` contract:
  `type XPEvent ...`, constants `XPCrop, XPAnimal, XPHive, XPProcess, XPFish, XPTree, XPResource`.
  `XPFor(event XPEvent, cycleMinutes int64) int64`
  `(*State).AwardXP(amount int64)` (positive only, saturating)
  `XPProgress(total int64) XPProgressView` with fields `Level, Current, Required, Total` (integer, Current relative to current level, Required is total needed for that level).
- Server & offline use the identical domain, no UI/render/client authoring XP. Call AwardXP only after a real legal mutation has delivered its completion. Add to state once in same transaction/receipt as gameplay, abort no XP when failure/rollback. No separate network XP command, client-provided amount, or client-side predicted award.

## 2. Award initial tuning
H = min(24, ceil(canonical positive cycleMinutes / 60)). Use the existing canonical catalog duration at normal 1:1 time, not wall-clock client input, QA acceleration or actual waiting/late login. Missing/invalid duration for a timed event must be identified and handled with a documented static fallback, not guessed from output quantity; use H=0 as fallback in the core, and report missing duration source in PR. Non-timed events ignore duration.
- Crop: 4 + H, per successfully harvested mature plot. Regrowing crop each valid harvest. Rice with 5h = 9 XP even if yield 100 units.
- Livestock: 6 + H per actually collected ready product-bearing animal/cycle (one event for each distinct successful cycle the game explicitly tracks; do not infer counts from output quantity). No feed/water XP.
- Honey: 6 + H per valid collection from a ready hive/cycle. Upgrade or bee animation is not XP.
- Processing: 5 + H per consumed completed batch, irrespective of produce units. If the existing implementation cannot identify cycles precisely, one award per atomic collection/drain of the actual ready lot, not each output unit; do not invent cycle counts. Partial collections must never turn splitting into extra awards (award only on actual cycle completion/last drain with no duplicates).
- Fishing: 6 per successful secured fish/catch, not bait use or cast.
- Wood tree: 4 per genuine fully removed resource tree that yielded wood; no XP on decor placement/removal or each strike. Resource node: 3 per genuine actually depleted/collected resource node. If an existing path cannot distinguish purchase/reclaim vs real resource gathering without new state, report and defer that specific trigger rather than adding an exploit.
- No XP for sow/till/water/feed, buy/sell, re-place/reclaim building/decoration, failed or duplicate actions, generic movement, sleep, automatic growth/time catch-up, login/seed/import or arbitrary item quantity. No order double-rewards in XP-01. Bulk actions sum only successfully completed events; same result as sequential equivalent, partial/rejected targets not counted.

## 3. Persistence and trust
Core saves/loads, migration and validation follow existing source versioning, canonical encoding and strict snapshot validators. Verify exact legacy saves missing XP and current saves roundtrip; new field must survive copy/clone/reset semantics and no accidental cross-owner alias. Do not store level redundantly. No destructive migration or retroactive grant; no SQL columns solely for XP if authoritative V1 snapshot already persists full state. Mai audits actual V1 snapshot format, strict validation and migration/checksum; use additive backward-compatible format only if tests prove it; otherwise propose the required version migration before integration. Storage V2 remains disabled. Online server receipt idempotence/revision/CAS, commit/rollback, owner isolation, reconnect and catch-up stay unchanged; XP must not appear twice on replay, fail commit or stale expected revision. Client consumes authoritative snapshot; UI never calls AwardXP. No auth/session/data leakage.

## 4. UI
Use existing Mộc & Lá HUD style, compact `Lv N` + bar showing Current/Required and optional `+N EXP`/level-up small feedback only after actual persisted state change. Lv1 shows 0/100. On initial load/reconnect/owner switch do not play catch-up level-up parade; repeated read/replayed receipt cannot produce duplicate notification. Do not mutate in Draw; cache derived values only by TotalXP and keep frame work bounded. Keyboard/controller existing input unaffected, text Vietnamese readable at 960x600 and 1280x720; reduced motion respected, no new menu or modal. Same common HUD on both versions; adapt MMO source only if necessary. No art-pack changes.

## 5. Parallel ownership and workflow
Pinned baseline: offline main 54684920540f2814d00d2ff8d271c4dd6bc7ace5; MMO main-mmo 779b8bb35710e74936f8585672b05503c066fe8d. Verify live heads before opening branch; keep common XP domain and UI changes identical on both. All editing branches from the correct base; do not force push another worker's branch. Source-only deltas accepted in existing private team thread if push not available; no paid assets, personal saves, credentials, binaries. Do not wait for other agents when bounded test-only stubs can let lane develop; remove stubs before composition; one owner per source file. If two lanes need the same existing file, coordinate narrow hunks or assign a single editor immediately. Never replace existing code wholesale.

| Lane | Owner | Deliverable / file boundaries |
| --- | --- | --- |
| A shared core | Dux | XP core new file, State/save/codec changes, unit and legacy regression; publish interface first. |
| B harvest/resources | Dot-Cloud | Crops, genuine resource/tree and fishing domain completion hooks/tests. No state/save/UI/transport edits. |
| C product collection | Pauli | Livestock/hive/processing collection hooks/tests. No shared state/schema or UI. |
| D MMO authority | Mai | V1 snapshot/receipt/strict codec migration and isolated PG tests for retries/rollback/tamper/account isolation. No duplicate awards; no Storage V2. Coordinate any shared save file with A. |
| E UI | Liui | Common HUD level/XP bar and level-up presentation, view-only values, native 960/1280; no award logic. |
| F QA | Pink | Independent matrix and pacing analysis; starter/dense, single/bulk, fail/retry, legacy/reload/owner, two window sizes. Use separate fixtures, no duplicate heavy full suite; wait composed tree only for native run. |
| Integration | Dot-On | Spec, exact scope/diff compose, review, CI, final native and PG gate, merge main then port common changes to main-mmo + D. |

Use installed gamedev skill router and targeted RPG/economy, save-systems, Ebitengine, game-ui-ux, networking/authority guidance where applicable. Report skill selected and concrete applied rule, not broad unrelated skill reading. Process: A publishes interface small; B/C/D/E/F start concurrently now. A/B/C/E prepare one scoped change each, D follows shared contract and can prebuild PG tests. Pair review A↔D, B↔C, E↔F. Each lane runs targeted tests once, provides exact head/tree, changed files, result, remaining blockers. Root only runs combined package/race/CI/native gates after compose; no duplicated full suite per agent. Merge qualified common work into main and main-mmo as composed exact reviewed changes; no online-only changes into main. No user confirmation bottleneck for routine scoped PRs, no auto-merge broken or unreviewed code.

## 6. Acceptance matrix
- Curve boundaries 0/99/100/244/245/246 and multiple-level award, saturating large amounts, invalid/negative, no float drift.
- Each allowed event success grants expected static XP in correct completion path, failure/no-op/wrong ownership/duplicate no grant. 100 output from single plot vs 1 output same XP; 9 plots vs same 9 individually equal; partial/failed batch exact only once. Catch-up without collection unchanged.
- Offline legacy and new save: preserve existing fields, XP only grows on actions, reload same total/level, no UI award. Fresh QA save separate from owner.
- Online actual isolated V1 PostgreSQL: valid harvest + receipt, same request replays once across reconnect, rejected revision/quantity/ownership and transaction rollback preserve XP; two owners isolated; snapshot fetch learns new XP automatically; import legacy zero. No new public XP mutation API.
- Native desktop actual renderer 960 and 1280 screenshots for zero/mid/level-up, no HUD overlap, no regressions to farm and town controls. Scripted tests labeled, no FPS or physical input claims.
- Pacing: run analytic starter / mid / large farm over consecutive real-time collection cycles with current catalog. Report XP per hour, time/number of cycles to levels 2/5/10/20; identify extreme dense farm progression. Tune one centralized table/curve only after evidence; do not add arbitrary XP penalty or rewards.
- Exact combined Go tests/vet, relevant race/PG, hosted CI green, cross-reviewed exact head. Failures/skips recorded, no claim complete before independent merge/verification. Deadline quality first; avoid rerunning tests whose exact source/fixture didn't change.

## 7. Rollout and downgrade boundary (important)

XP is an additive V12 field, not a new DB table or a version migration. New readers load legacy snapshots with XP=0; new writers preserve XP. **Pre-XP V12 writers are NOT downgrade compatible**: they may silently decode and rewrite a snapshot without total_xp. A disposable offline witness reproduced this with a pre-XP binary, changing only one coin. Do not run an old server/EXE on an XP-populated save or database even though both say V12. Before first use, back up the actual offline save or PostgreSQL database (including schema and receipts) separately, stop all pre-XP writers to that store, and upgrade the online client/server together. Keep rollback isolated: restore a pre-upgrade backup to a separate copy, never overwrite progressed XP data. Do not expose or reuse real player saves for QA. No silent reset or retroactive award. This temporary development compatibility boundary is deliberate; a fail-closed version migration would be a separate change.

Independent balance and integrated domain witnesses: ideal 12 wheat plots yield 108 XP at first 5h collection (Lv2 8/145), 200 mixed plots about 352 XP/h, 8,500 dense QA plots = 76,500 XP per 5h harvest (ideal, not normal play or a measured player pace). Regrow 24 then 11; no XP on catch-up itself. Use these numbers for a playtest, not promises. Keep formula v1 until measured gameplay pacing calls for a targeted tuning revision.
