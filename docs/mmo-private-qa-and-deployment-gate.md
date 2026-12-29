# MMO private QA and public deployment gate

This branch is a **development candidate**, not a live public game. The offline
`main` branch stays independent. The native client runs against the Go server
with PostgreSQL; the server currently binds literal loopback IPs and accepts
only the local `cozyfarm_mmo_dev` database. Those restrictions are intentional.
No acquired pixel-art library is committed or redistributed, and no personal
save or account credentials belong in Git, Slack, screenshots, or CI logs.

## Run an isolated native test

1. Check out the exact reviewed MMO diagnostic branch in a separate directory.
   Use a new local PostgreSQL cluster/database named `cozyfarm_mmo_dev` and a
   dedicated role. Do not point a test at an actual farm or production DB.
2. Set `COZYFARM_MMO_DEV_DSN` privately in the operator's shell. Use a literal
   loopback host, e.g. `127.0.0.1`, assigned local port and your private DB role.
   Keep credentials out of command history, shared files, and environment dumps.
   The dev server runs migrations before accepting requests; back up any existing
   QA data before changing the candidate.
3. From one terminal: `go run ./cmd/mmo-server --listen 127.0.0.1:8080`.
   Use an available unprivileged loopback port. For approved Nature testing,
   pass `--nature-asset-root <authorized-local-root>` only after asset preflight;
   absent verified art leaves Nature disabled rather than awarding unseen items.
4. From two other terminals: `go run ./cmd/cozyfarm --mmo --server http://127.0.0.1:8080 --assets <authorized-local-assets>`.
   Register separate synthetic accounts or use independent QA account imports
   described in `docs/mmo-dev-seed.md`. Keep native assets only in authorized
   local QA workspaces. Test authentic controls: separate private farms, same
   town room movement/visibility, independent channels/portal return, restart,
   and typed economy actions. Never reuse a real person's farm as a fixture.
5. Verify reload/reconnect from the actual DB, not merely screenshots. Save
   timestamps/revision/receipt assertions and the exact Git tree in QA notes.
   Distinguish programmatic native shell+TCP/WS tests from graphical tests with
   the full asset pack, and both from a physical-input gameplay session.

## Exit criteria before a release

- Each plain gameplay command is a bounded typed intention; trusted server
  state, time, pose, inventory/cost, tenure and receipt determine the result.
  Fresh requests require the current exact mode lease plus authenticated owner,
  whereas a missing/old lease can recover only an already-stored identical
  receipt. The client must never introduce a fresh UUID as a retry or send an
  unbound command to an old server. Timed tools and fishing have separate
  server-clock/input protocols. Verify CAS/rollback and restart/reconnect tests.
- Two-client graphical native acceptance: 1280 and 960 layouts, keyboard/mouse
  (and controller where advertised), modal/focus neutrality, farm/town/house
  handoffs, all supported production/shop/collection/building panels, fishing
  transitions, actual asset readiness and sensible performance. Compare to
  offline rules; no invented features or forced changes to old saves.
- Independent real PostgreSQL integration, CI, race, vet and exact-head review.
  Run sustained load/profiling after the integrated head, including malicious
  stale/foreign commands and slow/drop/restart behavior. A short 100-connection
  stress witness is evidence for that workload on that machine, not a
  production SLA, 100 simultaneous mutations, or proof of 60 FPS.
- QA seed/import is operator-only. No user-supplied arbitrary save upload or
  debug growth/coins endpoint can be exposed to clients.

## Before enabling internet access (separate deployment decision)

The existing dev binary is intentionally non-public. Do not remove its loopback
or local-database guard as a quick workaround. An operator-approved production
configuration should be implemented/reviewed separately: HTTPS/WSS with
validated certificate, explicit hostname/bind and origin policy, local/private
PostgreSQL using a non-superuser least-privilege login, secrets provided by the
operator rather than committed, separate migration/rollback/backup restore
procedure, bounded connection/room/request limits and trusted proxy handling,
authenticated login/refresh/session revoke, structured redacted metrics/logs,
health/readiness, data retention and incident response. Do not trust client
RAM, direct DB access, or forwarded IP/identity headers from arbitrary clients.
A self-hosted PostgreSQL deployment is appropriate for control and low latency,
provided the operator owns upgrades, disk/backup/restore and monitoring.
Managed PostgreSQL is a separate cost/reliability choice, not required by MMO.

Only after the selected deployment passes a load/recovery exercise and the
operator approves the exposure should a public hostname or release be created.
No public endpoint, hosting subscription or user account credential is implied
by a passing local test.
