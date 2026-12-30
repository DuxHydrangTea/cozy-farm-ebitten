# OPT-MMO P3.2/3.3: lossless projected farm delta (v3.1)

This is the next **opt-in** stage after the merged [v3.0 receipt-only transport](./opt-mmo-ws-v3.0.md).
No schema migration, economy logic, tool charge rule, movement authority,
renderer optimization, hold-to-chain, auth rebind, or user save change.
Do not enable on the current player install while native Windows and
assembled-tree gates are outstanding.

## Rollout and recovery

Separate negotiated subprotocol `cozyfarm.farm.v3.1`. Both existing v3 flags
must be enabled AND both new flags explicitly set:
- Server `COZY_MMO_FARM_WS_V3_SERVER=1` + `COZY_MMO_FARM_WS_V31_SERVER=1`.
- Client `COZY_MMO_FARM_WS_V3_CLIENT=1` + `COZY_MMO_FARM_WS_V31_CLIENT=1`.
- Both new flags OFF by default, as are the existing v3 flags.
  The v1 movement kill switch is unchanged. Older peers negotiate v3.0,
  v2 or v1 without receiving delta fields. Malformed negotiated streams
  close and recover by the existing owner-scoped HTTP status/full GET.

The action envelope carries only the optional SHA256 of an installed
canonical **projected** base view. It is immutable for the original UUID
and not part of the durable cadence-v1 request fingerprint or authority
admission. The client computes it on the worker, not Update/Draw. Reused
hashes are checked against the exact canonical raw backing bytes again.
No private durable snapshot hash is sent.

A v3.1 committed envelope either contains the exact v3.0 receipt-only
union (explicit reason for no base, mismatch, budget, unsupported
schema/projection, replay, or refresh) or an asynchronous `delta_v1`:
same exact stored receipt bytes, owner-bound farm/generation/intent,
base/result revision and visible hashes, actual post-image cursor/schema,
projection version 1, registry digest, mode/nature flags, and structural
patch. The receipt remains the durable authority. No delta is sent on a
failed or ambiguously acknowledged commit, replay, or revoked geometry
publication. A valid receipt may still be obtained by HTTP when a delta
cannot be encoded, a packet is lost, or a newer revision is already known.
The existing tracker and idempotency rules are unchanged.

## Source and codec

Only the actual transaction mutator in `farmservice.commitDueAction`
provides the two immutable images: row-locked before and committed
candidate after. The callback retains them only after a capture budget
reservation for the exact current negotiated scope and original UUID;
the result is emitted outside the farm/account gate after successful
non-replayed commit and movement publication at its exact revision.
Two jobs maximum; this stage uses a stricter 2 MiB per image cap (8 MiB
retained raw image buffers total), 250,000 nodes per image, max depth 32,
4,096 operations, conservative encoded 64 KiB patch budget. Larger or
unsupported views fall back to receipt-only/full GET. Reliable event
queue/read size limits and shared rate/auth/owner/lease gates remain v3.0.

Both images first pass **the exact HTTP projection** `projectFarmSnapshot`.
The private fishing seed is replaced with constant 1 before any patch or
hash; the codec refuses a non-projected fishing seed. The canonical tree
uses exact UTF-8 JSON keys in lexical order, typed schema validation
derived from the serialized V12 State and nested types, unchanged array
order, Go JSON string escaping, and preserved numeric token lexemes
(including uint64 >2^53). Duplicate decoded keys, wrong-case struct
fields, normalized numeric map aliases, unpaired surrogate escapes,
unknown paths and overflow fail closed. No float64 round-trip of numbers.
The span arena validates syntax and schema and compares canonical
subtree spans; it does not infer changes from tool Result.

Patch operations, in strict sorted nonoverlapping key paths, are `set`,
`remove` and a single prefix/suffix `splice` per existing array (exact
old length, bounded start/delete). There is no root or array index as
a string path, no implicit ancestor creation, no partial patch. Absent,
null, zero, and empty are distinct. After reconstruction the exact
schema, signed/unsigned/float bounds, result hash and projected seed are
checked, followed by the existing full detached typed V12 domain/cursor
validation. If any proof fails, the client retains its known receipt
and performs authenticated full GET, never a second ARM.

The desktop accepts a result only if same owner/auth/session epoch/
socket/live generation, exact original intent/receipt, same applied
raw base and state identity, content digest, and no newer acknowledged/
observed/pose revision. This last check occurs on Update before the
existing atomic snapshot install/rebind/one-shot FX. It invalidates the
old conditional view; prediction/StoppedWitness authority cannot be
promoted by a patch. The existing render cache/install path is reused.
An eligible pending delta gets a bounded grace (impact ACK delay plus
250 ms, capped at 2 seconds) before ordinary status polling; losses
still recover immediately via existing lease invalidation.

## Verification evidence (cloud, not native hardware FPS)

Actual PostgreSQL 17 + authenticated TCP/WS:
- Starter sow, water, hoe, harvest and three strikes: exact reconstructed
  canonical projected bytes equal actual full GET each time. Patch
  sizes 94–443 B. Receipt replay exact, owner/mode gates unchanged.
