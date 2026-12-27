# MMO plain command mode binding

The guarded M2 constructor advertises **mode_commands_bound** as server-owned
metadata in full farm responses (optional false/omitted on bare M1/legacy)
and conditional unchanged responses (explicit boolean). It is fixed at boot
by installation of the strict mode handler, independent of Nature readiness.
Clients must validate the capability on the current authenticated connection
and must not assume that a legacy M2 server supports receipt-only recovery.

For POST /api/v1/farm/commands in M2, send at most one exact current correlation
header:
- X-Cozy-Farm-Generation: positive canonical decimal uint64 from the current
  authoritative farm socket.
- X-Cozy-Town-Generation: positive canonical decimal uint64 from the current
  town socket's opt-in first town_fishing_lease frame (negotiate the existing
  cozy-fishing-v1 subprotocol, then validate actual self snapshot).
- X-Cozy-Indoor-Generation: positive canonical decimal int63 from the current
  authoritative indoor socket.

Zero, leading zeros, signed, duplicate, combined, malformed, overflow or
mixed-mode headers are rejected. Their absence means **receipt-only**.
Within the account gate, authentication is revalidated. The repository
checks owner, exact immutable receipt/hash and base revision first. For a
new mutation only, the actual connected mode, same account/farm/session,
current exact socket bearer, lease generation and authored command location
must match. Journal follows the actual farm/town mode; furniture requires
indoor, Nature observations retain verified boot readiness and real town
reach. Generic M2 tool commands remain rejected by cadence policy.
No client position, mode intention or generation enters domain fingerprint.
Bare M1's isolated legacy command contract is unchanged.

An acknowledged receipt can replay byte-identically with missing or stale
valid header even after session/mode handoff. Never attach a replacement
generation to an old unresolved UUID: it could be a previously uncommitted
intent. Keep the original immutable UUID, revision and payload. For a
still-live original lease, any retry must use that exact original intent
and generation. After replacement/refresh/uncertainty use headerless
receipt-only recovery on a verified mode_commands_bound server. If no
receipt is found and the outcome is known, reconcile by identity-checked
GET; a new action requires a fresh explicit user gesture, current valid
lease and new UUID. Ambiguous errors retain the latch. No optimistic
inventory/economy or automatic re-arm.

Farm/town counters start at independently crypto-random nonzero 63-bit
values (with checked entropy, no wrap), including pre-cadence guarded
constructors; indoor already has randomized wire generation and opaque
private epoch. Restart does not deterministically alias an old same-session
lease. No new persistence, schema, auth privilege, public listener, or
asset distribution.

The existing tools/mmo-http-qa finite plain sow/command mode targets the
isolated M1 backend; it cannot emit M2 timed tool or plain guarded commands
without a live lease. Its default GET-only workload remains unchanged.
The mixed WebSocket M2 load harness continues to use the existing cadence
routes for timed tools. No new throughput claims follow from these wire tests.
