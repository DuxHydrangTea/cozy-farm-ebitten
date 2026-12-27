# Native MMO command vertical slice (M2 client, M1 routes)

This draft targets main-mmo only. It is the first desktop farm action
slice, not the complete M2 mode. It uses the already merged M1 typed HTTP
routes for sow, water, harvest and read-only snapshots.

- Choose 1/2/3 or toolbar; C cycles seeds in the server snapshot. Click
  a nearby farm tile. The client sends intent (crop ID and tile), UUID,
  and current expected revision, never quantity, price, clock or a save.
- The server owns validation, simulation and economic mutation.
  No optimistic farm mutation. After receipt, fetch the server snapshot;
  revisions older than acknowledged or last displayed data are rejected.
- Unknown POST outcome retains exactly the same request; no new farm
  action until resolved. A known receipt with failed read retries only
  the read. Stale revision fetches a snapshot and requires a new choice.
- Do not merge as release-ready M2 until server movement/lease and
  arm/release/cadence contract are integrated. A queued/pending cadence
  acknowledgement must not be treated as a committed receipt.
- Tests: client transport/race, desktop logical input and read-only state;
  opt-in real TCP HTTP + isolated PostgreSQL via
  COZYFARM_MMO_TEST_DSN; opt-in native GPU witness with local authorized
  assets (COZY_MMO_COMMAND_GPU=1, COZY_QA_ASSETS,
  COZY_QA_PRIVATE_OUTPUT, optional COZY_MMO_WIDTH=960). GPU mock uses real
  domain farm mutation over HTTP, not PostgreSQL. All test data disposable,
  no user save, source asset or credential in this branch.