- Scripted actual desktop shell: zero HTTP actions, zero full GET for
  a valid pushed delta, one receipt, correct seed/state/FX. Verified
  with additional full GET outside measured action.
- Mixed old/new peers and fault proxy: drop RELEASE before commit,
  drop actual delta after commit before delivery, mismatched base
  receipt-only, corrupt result digest rejected then full GET. Exact
  zero/one receipts for before/after failures, no other-owner changes.
- Authorized 631,134 B dense QA fixture (5,624 fields, 1,185 objects):
  eight paired real harvests each v3.0/v3.1 with alternated order;
  8/8 lossless delta, 0 fallback, patch 544 B median / 643 B max.
  v3.0: 8 full gzip GET, HTTP/WS bodies total 283,539 B. v3.1:
  0 GET, total 21,856 B (92.3% less); wire framing/TLS and movement
  excluded. Oracle GETs outside the measured action path.
  ARM→validated view p50 287.86→295.81 ms, release→receipt p50
  240.47→265.11 ms. This demonstrates reduced traffic, **not**
  guaranteed latency/FPS gain or <1 KB total traffic per action.
  After 2-minute catch-up on the same dense fixture, overbudget delta
  explicitly falls back to one authoritative GET and correct receipt.
- Earlier generic codec prototype cost significantly more latency;
  span arena + canonical prior hash reuse remove much of that overhead.
  No claim of whole-frame tail improvement without Windows A/B.
- 100 generated structural schema roundtrips vs Go JSON UseNumber
  canonical oracle, malformed/duplicate/alias/overflow/oversize tests,
  private seed projection hash/patch oracle, capture budget and rollback/
  ambiguous commit tests. PG/race, 50/100 real mixed-client validation
  and exact Windows crossbuild recorded in the PR gates.

Use opt-in disposable loopback `COZYFARM_MMO_TEST_DSN`:
```
go test -race ./internal/mmo/client -run '^TestPostgresClientCadence(V3|V31)?Runtime$'
go test -race ./internal/desktop -run '^TestMMOCadenceV31Shell(Delta|StaleDelta)Postgres$'
go test -race ./internal/mmo/farmdelta ./internal/mmo/protocol ./internal/mmo/farmservice ./internal/mmo/server -run 'TestDelta|TestFarmV31|TestCadenceDelta'
```
Optional authorized local fixture `COZY_MMO_V3_QA_FIXTURE` (not bundled),
optional `COZY_MMO_V3_MIXED_COUNT=50|100` with longer timeout. Registration
is paced at real configured auth limits; sample groups use four concurrent
actions with remaining sockets alive, not 100 simultaneous database writes.

Project-local skill `.agents/skills/ebitengine-game/references/networking.md`:
server authority separate from presentation, protected private views,
bounded queues, actual reconnect/two-peer transport and verified baseline
resync. Save-systems principles: only exact committed material, validate
detached candidates, no optimistic durable mutation.

### Additional QA (2026-12-30)

- Mixed PG real TCP/WS: first 50-peer pass, first 100-peer run failed
  on an idle peer's lease validation (not a delta-operation failure).
  A diagnostic rerun only wrapped read errors with metadata: 50+100 PASS,
  20/20 actions at 100, 10/10 v3.1 deltas, exact owner isolation.
  Exact v3.0 base 47d5e6e also passed 50+100. The unchanged movement
  code has a deterministic initial-anchor race witness (global tick
  increments before processing a just-opened actor; anchor tick 1/step 0,
  later tick 2/step 2). The MOVE lane owns its fix; do not relax the
  client validator. Neither a single successful run nor this witness
  erases the previous 100-peer failure.
- Actual desktop PG staged candidate test now verifies 12 changed scope
  fields (owner/farm, epoch, bearer, socket, generation, intent, base
  revision/state/raw, result revision, content digest), three advanced
  floors (acknowledged/observed/pose), and duplicate after full GET.
  3/3 delta OK (0 GET); 3/3 stale candidate rejected (1 GET), exactly one
  receipt, exact seed/plant/FX. All under race.
- Optional slot contention test, six distinct disposable accounts all
  seeded from the same 631 KB QA fixture; eight alternating rounds, three
  concurrent actual harvests (three v3.0 vs two v3.1 and one v3.0).
  48/48 harvests valid, 16/16 delta writers zero GET. In a local diagnostic
  run logging only capture occupancy and actual bytes.Clone durations,
  both slots were observed occupied in all eight v3.1 rounds. 32 dense
  clones p50 0.057 ms, p95 1.291 ms, max 2.770 ms; observer v3.0 p95
  release→receipt 294→286 ms and ARM→validated view 343→367 ms.
  Small sample (8 per lane, p95 = max); no general latency improvement,
  max-size 2 MiB result, or native FPS claim. Instrumentation not shipped.
  Reproduce the actual action/observer comparison with
  `COZY_MMO_V31_SLOT_LOAD=1 COZY_MMO_V3_QA_FIXTURE=/path/to/authorized/manifest.json`
  and `go test ./internal/mmo/client -run '^TestPostgresClientCadenceV31Runtime$/^dense-slot-contention$' -count=1 -v`.
