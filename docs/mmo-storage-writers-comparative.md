# Storage V2 comparative cutoff protocol (follow-up)

The original `TestPostgresStorageWriters` and its 100-writer observations
remain the baseline, not retroactively recalculated or reclassified. This
follow-up is separately opt-in, using the same synthetic fixture, actual
HTTP/TCP/WS cadence, auth limits and runtime. No production code changes.

## Reproduce

On the same conditions and disposable, otherwise idle, TCP loopback-only
PostgreSQL cluster described in mmo-storage-writers-load.md:

```sh
COZYFARM_MMO_STORAGE_COMPARATIVE=1 COZYFARM_MMO_STORAGE_WRITERS=4 COZYFARM_MMO_STORAGE_PROFILE=starter COZYFARM_MMO_STORAGE_RATE=burst go test -count=1 -v ./internal/mmo/server -run '^TestPostgresStorageWritersComparative$'
```

Use profile large for 8,500 planted wheat cells; same rate choices as the
original. Specify the exact test regex above to avoid accidentally running
both opt-in tests. No 100-writer rerun was performed for this follow-up.
Run matched V12/V2 comparisons with this identical new protocol and record
actual source tree, settings and failures; do not compare its drain-inclusive
WAL window directly to historical baseline rows.

## Cutoff, identity and timing

* Pre-assign one canonical request UUID per exact authenticated farm ID
  before the measured window; no client mutation or change to runtime
  scheduling. Existing baseline still chooses its UUID at the original
  point. The comparative variant also records valid ARM and RELEASE
  acknowledgement timestamps and request-to-ack / admission-to-ack times.
* A status response with a candidate receipt is **observed**, not verified.
  Verified timestamp comes only after existing real durable state,
  affected count, revision, seed and plot witnesses pass. Record separate
  admission-to-receipt-observed, admission-to-verified and receipt-observed
  to-verified latencies; failed attempts are not included in verified
  percentile samples. All original timeout/errors remain failures.
* After the last attempt returns (success or failure), take a read-only
  receipt census, wait a fixed three seconds with the real sockets and
  workers still running, and take the final census. No new command,
  mutation retry, fabricated clock, status recovery or modified gate
  is introduced during the drain. Individual census SQL calls have a
  three-second timeout. The drain does not convert timed-out actions to
  verified successes.
* At the final cutoff, one read-only SQL statement materializes both
  receipt and farm censuses, and samples cluster LSN. Immediately sample
  live sockets (fresh frame within 1s) and log the UTC query-start,
  query-end and socket-sample timestamps plus the bracket duration.
  Pool delta is measured from the initial to final census. PostgreSQL
  MVCC receipt visibility and cluster-wide WAL LSN are **not** an atomic
  transactional cut; a second read-only post-cutoff census flags changed
  receipt identity/count as an ambiguous failed sample, without shifting
  the denominator. Later background or shutdown writes are outside the
  original cutoff and cannot be guaranteed absent.
* Compare exact farm ID + request UUID, base/result revision, and
  byte-exact observed receipt against the database row. Report offered,
  admitted, matched, verified, committed-but-unverified, late-first-seen
  (absent in the first census, present in final), missing, unexpected
  and mismatch counts; all receipt rows include internal catch-up.
  Wrong-farm UUID, changed/fabricated response or missing verified row
  cannot be accepted. Raw receipt bytes are in local test memory only,
  never printed. Unexpected, mismatched, late, missing, or unverified
  gameplay rows fail the witness; no hidden recovery or inflated success.
* Attempt completion window excludes the subsequent fixed drain; WAL and
  storage include the bounded drain and aggregate cluster/background/catch-up
  effects. A partial run's WAL/receipt cannot establish clean per-action
  write cost. No claim of sustained throughput or server-only queue latency.
* Log actual fsync, synchronous_commit, full_page_writes, wal_compression,
  checkpoint_timeout and max_wal_size. Optional pg_stat_wal records/FPI/bytes
  and pg_stat_checkpointer timed/requested deltas are comparable only if
  statistics-reset epoch is unchanged and counters monotone. Statistics
  may lag or include writes from before the bracket; direct LSN is the
  boundary measure, cumulative counters are context. No checkpoint,
  stats reset, durability or configuration changes.

## Small actual smoke (28 Dec 2026)

Both four-writer burst profiles passed against isolated PostgreSQL 17.12
and real TCP/WS. Go 1.26.12, GOMAXPROCS=2. Exact offered/admitted/matched/
verified 4/4/4/4 for each, zero late/unverified/unexpected/mismatched/missing,
4/4 fresh sockets. Both schemas cleaned and cluster stopped.

| Profile | Cutoff query/socket bracket | Drain | Admission → release ACK p95 | Admission → observed receipt p95 | Admission → verified p95 | Direct LSN WAL delta |
|---|---:|---:|---:|---:|---:|---:|
| Starter | 3.406 ms | 3001.76 ms | 71.69 ms | 717.99 ms | 727.99 ms | 54,664 B |
| Large | 1.464 ms | 3002.00 ms | 187.09 ms | 948.38 ms | 977.73 ms | 260,952 B |

Both logs showed fsync/synchronous_commit/full_page_writes on,
wal_compression off, checkpoint_timeout 5min, max_wal_size 1GB.
pg_stat_wal reported FPI delta=0 and records 168/303; cumulative
wal_bytes 80,976/218,662 differed from direct LSN delta as expected for
lagging statistics. Both timed/requested checkpoint deltas zero.
This is a functional measurement smoke, not a throughput or comparative
storage-performance claim.

## Review hardening before matched V2 (follow-up)

This size census is explicitly V1-only. If any farm snapshot column is
NULL, the comparative test refuses the census; it cannot report zero
active-store bytes. The V2 adapter must measure the matched current
authoritative logical contents and physical storage allocation of those
same farms, using the actual V2 reconstruction/representation. Separately
report archived V1 snapshots, live table heap/data/BLOB allocation, indexes
and TOAST, including any auxiliary rows introduced by V2; do not combine
archive and active bytes into a purported current representation size.
Do not guess V2 SQL before its migration/schema is finalized.

The comparative output distinguishes actual new UUID census rows from
exact matched and exact verified counts (and all receipt rows, including
internal). The per-receipt WAL ratio is suppressed unless every submitted
attempt has a new, exactly matched and verified row, no late/unverified/
unexpected/missing/mismatched rows or invariant/socket errors, stable
post-cutoff receipt census, and all expected WS are fresh at the final
sample. A missing/stale final socket makes this comparative witness fail;
historical baseline behavior and its recorded results are unchanged.
Partial setup logs confirmed registrations, fixture-ready count and
connections that received their first actual snapshot, even on early
failure. Comparative fixture validation requires the exact number of
planted legal Wheat cells on final decoded state; actual sow confirmation
requires Wheat (not merely any planted crop) and the prior conservation
witnesses.

One follow-up four-writer large/burst smoke passed exact new/matched/
verified=4/4/4, fresh sockets=4/4, no late/unverified/missing/unexpected/
mismatch, setup registrations/fixtures/connections=4/4/4, stable cutoff.
WAL insert delta 260,928 B, clean verified ratio 65,232 B. The cutoff
bracket was 0.705 ms, drain 3002.51 ms. This is not a new throughput claim;
original smoke and all previous 100-writer observations are unchanged.
