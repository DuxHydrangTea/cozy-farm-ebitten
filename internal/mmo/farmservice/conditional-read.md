# Conditional farm read V1 (diagnostic candidate)

No endpoint or schema is added. Legacy GET /api/v1/farm without the view
header preserves the original full JSON and validation with no new hashing.
An opt-in client sends X-Cozy-Farm-View: init to obtain a full 200 response
and an opaque base64url 32-byte token in the same response header. A
subsequent request sends that token. Only a matching validated durable view
may return 200 with a separate FarmUnchangedResponse DTO (unchanged=true,
farm_id, schema_version, revision, server_time, last_simulated_at; no snapshot)
and the same header. Unknown/evicted/restarted tokens fall back to full;
malformed/duplicate headers are rejected. Cache-Control: no-store remains.
This is not HTTP ETag/304 or browser caching because server_time changes on
every observation and the snapshot is held by the game client.

Every read uses unchanged authorization and #82 account/mode admission.
The optional repository fingerprint query selects current owned row metadata,
octet_length(snapshot) and PostgreSQL built-in pg_catalog.sha256(snapshot)
from actual BYTEA in one SQL statement. No schema change, extension, stored
digest, raw snapshot transfer or full domain decode on a proven match.
Recomputing SHA in PG detects even same-revision changed raw bytes and is
safer than trusting a stored checksum; measure detoast/DB CPU versus network
savings. Corrupt or mismatched metadata never yields unchanged; retrieve
and validate full snapshot under identical pinned time or fail closed.

A private bounded (512-entry) LRU holds fixed-size keys: owner/farm UUID
bytes, schema, revision, exact UTC seconds+nanos, size, SHA256, current
content registry digest, projection policy version; only validated cursor
value and independent random 256-bit token are retained. No raw snapshot
or mutable game State. Digest is not exposed in any response or log, notably
because the actual private fishing seed differs from outgoing presentation
seed. The token is issued only after verified full Decode+ValidateLoaded and
successful safe outgoing projection. It is not a bearer credential. Every
known same-owner token requires a fresh owner-filtered metadata query; a
miss/failure/corruption always uses or fails the original full read path.
Startup activation policy is unchanged; active registry digest/version
gates hits. Unknown projection/mode cannot authorize a conditional read.

The existing farm movement-entry lock is used, no new global SQL lock.
An active suspended/mismatched actor forces full reconcile. Same-minute
unchanged refers only to durable checkpoint; client WS poses remain
authoritative and are not clobbered. Due work still follows readLocked with
actual RAM pose SyncAt, CAS and bounded eight-step committed re-read; clock
rollback fails. A same-revision metadata drift invalidates potentially stale
resident movement geometry instead of reusing its RAM position.

Client follow-up: keep token associated with exact applied snapshot/identity
in RAM; no URL params or persistence. On successful command receipt advance
revision floor and invalidate token until a full snapshot catches up. Ignore
out-of-order lower-revision replies or unchanged with mismatched token/farm/
schema/timestamp; retry unconditional full if needed. Apply unchanged server
time without replacing snapshot. If the server restarts or misses, full
response contains new token. Existing clients do not opt in.

Actual PostgreSQL witness is opt-in with the existing disposable-schema
integration test harness; no user data. CPU/HTTP body comparison is only
fake repository local bench; match 100 accounts ×20 reads inside same minute,
then command/catch-up workloads, including pool wait, SQL timing/bytes,
decode count, response bytes, CPU p50/p95/p99 and errors before rollout.

### Known proof and abnormal same-revision fallback
If a previous owned view is known, compare the validated full fallback row
against that proof even if its fingerprint SQL failed, the actor was suspended
or the projection version changed. Compare once more inside the owned row-lock
callback before SyncAt; same-revision raw/metadata/content drift drops the
potentially obsolete actor and uses the freshly locked durable state.
Unknown/evicted tokens contain no trusted original fingerprint, so normal full
read/revision semantics remain unchanged and valid actors are not discarded.
All ordinary owned writers transactionally advance revision; undetected
out-of-band same-revision changes with no known proof remain outside that
invariant (not a client API). Avoid direct database edits while actors are
active; a future actor-level fingerprint could independently harden this
admin-only anomaly across all legacy/full paths.

## Mode/fishing fusion on #86

The authenticated account gate remains outermost. The HTTP conditional mode
hook checks indoor membership before consulting a proof. Any indoor membership
(including live same-session, disconnected grace, and alternate session)
uses the existing full `readInMode` path: same live membership retains
BeginRefresh/FinishRefresh/Invalidate and anchor reconciliation; grace or
alternate membership reads the committed checkpoint without catch-up. A view
header is accepted but no token is issued or echoed, and no unchanged DTO is
returned. Clients must accept this full response and clear the prior token.
A partially wired handler with legacy mode admission but no conditional-mode
hook falls back to its established full mode read, never the bare farm service.

Farm/town conditional reads use `ReadConditionalBeforeSync`, retaining the
existing per-farm lock, account gate, exact proof/owner/hash and actor drift
checks. Fishing cancellation runs only within a new owned CAS mutation
after successful Sync/SyncAt and Changed=true, before returning the candidate.
Unchanged, full no-op, replay, stale CAS and failed validation do not cancel.
SQL/commit failure after this hook may cancel a live cast conservatively;
no receipt/reward or snapshot progression is fabricated.
Legacy no-header reads retain the mode path and same changed-sync hook.
No new endpoint, schema, privilege, rate limit or pool adjustment.

Nature readiness is server-owned response metadata: full views include the
current optional capability; unchanged views explicitly include `nature_ready`
(true or false). A client must update capability from the verified response
rather than deriving it from cached farm data. Opaque proofs attest only the
validated snapshot, never authorization or capability. Mode/identity changes
still clear client view tokens; indoor mode always uses the full mode read.
