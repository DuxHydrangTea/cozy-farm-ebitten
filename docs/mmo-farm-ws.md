# M2/M3 integrated desktop movement edge

The development executable uses `NewFarmTownHTTP` to combine the already
authenticated M1 HTTP service and the River farm/town movement services.
The listener remains explicitly loopback-only. `NewTownHTTP` alone is for
isolated M3 room/transport acceptance, not the production movement edge.

## Wire

- `GET /api/v1/farm/ws`: authenticated desktop WebSocket, no body, query,
  Origin or client identity. Send the existing strictly decoded
  `{"type":"move","seq":1,"direction":"up"}` (cardinal + stop only).
  Server sends only `farm_pose` (generation, ack_seq, revision, server_tick,
  x, y, facing, moving) with immediate initial pose, then 10Hz tick snapshots.
  The latest-only per-socket buffer cannot accumulate stale frames.
  Reconnect from last verified durable pose, checkpointing any previous dirty
  lease; the old generation is canceled and cannot control the successor.
- GET farm and POST farm commands use verified bearer principal; commands
  call strict `CommandForMode` (preserving session-bound mutation semantics),
  never accept client position. A bounded account
  admission gate rejects concurrent operations instead of queueing behind
  SQL; profile auth in-flight and peer/account rates are also bounded.
  On actual combined edge, new Farm commands require current exact live farm
  lease; Town commands current exact connected town lease and no farm actor;
  Journal commands require either admitted live mode and use that mode's
  server pose/projection. Interior/Unsupported commands fail closed.
  Account-owned completed receipts replay across session/mode handoff, even
  without an active lease; admission happens inside the new mutation callback
  after owner/receipt/CAS. The town pose is captured under the short room
  lock, then checked with native projection after private farm settlement;
  the temporary TownVisit/coordinates are never saved.
- POST town/join: with no existing town membership, requires the current
  authenticated live farm lease at the exact River farm portal. Checkpoint
  and revoke that lease before creating the town reservation. If another
  account takes the last channel place after preflight, no town actor is
  created; reopen the committed farm socket and retry. Existing same-session
  town membership may reconnect or switch channel; alternate sessions cannot
  bypass mode admission.
- POST `/api/v1/town/leave`: empty body or strict `{}`, verified bearer and
  exact current connected town lease. The actual native town portal distance
  and swept route are checked before and after reading the durable farm
  checkpoint. Failure never removes the current town actor. Success returns
  HTTP 204, removes it and cancels that socket. Open farm WS again to resume
  the previously verified farm-gate feet (not native offline FarmArrival,
  not arbitrary client coordinates). Disconnect never qualifies as leave.
  Grace expiry or server restart removes volatile town presence; reopening
  the durable owner farm is recovery, not an authenticated town portal action.
- Successful logout cancels only that account/session and closes matching
  sockets. Periodic access-token revalidation (2s) and bounded ping/pong
  stop revoked or expired connections. A generic stale-token failure closes
  only its own generation rather than revoking a refreshed session.

## Scheduling and limits

One 20Hz farm ticker owns displacement (5.25 px per tick, no catch-up
bursts, no DB IO). Shared transport cap 256 sockets (including upgrades),
128 authentication calls, 256-byte frames, bounded per-socket 60/s input
and no queued movement. A coalescing wakeup drives at most four independent
checkpoint workers; only dirty, due, or expired actors perform durable IO.
Eligibility is 28s of dirty server tick time, leaving 2s healthy codec/IO
headroom toward the 30s target. Reconnect, disconnect, logout and explicit
portal exit also checkpoint exact leases; failed writes suspend movement
and retry bounded dirty state. Graceful close stops both schedulers and
hijacked sockets, then attempts a final expired-dirty flush. No hard
latency guarantee under unavailable/blocked storage, process crash or
scheduler stall; 50/100-client real load remains independent M4 acceptance.

This is a diagnostic M2 direct-command edge, not production cadence
authority. Fishing/cast and action cadence remain separate; when cadence
is enabled, its tool actions must not also remain executable through the
direct command route. Do not publish this diagnostic build as complete.

The standalone real River/fake repository loopback tests are not the
optional PostgreSQL witness, nor full desktop client/playtest validation.
The existing M1/M2/M3 PostgreSQL tests require explicit disposable local
`COZYFARM_MMO_TEST_DSN`; never run against user saves or production data.
