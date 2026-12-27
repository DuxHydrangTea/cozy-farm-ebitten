# Dedicated server fishing edge (development candidate)

Enabled only by the composed cadence/town/farm server constructor. The normal
M1 handler and standalone room test transport remain unchanged. These are
local development routes under the existing loopback/desktop/no-Origin guard;
this is not a production launch or client UI addition.

All five routes are `POST`, JSON ≤512 bytes, bearer only in Authorization,
canonical exact lowercase UUIDv4, no duplicate/unknown/mis-cased/null fields,
no coordinates, zone, catch result, RNG, elapsed time or reward supplied.

- `/api/v1/fishing/action`: `request_id`, `expected_revision`, `action` (`introduce`,
  `claim`, `release`), `cast_id` (0 for intro), `confirm` (true intro/release,
  false claim). Raw immutable committed receipt; canonical owner replay first.
- `/api/v1/fishing/start`: `request_id`, `expected_revision`, `mode` (`easy` or
  `standard`). Response `{receipt: <immutable start receipt>, handle?:
  {start_request_id,generation}}`. Receipt replay does not reactivate or create
  a new runtime; a matching existing live socket may recover its exact handle.
- `/api/v1/fishing/input`: `start_request_id`, `generation`, `seq`, `down`.
  Send transitions only; sequence never advances gameplay time. Response
  `{accepted: bool}`. Stale/duplicate input never adds an action edge.
- `/api/v1/fishing/status`: `start_request_id`, `generation`. Response
  `{phase:"active",view:{phase,spot,tick,deadline,reel_round,reel_hits,
  reel_target_start,reel_target_end}}` or `{phase:"landed",catch:{cast_id,
  spot,species,quantity},receipt:<immutable landing receipt>}`. Only whitelisted
  runtime fields; never serialize River's private binding, rolled result,
  pending or seed before successful landing CAS. The terminal cache is keyed
  exact handle/socket, expires after one minute and is bounded; restart or mode
  handoff recovers the **durable pending catch** from the normal owned projected
  farm read, not by recreating the cast. The terminal cache is not a durable
  status-history API. Claim/release are independently durable/idempotent. A new
  successful claim/release clears only its matching historical terminal cache;
  a replay cannot evict a later catch.
- `/api/v1/fishing/close`: exact handle only; removes RAM attempt, never deletes
  a durable pending catch. `phase:"closed"`. Cancellation never rolls back a
  serial consumed by the successful start.

A new action requires `X-Cozy-Farm-Generation` (existing WS pose generation)
OR `X-Cozy-Town-Generation` (not both). A town client opts into WS subprotocol
`cozy-fishing-v1`; the first text frame is `{type:"town_fishing_lease",generation}`,
then the existing town snapshots. Existing town clients that do not opt in see
unchanged frames. Header value is correlation, never capability. Exact current
server socket pointer, generation, authenticated session/account/farm and the
socket's bearer must match for a new action; owner receipt replay can omit an
old mode echo. A refreshed token must establish a fresh socket for new actions.

## Authority and concurrency

Eight distinctions: account stripe (mode/write/auth), per-farm movement entry
lock (pose/checkpoint/collision), short town room witness (released before any
SQL), transient fishing controller, immutable owned storage serial/CAS receipt,
server-only landing receipt, private farm snapshot, bounded public status cache.
No room-wide or registry lock is held during SQL. Genuine stationary direction
is required (including when a held key is blocked against a wall). All accepted
fresh non-stop WS inputs run under account gate and cancel the exact active
socket's attempt before direction changes; stale sequence does not cancel. Mode
handoff/replace/logout/disconnect have exact gate-held cancellation; old socket
cleanup cannot remove successor. Ordinary within-minute farm GET does not
cancel; a new catch-up commit cancels before mutation. Generic command admission
runs only on new owner/revision callback, after receipt replay. Cadence arm while
fishing uses zero movement lease (existing tool receipt replay still wins, no
new arm), active/recovering cadence blocks fishing pose. Impact guard rejects
while active. Start publish checkpoints real farm pose, so a stationary actor
is clean; movement checkpoint cannot overlap controller's farm entry lock.

Four fixed 60Hz sharded workers, no task fanout/no queued catch-up, only 128
active/staged attempts in one instance, terminal map ≤256, per-account path
rate 30/s burst60 + existing bounded peer/auth slots. Per-frame worker checks
RAM socket/lease/pose/revision; auth periodic socket check remains existing
2s and exact bearer is revalidated one more time immediately before actual
landing Apply. No DB per idle tick or farm snapshot reads for status/input (HTTP authentication still uses its normal bounded checks). Processor
stall may cost a tick rather than advancing simulation from elapsed wall time.
Commit publishes the exact candidate only after Activate/ConfirmLand; terminal
status inserted in the same account stripe after ConfirmLand. Stale/ambiguous
write fails closed, no public result before commit. Real PostgreSQL integration,
load profiling and client integration remain separate acceptance work.

Indoor modes are not in this base. When integrating that separate lane, reject
indoor presence including grace in `fishingGate` via admission error (not before
owner receipt lookup) and reject indoor entry while `fishingActiveHeld` or cancel
under the same account stripe per chosen policy.

The TCP test uses real loopback WS/HTTP, real River domain and actual farm gate
join; QA-only town navigator overrides spawn at the existing authored pond to
avoid a long walking fixture, still uses shipped sweep. No user saves/assets.

This rebase preserves #85 tool tombstone/lease exhaustion unchanged. The proposed
conditional #84 catch-up lane is not included. When integrating it separately,
retain the `ReadBeforeSync`/account-gate cancellation callback on **actual new**
owned catch-up mutation (not no-op reads or receipt replay), and test this hook
against the conditional clock/revision logic before enabling both.
