# M2 livestock/hive interactions

All commands use authenticated farm ownership, the shared typed registry,
server-observed time, expected revision and request-receipt CAS. These
five actions operate only at a real reachable farm entrance and never
accept quantities, prices, lifecycle fields, a player position, or
client-generated object state.

| Command | Payload | Result |
|---|---|---|
| pen_feed | row, col, pen_id | Fill trough as far as owned ration bag and herd capacity allow |
| pen_feed_next | row, col, pen_id | Feed only the actual next production forecast's unmet need |
| pen_collect | row, col, pen_id | Collect all that fits, prioritizing real eggs/milk then legacy goods |
| hive_collect | row, col, hive_id | Collect actual existing honey; original all-or-nothing bag rule |
| hive_upgrade | row, col, hive_id | One existing level upgrade at domain-computed V12 price |

Rows/columns identify the exact bottom-center object foot, not doors,
covered cells or arbitrary object indexes. Pen ID zero is valid only
when the actual legacy Standard pen has nil metadata. Any nonzero ID
must match the current placed pen exactly. Hive ID must be nonzero and
match both foot and actual placed hive. The authoritative persisted
player must be within 25 native pixels of the exact door and have a
collision-valid route to it. Existing hive reach additionally enforces
the southern side.

The optional `livestock` result contains actual item/quantity lines,
feed added and trough balance for feed, remaining goods, and for upgrade
the new level and signed coin delta. Quantities use V12 units (egg cycle
10, milk 20, hive honey output 10 per bee), including partial collection
of fewer units. Any rejection discards the transaction-private candidate,
including tentative catch-up. No changes to M1 result bytes; the optional
field is omitted outside these commands.

Deferred: animal buy (requires NPC commerce context), pen upgrade/
conversion (separate construction and layout UX), retirement/reclaim
(held products and herd semantics), silo, processing, hive purchase/
placement/move/return. Those are not accepted as generic Interact and
are not silently routed by these commands.
