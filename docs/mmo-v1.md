# Cozy Farm MMO V1

## Goal and scope
- Desktop Ebitengine client only. Offline `main` remains independent. All MMO work branches from and targets `main-mmo`.
- One account owns one private farm in V1. A shared town has channels with at most 50 active players per channel; different channels are isolated. No PvP, trading between players, guilds, shared farm editing, or public hosting in M0/M1.
- Preserve V12 gameplay/content/economy; server is authoritative. Do not write to or import existing offline saves into the online economy.

## Architecture
Go modular monolith with separate server entry point and domain packages reusable without Ebitengine rendering. PostgreSQL stores authoritative durable data, HTTP JSON handles authentication, account/farm state and durable commands; WebSocket handles ephemeral town presence and movement. The desktop renderer remains 60 FPS; target server movement simulation 20 Hz and snapshot/delta 10 Hz, interpolate on client. Store presence in RAM, not in PostgreSQL on each frame. Do not introduce distributed services until measured need.

## M0 contracts
- Versioned routes: POST /api/v1/auth/register, /auth/login, /auth/refresh, /auth/logout; GET /api/v1/me, /farm, /town/channels; POST /api/v1/farm/commands, /town/join; WS /api/v1/town/ws. Routes under the same prefix.
- Command: request_id (UUID), expected_revision (nonnegative integer), type, payload (typed, validated). Result: revision, server_time (UTC), result. Stable error codes UNAUTHENTICATED, FORBIDDEN, STALE_REVISION, REQUEST_CONFLICT, INVALID_ACTION, BAG_FULL, CHANNEL_FULL. Reject unknown types/malformed or oversized payloads.
- Request identity is scoped to farm, paired with a deterministic SHA-256 hash of canonical validated command. Owner authorization checked before any receipt lookup. Same request ID and hash returns exact prior result, even if revision has since changed; different hash conflicts. On timeout, client retries same ID, not a new command. Stale revision requires read of fresh state before a new command. Transient failure never produces a successful receipt.
- Client sends intent, not coin balance, prices, production, timestamps, or ownership assertions. Server clock and domain determine elapsed simulation and outcomes. Validate coordinates, collision, distance, inventory, caps, ownership, cost and cooldown. Atomic transaction for snapshot/receipt/revision and any ledger effects.

## M1 auth and persistence
- Register/login/logout/refresh, unique normalized username, Argon2id password hash, opaque short-lived access and rotated refresh tokens, server-side expiration/revocation. Never store plaintext passwords or refresh tokens; never log credentials. Bound attempts, generic login failure, validate lengths, rate limits, TLS in real deployment. Local test only by default. Client needs safe token storage or session-only behavior; no token in repo, logs, URLs, game save.
- Postgres via database/sql + pgx/v5, pinned dependencies. Migrations versioned, transactional where supported; environment configuration, no checked-in secrets. Private PostgreSQL listener only.
- Proposed accounts UUID/username_norm/password_hash; sessions refresh_digest/expiry/revoke; farms UUID/owner unique, snapshot BYTEA (raw versioned JSON), schema_version, revision, last_simulated_at UTC; command_receipts PK(farm_id,request_id), request_hash, base/result_revision, response bytes. SQL constraints, owner checks, row lock/revision CAS; Apply mutation and receipt commit together. Immutable receipt result. Use transaction timeout/context, rollback on failure. Fake repository for unit tests, real PostgreSQL required for acceptance.
- Start new farm once, idempotently. GET /farm returns own read-only snapshot; no action accepting arbitrary client snapshot. Catch-up on open/commands using persisted last_simulated_at and server UTC, preserving current V12 timing and limits. No farm simulation of all tiles at server tick rate. Restart/reconnect must not create resources or rewind time.
- Client login/register, choose character, load farm, pending/retry/reconnect/errors. Never overwrite local offline save; no gameplay actions against fake/offline data in an online session.

## M2 authoritative farm actions
M0/M1 prove seed/water/harvest through command path. Expand construction, movement, shops, livestock, hive, processing, inventory and shipping. Each existing domain rule gets a server-side command and repeat/revision/concurrency tests. Keep the player experience equivalent to desktop offline. Offline catch-up uses same deterministic domain rules, bounded work; test long elapsed and clock regressions.

