# Farm service integration (M1)

Composes the River adapter and Pauli's FarmRepository. Call New with server
clock (SystemClock in production, FakeClock for deterministic tests). Auth
handler supplies server-generated owner/farm IDs and creates account + Starter
snapshot in one storage transaction. No unauthenticated direct DB/client save.

`Command` validates request ID namespace, revision bounds and domain payload,
pins trusted UTC, calls storage.Apply with the canonical hash; the callback
returns the full JSON envelope revision/server_time/result, so handlers must
write Receipt.Response verbatim, including replay. Revisions, ownership and
receipt uniqueness are storage-owned; failed callbacks write nothing.

`Read` lazy-reconciles via server-only request IDs and row-lock/CAS commits,
at most eight 720-minute chunks per request. Same-minute read does not write;
command commits precise elapsed seconds. Partial progress persists and the
server returns ErrCatchupRequired for client retry; rollback freezes, never
replays. No background DB tick. The client should not act on a partial snapshot.

Native service unit tests use an explicitly fake contract repository to
exercise atomic fail/retry, ownership before replay, one of 20 concurrent
identical requests, conflicting/stale revision, exact V12 yield and partial
read checkpoints. Optional TestPostgresServiceAuthoritativeTransaction
runs the same lifecycle against a real disposable PostgreSQL schema (including
reopen and immutable stored receipt) when COZYFARM_MMO_TEST_DSN is set. Real PG
acceptance requires running it; mocked tests are not that acceptance.
