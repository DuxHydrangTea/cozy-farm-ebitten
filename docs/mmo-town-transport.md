# MMO town transport (local dev)

The online branch uses Go 1.26 and Coder WebSocket v1.8.17 with its upstream
malformed-frame close-lock fix. The offline `main` branch and its Go
requirements are unchanged.

The local development executable mounts the town wrapper over the M1
HTTP server. It starts a 20 Hz server movement ticker, writes snapshots
at 10 Hz, owns an explicit cancellation/close lifecycle for hijacked
sockets, and retains the loopback-only binding and local development
database restrictions. Browser Origin, token/query URLs, invalid
headers, and unsupported message types are rejected. Supply bearer
credentials in the Authorization header, never in a URL.

Use GET /api/v1/town/channels and POST /api/v1/town/join with a
channel_id before opening the authenticated /api/v1/town/ws connection.
Join capacity is enforced by the room service. Movement messages carry
sequence and direction only; the server resolves collision and position.
A new lease invalidates older sockets. Normal disconnect reserves the
slot briefly for reconnect; successful explicit logout immediately
releases exactly the revoked account/session lease. Refresh invalidates
the previous access token but not the durable refreshed session; periodic
reauthentication closes stale sockets without revoking a valid replacement.
Periodic timing is a target, not a hard real-time bound under a blocked
writer/DB.

All tests use bounded local fixtures, no public listener and no real
player saves. Race/malformed-frame transport tests are not a real
100-client or GUI test. Actual PG+HTTP+WS, two native desktop clients
and sustained capacity/latency have separate acceptance gates.