## M3 shared town
A server-side channel allocator limits 50 active sessions. Join/leave/reconnect and capacity accounting synchronized, no overbooking; full channel returns CHANNEL_FULL and alternate selection. One active connection/player; authenticate on connect, validate session membership. Validate movement with server collision, speed, sequence and bounds. Broadcast only channel peers / nearby relevant deltas; no private farm/credential data. Server authoritative position, client interpolation; remote avatar actual sprite and idle/walk animation. Channel selector and reconnect/leave UI.

## M4 acceptance
- Unit tests plus true PostgreSQL integration: rollback, same-ID retry, conflicting payload, stale revision, ownership cross-account, restart/crash before/after commit, duplicate registration, token expiry/rotation/logout, invalid/bounded inputs, backup/recovery.
- At least two independent native desktop clients: registration/login, distinct farms, actions and restart persistence, no cross-account access; disconnect/retry does not duplicate currency/items. Actual native captures at 960×600 and 1280×720.
- Shared town 50 clients per channel, 51st cannot overfill; additional channel, reconnect and cross-channel isolation. Stress 50/100 simulated clients with measured latency/CPU/memory, 60 FPS rendering on target desktop, 1:1 economy time and large farm catch-up. Do not claim 60 FPS or load support until measured.
- Source-only CI and exact-head independent review. No public purchased assets, player saves, private credentials, hosting provision, or exposed ports.

## Work lanes
- Pauli: mmo/storage; DB migrations, repo contracts, CAS/receipt/session storage, real-PG integration.
- Cloud: mmo/domain; pure server domain, deterministic clock, ownership/revision validation, snapshot and three representative commands; then M2.
- Pink: mmo/client; auth/login/register, load/selection, reconnect/mock transport, desktop.
- Liui: mmo/town-client; channel UX, nameplates, idle/walk animation/interpolation from mock remote snapshots, no new art required.
- Mai: mmo/qa; independent threat model, test matrix, two-client/50/100 load/recovery, review.
- On: mmo/protocol; typed versioned API, server bootstrap/auth HTTP, WebSocket room service, integration/CI/run docs.
- Branch from exact `main-mmo` only. Separate PRs with focused tests and stable interfaces, never merge MMO to `main`. Merge lanes in dependency order; report blockers immediately, do not wait indefinitely. M0/M1 first; M2/M3 integrate thereafter. 

## QA account seed (dev only)
Use only each agent's prior QA farm, never the user's personal save. Local manifest fields: username, farm_name, save_path, expected_sha256, source_version, import_id. No password in manifest; read secret from environment or standard input. Default dry-run; explicit --apply and --backup-dir. Validate exact bytes/checksum and V1→V12 migration before import. Preserve layout/IDs/stock and converted currency, immutable source backup, dry-run reports counts. Atomic account/farm/import receipt; replay same import ID and hash returns prior receipt, different hash or existing account/farm rejects without overwrite. Commit only example manifests and source; actual manifest, saves and secrets remain local.

## Concrete M1 transport
Auth register/login: {username,password}; refresh:{refresh_token}; logout authenticated bearer revokes session. Auth response {access_token,access_expires_at,refresh_token,refresh_expires_at,account:{id,username},farm_id}. /me {account,farm_id,appearance_id} with default appearance. /farm {farm_id,schema_version,revision,server_time,last_simulated_at,snapshot} where snapshot is a JSON object. RFC3339 UTC. Username ASCII 3–32 lowercased; password 12–128 UTF-8 bytes without trimming. Argon2id PHC with bounded KDF concurrency, per-IP/account rate limit and dummy work for unknown accounts. Tokens 32 random bytes base64url; SHA-256 digest persisted, rotate refresh. Client RAM tokens only in M1. Sow payload row,col,crop_id (stable numeric ID 0–27); water/harvest row,col. Validate reach and position, no teleport. Client cannot set yield/coins. Error envelope {error:{code,message}}.

Town snapshot {type:"snapshot",channel_id,sequence,server_tick,peers:[{public_actor_id,display_name,x,y,facing,motion,appearance_key}]}; native pixel coords, facing up/down/left/right, motion idle/walk, appearance_key default. Movement request {type:"move",seq,direction} with up/down/left/right/stop. No client coordinates. Channel objects {id,online,capacity}; join request {channel_id}, response {channel_id,public_actor_id}. Interpolate 150ms and reset on channel change. 

Do not apply a deadline to quality. PostgreSQL local dev/private server network, no third-party DB dependency or public database port. Report measured results (not projected claims). Target 100 simulated concurrent users across two channels, p95 durable actions <150ms on same host/LAN; benchmark write/read/room separately.