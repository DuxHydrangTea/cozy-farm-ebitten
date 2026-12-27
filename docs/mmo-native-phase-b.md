# Native MMO Phase B — construction, tree and hive

Native B opens Xây & mở rộng. PgUp/PgDn or click selects a catalog item.
P buys one stock item, C crafts one from wood, G places stock, M selects an
exact existing source and destination, R selects an exact reclaim target.
Each action is a distinct explicit review/confirmation and server receipt.
No automatic placement or optimistic cost/stock update. T separates tree
saplings and hive stock; tree seed purchase remains the real Liên town
service; hive buy has its own canonical single-stock command.

The current V12 offline B/P path (river.go calls State.Acquire) and M2
build_acquire both explicitly permit coin purchases at the farm. The
earlier Cường NPC construction/furniture routing requested by the user is
not implemented in this source baseline; there is no carpenter command or
venue in the current M2 registry. The UI here preserves actual V12 server
parity rather than removing functionality or pretending the NPC routing
exists. A future NPC design is a separate server-authoritative contract
change, not part of this client conversion.

Spatial quote uses server-read stock and exact native foot/subtile, real
object refs (including Pen.ID, WarehouseID, StationID, or stable tree/hive
ID). Read-only native preview's isolated trial matches domain placement/
reclaim, including route and pen restrictions. Every impacted pen with
changed capacity/topology is listed by stable ID/foot and before-after
capacity plus herd count; all pages must be reached before explicit
confirmation. Existing ghost renderer shows actual proposed sprite,
footprint and service door; no trial commit to current snapshot or
client-generated identity on wire. The shared fresh stopped lease/revision
view must pass at confirmation; pending action, focus loss, changed
pose/mode/revision or exact ref invalidates review. Raw command retries
remain the same UUID and payload.

Scope: native only. TCP/DB integration, actual GPU visual acceptance and
Cường future venue are not inferred from source/domain tests.
