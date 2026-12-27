# MMO M0/M1 farm domain

This package is the renderer-free authoritative River adapter; only trust
snapshot bytes from the repository. It creates a V12 farm at trusted UTC,
decodes and validates durable snapshots, and uses the exact V12 domain for
production and actions. No assets, client save imports, DB driver, token,
network or renderer dependency. Offline main is unchanged.

- `NewFarm(ctx, now)`: starter farm through genuine V10/V11/V12 migrations.
- `Decode`: validates schema, UTC cursor/metadata and River state.
- `Sync`: one bounded 720-minute chunk, preserves fractional seconds, returns
  a detached candidate plus remaining minutes. Repository must CAS-commit
  state+cursor together. Never permit gameplay until backlog settled.
  A rollback rejects/freeze; never rewind time.
- `PrepareCommand(ctx, now, expectedRevision, cmd)`: canonical SHA-256
  fingerprint of revision/type/validated args; callback pins trusted UTC,
  calls Execute, marshals immutable result. Storage Apply must check owner
  before replay lookup, replay before CAS, commit candidate and receipt
  atomically. Retries use same request ID. No callback external side effects.
- Client requests only `sow {row,col,crop_id}`, `water {row,col}`,
  `harvest {row,col}`. Unknown fields, duplicates, missing keys, invalid
  types, bounds, player position injections and quantities are rejected.
  Server uses authoritative position (64 native pixels same as offline
  pointer reach), facing derived from target, single tile (M1), and River
  Targets/Use for crop, inventory, water and yield. Bag-full harvest is
  explicit; no partial resource mutations on failure. V12 wheat yield=100,
  computed by domain, not accepted from RAM/client. Farm movement and charged
  tools, build/shop/other actions are later M2 commands; no client teleport.
- No user request can call Sync or supply the server clock. If backlog exceeds
  720m, gameplay refuses until server-side bounded sync is persisted.
  Snapshot read path can apply multiple chunks with request fencing; storage
  receipt and identity/revision remain storage-owned.

Native tests verify lifecycle (fresh V12, sow/water, no premature harvest,
V12 exact yield, duplicate harvest), malformed/faked actions, rollback,
partial seconds, 24h chunk parity, fingerprint binding and deterministic
callback, inventory full and town rejection. Actual auth+PG transaction,
two clients and load/desktop GUI require integration QA separately.
