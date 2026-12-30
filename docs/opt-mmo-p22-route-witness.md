# OPT-MMO P2.2A: exact route witness (no migration)

## Scope

The current online tool impact decodes, validates, applies, encodes and then decodes the committed snapshot for movement publication. Each load calls both `preserveLegacySurfaceRoutes` (all entrances plus farm portal) and `Routes` (all entrances). A repeated boolean keyed only by `structureEpoch` is unsafe: real fractional feet seed swept routes, and exported geometry can change without that epoch.

This PR keeps every JSON/schema/cursor/economy validation and the existing post-commit decode/normalization. Only the immutable route proof is carried through the tool transaction and the successful non-replayed publish. The proof requires exact exterior feet, ordered object kind/foot/offset/tree type/custom-pen geometry, loaded immutable content identity, footprint catalog, surface-catalog identity/enabled bit and exact resource deltas. The index and surface occupancy are rebuilt and validated before comparing. Any mismatch reruns BFS. Town/interior and >4,096 objects use cold fallback. Fields, coin, bag and time are still validated; they are not routing inputs after the existing surface occupancy checks. Preview/place/restore checks do not use the memo. Default `ValidateLoaded` is unchanged, so this opt-in server tool optimization does not need a gameplay/visual backport.

A successful all-doors+portal traversal proves the weaker all-doors requirement at the same exterior feet. If only the portal is blocked, ordinary validation keeps its existing all-doors semantics; a later load still performs full legacy surface-route recovery. Any mutable topology or pose change invalidates the old proof. A detached realtime chunk can carry the proof only as a hint, never the source State. Error, uncertain commit, replay and stale CAS retain existing reconciliation behavior. No client-supplied witness is accepted.

## Measurement

Optional authorized sanitized 631,134-byte fixture (5,624 fields, 1,185 objects) kept outside Git. On Linux CPU, alternating exact baseline `47d5e6e` / candidate, 3 rounds of 20 independent successful reachable harvest impact + actor-decode, same fixture/time: median iteration 52.48 -> 35.33 ms (32.7% reduction), before final minor witness-bound/default-path changes. This is CPU-only; no end-to-end action latency, FPS or database savings claimed. Benchmark:

```
COZY_P22_FIXTURE=/authorized/local/farm-snapshot.json go test ./internal/mmo/domain -run '^$' -bench BenchmarkPauliP22ImpactAndPublish -benchtime=20x -count=3
```

Test byte-equal result/snapshot and loaded view between cold/warm paths at same cursor and one-minute catch-up, direct object/offset and fractional-foot changes, a closed rail added without epoch change, and same unchanged topology with feet moved inside the closed rail. Retains existing off-center pen and surface node recovery tests.

## Deferred design for review: lightweight pose checkpoint (P2.2B)

Do **not** mix a pose-column migration with this change. A revision-only CAS is insufficient when pose updates intentionally do not advance the gameplay revision. Proposed separate design:

1. Store an optional atomic pose sidecar (`x`, `y`, `pose_version`, UTC observation) tied to the same farm row and exact snapshot revision. Separate monotonic pose version is required. Existing rows decode unchanged; old writers must fail closed or be retired before sidecar writes start. Rollback requires quiescing writers and materializing sidecars in canonical JSON, not simply running an old binary.
2. Under the existing account/farm/DB row gates, validate owner/revision/pose version and exact authoritative swept pose. The current `CheckpointPose` may restore surface nodes. A lightweight write is legal only if a validated transaction proves no durable non-pose effect; otherwise use the existing full revision-incrementing transaction. Do not infer this from a visual cache or client coordinate. Initial safe implementation might still load/validate raw JSON; measure TOAST write savings before optimizing reads.
3. Every full snapshot read/command/catch-up/seed/export/reconnect must either materialize the exact current sidecar or fail closed. Full gameplay mutations must atomically consume/clear or rebase it; concurrent pose updates use `(owner,farm,revision,pose_version)` CAS, including across server processes. Conditional view tokens/read floors also need the pose version (or a separately negotiated authoritative pose channel); unchanged revision alone cannot prove the full view unchanged.
4. Define durable idempotency for internal checkpoint request ID/hash and uncertain commit/replay. Do not treat an ambiguous success as authority or blindly reissue a different pose. Keep current receipt retention and ordinary command hash/revision semantics intact. On stale/unknown proof, stop/suspend and perform the existing exact DB recovery.
5. Gate activation default off until migrations, old/new readers, concurrent writes, commit-response loss, restart, surface respawn, clock/cursor, V1/V2/V3 and 28s checkpoint tests pass. Compare exact PG row/TOAST IO and native jitter on a disposable fixture. No receipt/session deletion authorized by this lane.

Direct adoption of a post-impact mutable `State` is also deferred. The old post-commit `Decode` applies load-only normalization (fishing binding, surface deferral, old contact, garden settling, hotbar, transient state). A direct pointer handoff needs byte/state/authority differential proof against fresh `Decode` for all successful mutations, failure/replay/uncertainty and catch-up. This PR deliberately retains that decode, eliminating redundant route traversal rather than silently discarding validation.
