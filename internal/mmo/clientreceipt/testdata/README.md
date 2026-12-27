# Commerce/social/forge receipt projections

The JSON fixture contains 40 distinct successful intent/result pairs covering
28 action types. It was captured from real domain.Execute outputs of the
existing synthetic authoritative domain tests in parent e6903ba (parent
422a2bd). A temporary print at the successful Execute return marshalled only
type/payload/result, then was removed. The domain test command was:

    go test ./internal/mmo/domain -run 'TestM2(TownTrade|TownCommerce|Social|Forge|Furniture|Kitchen)' -v -count=1

No save snapshot, credentials, art, personal data or actual live-server result
is included. Fixtures preserve real V12 quantities, stable IDs and venue,
including repeat greeting with affected=0, both trade modes, partial stall
claim, fair thresholds, four garden materials, and actual interior moves.

The validation helper checks correlation and exact projection shape only. It
checks current authored immutable V12 trade/deposit/reprice prices, fixed
forge/furniture/local-order/fair/collection amounts against canonical rules.
It never locally executes an economy action or infers frozen offer/lot terms,
mutable balances or eligibility; server receipt unit price and total are
also checked for arithmetic consistency.
Frozen resident-offer contents (and fair-return slot, which does not echo its
slot in the receipt) cannot be established from the receipt alone. Current
resident deliveries consume sorted unique bag inputs. A receipt must never
be considered confirmation until the caller has obtained the authenticated
authoritative snapshot/revision; it may not modify client-owned gameplay.

## Core field/inventory/livestock receipt projections

core-receipts.json uses the same temporary successful Execute capture from
the exact base domain. It contains all 22 initial field/inventory/livestock
command types, including water pattern, resource strike, ordinary water,
V12 hive upgrades/collection and legacy batch handling. Domain command:

    go test ./internal/mmo/domain -run 'TestNativeFarmLifecycle|TestM2(Field|Refill|Surface|Inventory|PenFeed|PenExact|HiveCollect|RetiredPen)' -v -count=1

Together with the 23 actual build/service tests and the 28 commerce/social/
forge types above, every plain registry command has actual domain receipt
coverage. Cadence transport receipts are separate and must not broaden plain
raw command validation.
