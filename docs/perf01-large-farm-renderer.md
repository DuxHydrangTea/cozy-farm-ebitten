# PERF-01 — Large farm renderer (desktop, offline and MMO)

Status: implementation plan, 2026-12-29. This document is a proposed acceptance contract, not a claim that the optimizations have shipped.

## Baseline and scope

- Offline baseline: `main@68da8d284cdeac50b6769044b3d48d9a55aa49cb`.
- MMO baseline: `main-mmo@3be38bd8c7d009f36fc9d3a7acfe8bd6fc8cad59`.
- Map 200 × 128 tiles, tile 16 × 16 native pixels. Logical game scene 640 × 360 native pixels drawn at 2× into the 1280 × 720 logical viewport; window sizes may differ.
- Verified native DirectX desktop test, approximately 8,500 plots: walking averages 55–61 draw frames/s, p95 frame interval 22–26 ms, 1% low approximately 20–37 FPS. CPU profile: fieldsInView 35.25%, plotLayer 22.06%, DrawImage 39.61% cumulative (overlap; do not add percentages). Real GPU engine activity was measured, but the exact selected adapter was not attributed. MMO town two-client local transport is not a 50-client rendering result.
- Main bottleneck: common renderer, not a conclusion about all backend/network performance. Existing camera culling already excludes offscreen field tiles; the problem is repeated tile-neighbor resolution and small draws inside the visible area.
- Non-goals: gameplay/progression/time rebalance, save format, network or authoritative simulation changes, asset replacement, map size reduction, shipping web/production. No purchased asset files, personal saves or credentials in commits or test artifacts.

## Architecture and acceptance contract

### P1-A — precomposed exact autotile images

Reference: `internal/desktop/river_ground.go` plotLayer / fieldsInView and `internal/landground` neighborhood/soil selection. Existing dry and wet tile layers construct four 8×8 parts; dirt is expressed as four parts around a soil vertex. Cache the canonical combinations into 16×16 render images keyed by the actual source rect tuple + layer / asset identity, or use a bounded equivalent atlas. Preserve transparent edges, all source pixels, nearest-neighbor, existing pixel origins and order. Do not assume an unverified number of possible combinations. Debug trace still reports the original source parts; use legacy path if needed. Cache GPU resources per renderer/asset set, not process-global mutable state. No GPU readback in normal gameplay.

### P1-B — static soil chunk cache

- 16×16 tiles per chunk (256×256 px), grid up to 13×8 chunks. Cache only dirt + dry + wet soil, separate from animated terrain, crops, props, actors, wind, lighting, UI. Render each chunk in local native coordinates with sufficient one-tile halo, crop to owned output region so half-tile soil vertices align across chunks and no seam is double-drawn. Preserve all-dirt-before-dry/wet order in the chunk. Apply the existing scene tint and camera offsets when drawing, not when baking.
- Exact bounded visual signature: field presence, bare flag, wet predicate (Moist > 0), neighbor bits, asset/content identity. Never key a soil image on crop growth, player pose, farm revision alone or snapshot pointer. Compare actual visual key for visible chunk + halo, not hash equality alone. Reused state or snapshot replacement must yield the same imagery when keys match and invalidate changed boundary chunks. Offscreen dirty areas can rebuild lazily when they become visible. Never skip a necessary update to improve FPS.
- GPU resources are created/disposed on the render thread. Prefer new immutable bake image per dirty chunk over repeatedly mutating an already-used source. Bound cache memory and number of builds per frame (initial budget e.g. 2, tune by measurement); visible dirty/cold chunk that is not ready renders exact old tiles immediately instead of stale image or blank. On cache miss/fallback, preserve the original layer order and clip correctly. Keep complete legacy fallback selectable for A/B and diagnostics. Stress LRU eviction and repeated viewport/owner switches; no resource leaks.
- Full map one RGBA layer is at most ~26 MiB pixel data for full 104 padded chunks (actual GPU/atlas overhead varies); start with 16–24 resident chunks (~4–6 MiB raw pixels per layer), report memory and rebuild cost. No whole-map framebuffer rebake, no cache serialization into saves.
- Export JPEG: keep original full-world rendering path for first release; do not silently omit offscreen chunks or change static export animation behavior. Test exact scene parity. Tile inspector/debug uses legacy method or equivalent exact source trace.
- The camera, interaction targets, collision geometry, lamp/night tint, crop animation, render depth, save bytes and MMO authoritative state must remain unchanged.

