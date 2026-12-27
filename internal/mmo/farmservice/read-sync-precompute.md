# M4 read catch-up: compute outside row lock

Scope: opt-in diagnostics unchanged and no cache. Every read still obtains
an owned repository snapshot, validates full domain state, plans against one
server UTC observation, and returns only a committed re-read. The original
zero-minute/no-write and eight-step bounded catch-up behavior remain.

The initial validated decoded state is reused for the existing Sync stage
helper. Positive pending work is staged and encoded before entering SQL Apply.
The temporary candidate has no pointer to live game state and no shared cache.
Apply checks authenticated identity, existing idempotency receipt and revision
first. In the new-mutation callback, compare the entire detached initial row
against the locked row: farm ID, owner ID, revision, schema, exact UTC instant
(including nanos) and full snapshot bytes; also require unchanged immutable
active content registry. A mismatch returns stale revision and the reader
re-fetches/re-validates under the same pinned UTC and bounded step budget.
Different valid same-revision data can be re-planned; invalid data cannot
commit. Domain staging errors are deferred into the callback so an existing
receipt can replay unchanged. Cancellation or rollback publishes nothing;
the final successful result always follows a fresh validated GetFarm.
No commands, storage interface, receipt fingerprint, schema, or auth changed.

Counters retain all previously reported stages; new farm.sync_prepare measures
precompute duration outside SQL, farm.sync_compare measures exact comparison
inside the storage mutator. Domain decode/catchup/encode still separately
instrumented. One successful one-minute read now invokes two full decodes
(initial and committed read) rather than three (duplicate inside Apply removed).

CPU benchmark (synthetic starter farm, +1 minute, Linux, GOMAXPROCS=2,
300ms samples x3) is illustrative only:
- Old initial decode+plan plus locked sync total 42.4–63.8 ms/op,
  ~4.33–4.68 MB allocated.
- New preparation 32.3–57.5 ms/op, ~3.06–3.17 MB allocated.
- Old locked domain sync 25.6–28.6 ms/op, ~3 MB allocated.
- New locked exact compare 5.2–5.9 microseconds/op, 0 allocations.
No SQL, network or load measurement in these numbers. Concurrent requests for
the same revision can precompute duplicate disposable work; only one receipt
commits. This optimization targets row-lock/connection occupancy and avoids
one full decode, not necessarily end-to-end p95 without a matched DB workload.
