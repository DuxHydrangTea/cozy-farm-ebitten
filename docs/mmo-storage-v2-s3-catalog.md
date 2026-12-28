# S3 — Versioned River V12 catalog and baseline identity

Scope: source-only catalog and compatibility gates for the Storage V2 prototype.
No storage layout activation, SQL mutation, user saves, licensed art, binary or
production deployment. S1 owns DDL; S2 owns projection and digest adoption.

## Identity contract
- Crops 0–27 in the original enum order: wheat, tomato, carrot, eggplant,
  corn, pumpkin, white carrot, cabbage, cucumber, chili, red/yellow/green
  pepper, watermelon, sunflower, garlic, potato, strawberry, beetroot,
  brown onion, leek, grape, purple berry, apple, cherry, peach, pear, red berry.
  Keep old aliases (orange pepper, green squash, white onion, radish) at their
  original numeric values; Orchard 23–26 has perennial growth interpretation.
- FarmItem seeds 0–27; produce 32–59; feed/egg/milk/flour/cheese/legacy/
  stone/ore/jam/juice/common fish/river fish/rare fish/omelette/bread/salad/
  cooked fish/tart/honey 64–82 respectively. 75 valid IDs. Holes 28–31,
  60–63, negatives, >=83 and noncanonical aliases are invalid. ID 0 is wheat
  seed, NOT absent. Explicit quantity-zero entries in Bag/Shipping round-trip
  via sorted/disjoint ZeroIDs. Warehouse goods must be positive. Do not
  convert a hotbar link (seed 256+crop, build 2+kind, materials 1) into item
  stock or treat the empty shortcut 0 as the wheat seed. Freeze exactly
  three slots and all 65,536 numeric shortcut interpretations, including
  formerly buildable kinds (Shed, Barn, Hive, etc.) and nonbuildable Path.
- Object kinds 0–27 are fixed slots (house,shed,well,barn,coop,glass,mill,
  windmill,stall,fence,gate,path,bloom,bench,lamp,oak,birch,spruce,rock,weed,
  barrel,planter,hay,scarecrow,sign,picnic,silo,hive). Keep the mandatory
  starter prefix and exact ordinal ordering. Do not reinterpret ordinal
  as a durable entity ID. Preserve stable string tree TypeID and existing
  entity IDs (animal/pen/hive/warehouse/processing), not sprite paths.
- Terrain enum 0 grass/1 road/2 water/3 bridge/4 falls/5 dock; 128×200
  map, 16 native pixels per cell, row-major cell ID = row*200+col. Crop
  fields have explicit keyed state; absent default object/plot is not the
  same as an explicit removal of a baseline entry. All sparse overrides/
  tombstones need the exact pinned interpretation.

## Map identity proposal (before any V2 cutover)

The existing registry digest is intentionally broad (gameplay **and** art).
Keep it for in-process startup consistency; do not persist it as the sole
private map baseline identity. A valid art-only content revision should not
strand already-cut-over V12 farm rows.

`persistcatalog.Capture()` returns a separately versioned persistence digest:
actual ordered starter objects (including static tree identities), baseline
plots, all terrain classifications, resolved geometry/ground/ownership flags,
tree species roots/harvest profiles, gate/fence/shore collision calibration,
immutable authored resource catalog (every ID, resolved ground/anchor, item, hits, yield and respawn cadence, regardless of live visibility), farm-side portal and starter position, and map dimensions. Price and display metadata,
sprite paths/source rectangles/draw shifts, wind/brush, and town-only
presentation do not determine sparse private-farm reconstruction. The
full registry digest is separately returned and must retain the existing
in-process consistency check; never replace that check with a looser one.
Capture once at startup; not per decode, movement tick, or query. The
initial bundled golden is `8e9e6af9e789988a28cbe6ed2b30534ed9eaafebefe69d81c1a22155d462a7bf`.

The digest is not a general-purpose proof of future gameplay compatibility:
new persisted item/enum meaning, altered resource timer semantics or durable
town/interior catalogs still require the relevant versioned migration and
validation gate. Town/interior visits are transient online, but resident
progress/furniture identities remain durable auxiliary data. Do not mistake
mutable State.Seed weather RNG for baseline terrain generation identity.