### P2 — additional scaling, only after P1 profile

Spatial index for freestanding objects/resources/animals using chunk membership for actual visual bounds/footprint, duplicate suppression, stable original ordering and stable depth sort. Compare index candidate set and rendered order to existing scan including tall roof across viewport, oversized custom pen region with house offscreen, movement/rebuild, IDs and transparent/selected object logic. Do not use index for simulation unless separate reviewed task. Animation LOD may skip or sample **visual-only** offscreen effects; no authority/care/growth scheduling changes. Do not remove necessary visuals or mute game features. Keep separate PR, benchmark dense-object case (1,400+ objects) and activate only when measured benefit and exact visual contract pass.

## Parallel lanes and integration

| Lane | Output | Owner |
| --- | --- | --- |
| A | precomposed soil helper, optional atlas and exhaustive pixel tests; agree API with B | Liui |
| B | chunk render cache, exact keys, invalidation, LRU and legacy fallback; own fieldsInView integration | Cloud |
| Q | native benchmark harness, A/B data, profile and GPU memory measurements, source-only | Pink |
| P2 | independent spatial index prototype, correctness and benchmark, check MMO snapshot invalidation | Pauli |
| R | independent pixel oracle and mutation/reload/debug/export regression tests; peer review A/B | Mai |
| Integration | contract, exact head review, CI and desktop hardware witness, merge common changes on both branches | On |

Work from exact baseline on isolated feature branches; share source-only patches/test fixtures through existing authorized team workflow. Do not block A/B independent development: settle helper API first, B may initially use existing quarter-tile renderer to build chunks; integration A then B. Shared production files have one editor per lane. A and B can be measured separately. R/Q test as artifacts become available; no second parallel implementation of the same renderer. P2 benchmark independently but do not merge just to finish work. Offline PRs target main; common changes port to main-mmo without merging online-only code to main. Explicit review + CI + native QA before merge, no production deployment.

## Gates

1. Unit: exhaustive source-rect selection/opacity/neighbor variants, map outer edges, negative/odd camera offsets, dry/wet transition, bare/clear/plant, exact key comparison/neighbor halo/eviction and fallback; no false invalidation on same visual state across snapshots.
2. Native baseline-vs-candidate pixel equality, same asset set, map, camera/frame/time/weather; chunk border crossing, pan/sharp jump, night/rain, mixed soils, objects on top of terrain, crop movement, debug target, full farm export. Compare exact pixel region including seam; no compression artifacts used as pixel oracle. Full regression test for crop and save authority.
3. Desktop performance: identical valid starter and dense 8,500 plot fixture (plus dense object stress separately) and window sizes 960×600 / 1280×720; same hardware/renderer, power/VSync/refresh settings. Perform 5–8 s warmup then at least 20–30 s idle/walk windows, ≥2 matched repetitions, record actual draw/swap/display metric and frame p50/p95/p99, 1% low = reciprocal mean slowest 1% frame intervals, CPU Draw/Update profile/allocations, GPU utilization/memory and RSS. Separate cold cache, dirty rebuild, teleport/reconnect, export timing from steady render. Debug draw command counting via `ebitenginedebug` build tag; do it in a separate run. Use test-only instrumentation, not permanent per-frame profiler/logging. For 60 FPS steady-state target: average ≥60, p95 ≤16.7 ms, 1% low ≥50 FPS; do not claim acceptance if target hardware or cadence is unverified. Do not manufacture metrics with a low frame cap, disabled animation or missing art. Compare actual graphics output and original state hashes.
4. Full relevant tests/vet/Windows build, independent code review and no regressions. Retain rollback via legacy renderer for first integration. If performance target is missed, report measured bottleneck and proceed to P2 or measured next step, not unbounded refactor.

