# Operator-only MMO QA account and farm import

The developer seed CLI is **not** an HTTP endpoint. Do not allow a normal
player to upload an offline farm, currency or inventory into online gameplay.
Use synthetic QA layout copies only; do not commit raw saves, real user data,
passwords, tokens, actual manifests or DSNs.

Manifest: copy `examples/mmo-seed-manifest.example.json` locally, fill the six
fields, and put the approved private copy beside it (`save_path` relative to
manifest or absolute). Compute SHA256 over those exact source bytes. Username
uses the server's canonical auth rules; farm_name is an operator label.

Dry-run (default, no database connection/writes):
```sh
go run ./cmd/mmo-seed --manifest <private-manifest.json>
```

Compare version, source/snapshot hash, field/planted/object counts, animals,
hives, coin balance, wood, occupied bag and warehouse slots, build stock.
Source is never modified. Dry-run reads a verified private temporary copy,
uses the actual offline migration/validation chain for V1–V11, and rejects
invalid/future cursor or wrong hash/version. V12 retains its stored UTC
cursor; no offline time is injected during import. At first server command,
standard catch-up applies. For V10/V11 prior-rule backlog is staged in bounded
720-minute chunks before V12 conversion. An optional `--at` RFC3339 test
clock makes a legacy dry-run reproducible, never an HTTP player parameter.

For real dev import, set `COZYFARM_MMO_DEV_DSN` privately to a dedicated
loopback PostgreSQL dev database. The explicit database confirmation must
match the DSN, and default databases (postgres/template0/template1) and remote
fallback hosts are rejected. Set `COZYFARM_MMO_SEED_PASSWORD` privately or use
`--password-stdin`; the shared MMO auth module performs Argon2id hashing.

```sh
go run ./cmd/mmo-seed --manifest <private-manifest.json> --apply \
  --backup-dir <private-backup-dir> --confirm-db cozyfarm_mmo_dev
```

Exact source archive is exclusive-created with permissions 0600; an existing
archive must be identical, symlinks/conflicts fail closed. No password/raw
snapshot is printed. A single database transaction creates account, farm
(revision 0) and immutable seed receipt. Same import ID + exact source hash
and account/farm identity returns the initial receipt, not a replacement.
A changed hash/name/version or existing conflicting account/farm never
overwrites. Failed inserts roll back all. A replay after the farm evolves
does not restore the initial save. Do not reuse seed passwords for players.
The receipt stores source and initial snapshot SHA256; the server stores
the exact canonical validated snapshot bytes.

Tests: dry-run validation/backup/no-write, strict manifest and DSN,
PostgreSQL migration/checksum, concurrent same-ID replay, source conflict,
existing account conflict, failed insert rollback, true shared auth hash.
```sh
go test ./cmd/mmo-seed ./internal/mmo/seed ./internal/mmo/storage
# With an explicitly disposable local database:
COZYFARM_MMO_TEST_DSN=<private-local-dsn> go test -race -count=1 -v ./internal/mmo/storage
```