For S2 adoption use the helper's PersistenceDigest as the *new* prototype
MapDigest and RegistryDigest for the existing runtime guard. No silent
fallback to current map when old digest mismatches; preserve the old pinned
base to reconstruct old overrides and migrate under owner CAS, then compare
canonical V12. If changed geometry/slot meanings cannot be migrated, fail
closed with useful diagnostic. Do not drop digest validation or restore old
backup over a newer farm. If any farm already uses old prototype digest,
treat the change as a separate codec migration, not an in-place rewrite.

## Reproduction and acceptance

Standalone S3 gate (no DB/art):
```sh
go test ./internal/mmo/persistcatalog
```

The integration gates are behind `storagev2_integrated` because the
independent S3 branch does not include S1/S2 runtime. On the merged
integration tree (S1/S2 available), run:
```sh
go test -tags storagev2_integrated -run '^TestS3' ./internal/mmo/persistv2 ./internal/mmo/domain/storagecodec
# On explicitly disposable local PG with loopback DSN, applied migrations:
go test -tags storagev2_integrated -run '^TestS3PostgresCatalogParity$' ./internal/mmo/storage
```

S1 gate compares all -100..300 ID values, actual Split/Join for zero and
positive quantities, and rejects noncanonical alias keys. PG witness applies
actual migrations on an isolated schema and evaluates the installed CHECK
predicates for inventory_items and economy_ledger against the same 75 IDs.
An additional synthetic V1 save imports through the official V1→V12 seed chain,
then checks all 28 crop identities, legacy crop aliases/hotbar, unit quantity
scaling, absent starter plot, byte-unchanged source, and canonical parity with
both chunk sizes.
The fresh-process S2 restart fixture uses actual sow, a baseline plot
tombstone, native swap-last natural object removal, canonical V12 and
the real Hybrid+EconomyCodec. Test each 16 and 32 chunk size: original
process, same-content fresh process, parsed art-only and town-name revisions (must retain
canonical V12), changed scatter/base and sole collider (must reject). Standalone identity
checks also reject changed collision geometry.

Observed on scratch composition of #94 72cd636 and #95 583c918: S1 ID gate
and real PostgreSQL 17.12 CHECK parity PASS; original S2 failed art-only
restart in **both** chunk sizes (same-content restart PASS). With an
unpublished integration-only substitution of the proposed helper for the
persisted digest, 12/12 subprocess checks PASS, including both changed-base and collider
rejections. No underlying codec or SQL was changed in S3. Until S2 adopts
and independently reviews the proposed compatibility rule, the tagged
restart gate is expected to fail. This is not a production migration claim.

Visual/fixture parity after full integration: compare legitimate before/
after full-farm JPEG in desktop at same camera/time and real authorized art,
including terrain edges, objects/trees, planted stages/quantity, pen/
hive identities, inventory categories/hotbar, removal tombstones and
no unexpected respawn/default object. Never export paid raw art or put real
saves into Git; this lane's synthetic fixture is generated at test runtime.

### Independent review corrections (P1/P2)
The previous draft used State.SurfaceResources, which excludes depleted
and deferred resources. Even an authored node currently hidden by a starter
Oak changes future collisions and rewards. The new detached
river.SurfaceResourceCatalog captures all authored rows, in stable ID order,
never live Remaining/visibility. Material is resolved to FarmItem and
geometry is the same physical rectangle used by the domain. The golden above
changes **before** V2 cutover; old draft golden f89d07ad is not compatible.
The full registry digest is unchanged by the independently embedded resource
catalog, making this separate fingerprint essential.

Standalone tests exercise fixed buildable/nonbuildable shortcuts and detached
resource values. The opt-in restart witness compiles an alternate executable
with Go overlay of the embedded resource catalog only, placing a synthetic
stone at the starter Oak (49,81). It checks hidden visibility before Oak removal, same-catalog restart
after native Oak removal / bounded UTC catch-up and rejects cross-catalog
restart even though full registry digest is equal. Run on S1/S2 composition
after adopting this helper:
```sh
COZYFARM_S3_RESOURCE_BUILD=1 go test -tags storagev2_integrated -run '^TestS3HiddenResourceRestart$' -count=1 -v ./internal/mmo/domain/storagecodec
```
10/10 fresh child processes passed on unpublished helper substitution with
S2 4a74647 and S1 583c918, both chunk sizes 16/32. No change to authored
map JSON, production codec, or storage activation.