Reference: [Ebitengine Performance Tips](https://ebitengine.org/en/documents/performancetips.html), [Ebitengine v2.10.7 API](https://pkg.go.dev/github.com/hajimehoshi/ebiten/v2@v2.10.7). Ebitengine can batch compatible successive draw calls internally; count actual GPU commands separately from API call count.


## P3 follow-up — measured post-P1 bottlenecks (2026-12-29, 09:14 ICT)

P1 composed exact MMO candidate `4fe4eb1c40fe2e7ae1a1dc4834033cbae55eb8bc` (tree `0be49ff6076b6c744aedfa928105f45655f80f8a`, draft #105); corresponding common-only offline tree `79eeaafed115c4ae249d64761e5fbd427888c532`. Independent 769/769 CPU sweep, native Windows DirectX atlas/chunk parity 4/4, independent Linux native oracle 6/6, full export raw byte hashes equal baseline in day and rain/night, CI #105 success. These are not hardware throughput claims.

First matched real Windows Pink QA 30 s sample (8 s warm-up, 8500 plots, 1436 objects, fixture SHA256 `a7d07b48a36bb077abf77633892f75e81785e274e8a554df04876c8869fc3242`, offline 1280x720, DirectX, vsync off, idle): baseline 41.37 final-frame callbacks/s vs candidate 80.90 (+95.5%); p95 38.17 -> 23.16 ms, 1% low 13.33 -> 25.97 FPS. This heavier fixture is NOT the earlier bare dense benchmark. Single matched pair only; repetitions/other scenarios pending. No merge yet because p95 and 1% low remain below target.

Separated post-P1 offline profile: 30.02 s wall, 28.35 s CPU samples. Cumulative (overlapping, not additive): ground 26.03%; drawFarmFieldHUD 24.48%; farmWorldBadge 22.65%; vector.FillRect 23.84%; drawFarmScene.func3 10.90%. Soil no longer among top 30. Candidate alloc ~418359 bytes and 4438 mallocs/final-frame (same sample); compare allocation per frame, not only per second, since FPS nearly doubled.

* P3-A (Liui): replace repeated 4 or 5 opaque fills per ripe/water badge with renderer-owned immutable exactly equivalent 1-blit sprites. Preserve pixel geometry, original colors, draw order, clipping and UI visibility, integer/odd camera, nearest filtering, original fallback. Assert byte-level old/new output even over actual backgrounds. Scope river_farm_panel.go plus isolated helper/tests; no signal/threshold/gameplay changes.
* P3-B (Cloud): independent prototype of static grass/terrain base chunk, coordinate shade exact; separate dynamic porch, animated water/flowers, pen rim/joins and overlay layers. No tint quantization or stale art. Keep chunk lifecycle bounded, original painter for debug/export and fractional alpha cases. Validate pixel parity and measure improvement before production adoption; don't duplicate P1 cache or alter user art.
* P3-C (Pauli): profile and isolate crop/visible-depth allocation (drawFarmScene.func3) and reduce per-frame churn only if measurable; keep P2 spatial index test-only (0.092 ms absolute saving) unless fresh profile materially changes conclusion. Stable order and actor authority intact.
* Mai: independent dirty simultaneous wet transition (>2 dirty chunks) first mixed frame and transient timing, P3 parity/regression review; Pink: consistent native benchmarks, call count and actual cache witness. On: source integration/CI, direct hardware repeat, publish only reviewed common patches to both branches.
* Keep P1 isolated and validated while P3 work proceeds. No change to farm simulations, persistence, authority, existing saves, assets, unrelated online behavior or branch boundaries. Report steady and cold/dirty/reconnect/export separately. Re-test full image, user-facing HUD behavior and frame gates on exact composed candidate. Do not claim 60 FPS stability solely from average.
