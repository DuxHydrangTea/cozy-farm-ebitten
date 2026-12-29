# FEEL-01 — MMO visual parity and realtime traffic

Base: main-mmo 798e3e548e14c7cf03861d3ed9d7a9ea2a2bfe2e. Offline main stays unchanged unless a separately proven shared rendering improvement warrants parity. No user save or production database is a test fixture.

## Player goal

Restore the responsiveness and visible feedback of offline farming: sowing, harvest, clearing, tool gestures, and natural animal/ambient motion. Avoid synchronizing cosmetic positions. Audit traffic already sent continuously and remove only proven redundant work, without compromising server-side authority.

## Authority and timing contract

- Account/farm ownership, movement authority for player interaction and shared town, collision, sequence/lease, revision, transactions, XP/currency, production, growth and lifespan are server-owned. Client coordinates are not action authorization.
- Animal, bee, butterfly and other non-interactive visual pose, idle/walk frame, flapping, wind and particles are local render state. Stable animal/hive IDs, enclosure geometry and production state still come from the authoritative snapshot. Never send these actors' per-frame positions. Interaction must use verified entity/pen ID and server-approved reach/geometry, rather than a cosmetic animal position.
- Anchor a bounded, monotonic visual-only time to accepted server time / settled simulation time and local elapsed time. Never use visual elapsed time to advance authoritative world ticks, products or research. Handle reconnect, owner/farm replacement, regressions, sleep, focus loss and reduced motion; no unbounded catch-up. Dry daytime adult livestock should walk within legal enclosure, night/heavy rain should rest.
- Separate anticipatory pose/gesture from confirmed impact. An ACK may schedule a pose; only the first matching successful committed/confirmed action may show success/reward particles. Match owner, farm, action UUID, original verified target and generation/revision. If the exact affected location is not provable from the result (aggregate counts are not tile lists), omit target-specific impact. Never use current cursor, entire preview area or unrelated snapshot diff. Do not mutate authoritative preview, calculate reward locally, write save or invoke offline Update in MMO. Age cosmetic timers locally; preserve only valid same-owner visual effects across confirmed snapshot adoption and clear on scene/session replacement. Bounded queues/dedup, no replay on ordinary resync.
- Movement V2 prediction/reconciliation should be exercised through the normal desktop entry point, not solely a test harness. Keep authoritative pose for action/collision/portal checks and separate render pose. Preserve V1-compatible negotiation/fallback only where verified and safe. Never hide transport stalls with uncontrolled extrapolation.

## Network audit

Inventory every client-to-server/server-to-client message class, cadence, idle vs movement behavior, bytes, recipient scope and authority purpose. Known starting points:
- Farm direction writer coalesces physical changes at 20Hz, repeats same direction at 500ms. Message is direction + sequence, not arbitrary client XY. Server 20Hz fixed-step and 10Hz pose event, including while stopped. Player position is needed for interaction, collision, checkpoint and reconciliation, not each cosmetic object.
- Town direction writer sends every 250ms or on direction edge, including Stop. Inspect lease timeout, freshness, gate, sequence and prediction history before reducing. Keep stop immediate, disconnect fail-closed, no resumed untrusted movement.
- Farm/town snapshot data: distinguish authoritative gameplay fields from visual pose. Verify whether any animal/bee/butterfly coordinates are actually serialized or transmitted. Do not invent a savings claim if they were never sent.
- Classify real-time (shared town movement, input/ack, critical gate/revision), event-driven (commands/receipts, inventory, construction, production/ownership changes and reload), local cosmetic (visual-only pose and effects). Keep authenticated heartbeat/keepalive separate from repeated movement if safe. For any idle suppression preserve fresh connection and due revision/ACK/gate transitions, full initial/resume baseline, bounded heartbeat, deterministic Stop edge and V2 history. Do not weaken safety or latency in order to reduce packet count.
- No protocol deletion or snapshot delta rollout without exact transport evidence and compatibility tests. An audit finding that a stream is necessary is an acceptable result; large wire/schema redesign is a follow-up if required.

## Parallel lanes

A Pauli: local visual clock, livestock, ambient renderer. Own river realtime/render helper files; expose narrow integration seam.
B Liui: cadence presentation, gesture/impact renderer, effect lifetime. Own cadence/renderer helper files; no root shell edits.
C Mai: receipt and reconnect authority tests/review, validate replay/cancellation and transport safety.
D Dux: prediction rollout and desktop movement seam; input→visible latency and reconnect/portal regression.
E Cloud: independent traffic inventory and interaction/authority audit; isolate any evidence-based traffic optimization.
F Pink: paired native desktop starter/dense QA and frame time/input measurements; exact composite acceptance.
On: scope, shell orchestration, integrate source-only patches, review and CI. All lanes pinned, report source hash/tree and focused tests; avoid duplicated full suites or overlapping files. Keep purchased assets, progress saves and credentials outside git.

## Acceptance gates

1. Exact committed action produces pose and effect once at original target; aim changes, duplicate receipts, late/rejected/canceled/reconnect and owner switch cannot create false or duplicate rewards. Durable crop/XP/inventory bytes remain server-authoritative; isolated real PostgreSQL witness where relevant.
2. Active adult animals walk in dry daytime; motion stays within enclosure and natural idle/walk/turn. Bees/butterflies continue local movement. Night/rain and reduced motion have intended behavior. Snapshot refresh does not restart cosmetics each time; bounded clock/session reset. No extra periodic network messages to animate.
3. Native desktop V1 versus V2 same fixture/route: input-to-first visible response, authoritative correction, jitter/reconnect and collision/portal checks. Record render mean/p95 and 1% low separately. Same machine, resolution, time/weather/seed and caps; report actual GPU vs software/headless distinctions. 60 fps target = 16.67ms; no unmeasured guarantees.
4. Network inventory plus measured message/bytes idle and moving for each modified stream; preserve authority and timeout/freshness, no player/other owner leak. Compatibility/stop-edge/reconnect tests required for any wire/cadence changes.
5. Integrated exact tree build and CI green, independent review of authority/presentation seams, no regression to offline branch or personal playing save. Merge normal PR to main-mmo only after gates. Do not replace the user's running local binaries or DB without a separate authorized upgrade and backup.
