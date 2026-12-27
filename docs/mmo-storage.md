# MMO storage boundary (M0/M1)

PostgreSQL stores one owned farm per account. Go server owns validation and
simulation; only the server passes snapshots and canonical command digests to
storage. The game client never connects to PostgreSQL directly. All times are
UTC and snapshots retain their raw JSON bytes (BYTEA) and schema version.
No licensed art, saves, secrets, production database URLs or test passwords in Git.

## Contract

- `storage.New(db)`, `storage.Open(ctx, dsn)`: database/sql + pinned pgx v5.
  Caller owns pool lifetime. Keep pool bounded; DB is local/private.
- Account+farm registration is atomic; username_norm uniqueness prevents
  duplicates; auth owns Argon2id encoding, session tokens, normalization.
  Sessions contain digest only. Rotate once; expired/revoked/used refresh
  returns ErrUnauthenticated, logout revocation is owner-bound.
- `FarmIDByOwner(ctx, ownerID) (string, error)` reads only the farm UUID,
  through `FarmIdentityRepository` for auth/profile. The server supplies the
  authenticated owner; unknown owner returns ErrNotFound, malformed ID
  ErrInvalid. It does not select or validate the snapshot.
- `Snapshot{FarmID, OwnerID string, SchemaVersion int, Revision int64,
  LastSimulatedAt time.Time, Data []byte}`. Revision starts 0, one successful
  mutation advances by 1. Max snapshot 16 MiB. User ID/farm UUID are assigned
  by server, never trusted from gameplay payload.
- `Apply(ctx, ownerID, farmID, requestID, expectedRevision, requestHash,
  mutate)`. The request digest is SHA-256 of the canonical complete command
  including expected revision and payload, computed by server. The mutator
  receives a copy of current snapshot, returns next snapshot retaining
  owner/farm/old revision, and exact response bytes (server can construct new
  response revision from current+1). It must be deterministic, no external I/O
  or side effects, use trusted server time, validate gameplay and ownership.
- Transaction: select owned farm FOR UPDATE, check receipt before stale
  revision, same ID/hash/revision returns exact stored response even after
  later commands. Mismatched hash/revision is conflict; failed/cancelled
  mutation never creates a receipt, so exact retry can proceed. Compare and
  swap update, receipt insert, commit together. Do not retry with new ID
  after an ambiguous timeout. No DB writes on render/movement frames.
- Schema migrations are checksum-verified, contiguous and serialized via
  advisory xact lock. Do not edit applied migrations. Error messages never
  expose password hashes, tokens, DSN or snapshot content.

## Testing

`go test ./internal/mmo/storage` uses optional PG tests skipped by default.
For real PG, set `COZYFARM_MMO_TEST_DSN` in a private shell to a **disposable**
PostgreSQL database with CREATE SCHEMA permission, then
`go test -race -count=1 -v ./internal/mmo/storage`. Tests use a random isolated
schema, verify search_path and drop only their own schema. They exercise
account/farm rollback, ownership, simultaneous duplicate commands, stale
revision, immutable replay after reconnect, canceled mutation and refresh
rotation/revocation. Do not point at production.
