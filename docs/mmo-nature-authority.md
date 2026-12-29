# MMO Nature authority (development candidate)

The existing River journal has four explicitly audited Nature fixtures:

| Fixture ID | Observation ID | Tile | Hours |
|---|---|---|---|
| `central-cluster-a` | `nature.flower-pink` | (19,18) | all day |
| `central-cluster-b` | `nature.flower-blue` | (19,29) | all day |
| `meadow-gold` | `nature.flower-purple` | (19,11) | all day |
| `garden-butterfly` | `nature.butterfly` | (19,11) | 07:00 inclusive–18:00 exclusive |

These are the existing native fixtures, not new assets or fauna. The shared
flower/butterfly tile deliberately offers two explicit IDs, never a nearest
or arbitrary `observation_id` inference from a client's request.

## Readiness and private assets

Default configuration is disabled. The local dev server operator may specify
`--nature-asset-root` pointing at the already authorized original `assets`
root on the **server computer**. Do not upload, copy into the repository, expose
via HTTP, transfer or publish purchased art to enable it. A server without an
authorized local root remains disabled. An explicitly configured unreadable,
partial or invalid root stops initialization with the generic error
`verified nature content unavailable` (no path, asset, digest or raw error).

The opaque server-only boot witness is constructed only from the exact
canonical native metadata and an `os.Root` read of the two authored PNG files
(`Outdoor decoration/Flowers.png`, `Animals/Butterfly/Butterfly.png`). Each is a
regular file ≤16MiB, PNG header and decoded dimensions positive and ≤2048 each;
exact source rectangles are in bounds; three flower crops are visible and
mutually different, both butterfly frames visible and different; exact authored
non-solid/no-service/approach/anchor/loop timing is verified. A missing or
partial crop never reduces denominator. No raw pixels leave the verifier. It
retains internal hashes of the exact metadata and privately verified files,
not paths or PNG data. A restart is required to change operator readiness;
metadata must still match the audited registry when readiness is consulted.

`GET /api/v1/farm` has an optional server-owned `nature_ready:true` metadata
field only when verified. It is not part of the durable farm save. Old default
responses omit it. Client rendering must independently satisfy existing native
asset readiness, AND this server capability, before offering Nature UI; there
is no client readiness flag in any command. No UI implementation in this lane.
The exact-account admission gate remains held through fresh mutation and receipt
replay. A future conditional read token must bind server capability/projection
to the validated full response; readiness is fixed for the boot lifetime, and
tokens/proof must not survive restart. Clients should retain capability only
within the authenticated view epoch, clearing it on mode/auth reset. A future
unchanged response must either carry the same capability explicitly or preserve
the previously validated capability; it must not bypass indoor geometry refresh.

## Transaction and protocol

Existing 73 command kinds/fingerprints stay unchanged. New typed command
`collection_observe` adds one plain registry kind (74 total):

```json
{"request_id":"10000000-0000-4000-8000-000000000001","expected_revision":0,"type":"collection_observe","payload":{"fixture_id":"garden-butterfly"}}
```

Use the current authenticated connected town socket and exact `X-Cozy-Town-Generation`
(header issued by the existing opt-in `cozy-fishing-v1` WS lease handshake).
Fresh commands require the exact owner/session/farm/socket/bearer/generation,
not grace, old sockets, farm or indoor actors. These checks and readiness occur
**inside** the fresh owned mutation callback after canonical request fingerprint,
owner-scoped receipt lookup and revision CAS. Missing/stale generation can only
recover the identical previous owner receipt. No client-supplied nature flag,
observation ID, location, direction, time, quantity, reward, journal or snapshot.

The server's UTC clock settles bounded private farm catch-up, then existing
`MutateTownAt` temporarily projects the actual server town actor through the
native authored gate. `ObserveCollection` validates active zone, dry and fitted
feet, swept 22px native reach, exact fixture, current visible loop and existing
native dawn budget (one per fixture per 06:00 care-day). The native writer only
validates the detached candidate; restore exact private farm Player and nil
TownVisit before encoding. One storage.Apply commits journal and immutable
receipt together. On failure there is no cursor, item, wood, coin or reward
change. Result `{affected:1,social:{fixture_id,observation_id}}` correlates the
only allowed observation; no item/coin is awarded until a separate claim.

`collection_claim` remains the existing journal command with its existing hash
and exact request ID replay. Nature requires verified policy and real earned
milestone of denominator **4**, thresholds 1/2/4 actual known unique entries,
V12 payouts 300/500/1000. An imported/forged smaller denominator is not online
entitlement. Next dawn reobservation can increase history quantity, not unique
count or payouts. Native wallet cap and claimed marker remain transactional;
non-Nature groups retain established behavior. Client receipt validator checks
exact known fixture/observation correlation and V12 reward arithmetic, not
permission or entitlement; only server durable state grants rewards.

Tests use synthetic tiny PNG regions created in isolated `t.TempDir`, never
actual purchased art. Actual TCP/WS fake-repository test uses real River portal,
shipped sweep and the shared authored stance (QA navigator only overrides
arrival). Real PG and native UI acceptance are separate; no actual asset root
is provisioned by this patch and no public deployment is implied.
