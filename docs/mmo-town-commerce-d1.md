# Native MMO town commerce D1

This native client lane opens only Liên (`seed-house`, native approach [12,8])
and Hải (`produce-hall`, [25,44]) through the existing authenticated town WS and
canonical `town_trade` command. It requires the separately reviewed server
**exact mode admission** seam, advertising `mode_commands_bound:true` in the
owned full farm response; missing/false capability disables fresh and recovery
mode commands, with no legacy M2 fallback. No client-side game/ledger mutation,
local Begin/Commit/MeetResident/RefreshResidentOrders or save writer is called.
Legacy M1 isolated tests still use M1 command transport, not M2 headerless fresh.

## Shared mode command API

`NewModeCommandIntent(auth, loaded, scope, request)` owns immutable canonical
request bytes and exact verified account/farm/scoped capability. `ModeCommandAPI`
provides `CommandFarmMode`, `CommandTownMode`, `ReplayModeCommand` with
opaque intent, actual socket for fresh commands and no header for receipt-only
replay. Farm uses existing exact origin/bearer/owner/pose/revision/stop-ACK guard
(the stronger atomic stopped-witness lane composes at that helper). Town uses
actual socket origin/bearer digest, negotiated server generation, validated
latest fresh idle self frame and exact local stream/actor/channel. It does not
assert a stop ACK: the town wire has no sequence echo. The shell additionally
requires desired Stop and physical neutral before confirmation; server applies
current authoritative service/reach, not a client quote or location. Fresh sends
only scope's generation header. Replay checks current authenticated owner and
server capability via `/me` and `GET /farm` before headerless POST; an older
server that would treat it as a new action cannot receive it. 401 rotation
retries only receipt lookup (same body/UUID/revision), never recaptures a
replacement lease. Known receipt → owned GET at/above receipt revision; no POST
retry after acknowledged success. Network uncertainty retains exact intent;
recognized stale/forbidden fresh/no-receipt rejection requires a new deliberate
quote rather than a resent new ID. No extra client time, price, quantity result
or arbitrary coordinates in the DTO.

Native `sendFarmCommand(q)` and `sendTownCommand(q)` delegate one scope-aware
sender; `unresolved` keeps only UUID/payload/revision plus separate per-owner
origin scope, not tokens, sockets or claimed authority. A retry from another
mode dispatches the same origin scope, never the currently visible menu. On
valid receipt the floor persists through auth expiry/re-login; when a town
token rotates or acknowledged GET fails, close exact old stream into explicit
recover-join with retained channel/floor (not an optimistic farm resume). On
invalid/uncertain response show pending state, stop movement, block unrelated
UUIDs, R replays same intent or Esc logs out while retaining per-owner intent.
Where GET proves current revision, replace private state on update thread only.

## Modal

E at the correct real native service opens a dedicated presentation-only shop.
Require current exact live opted-in stream, fresh idle self, desired stop and
physical neutral; wait a new self sequence after modal stop before review.
The temporary `mmoTownProjection` overlays the server self pose on a detached
read view; `TownTradeItems` and `QuoteTownTrade` are used only as pure queries.
Scope reviews to owner/farm, fixed revision, both stream/lease generations,
channel/self actor, exact venue, item, selected quantity, all quote values.
Recompute and compare every value on confirm; changed revision/pose/venue/
price/wallet/bag/capacity invalidates review. Quantity chosen explicitly within
read-only native limit and protocol max, never silent clamp during confirm.

Visual design follows existing illustrated shop: Liên seed/feed and Hải bag-only
sell use 6 icons/page, stable item selection, V12 unit price, bag count, exact
quantity +/-/preset/max, total and projected wallet/bag after transaction.
The right review panel clearly says server revalidates and projected balances
are not yet committed. Two-stage review with default Cancel focus, mouse
press/release on same control, keyboard/D-pad navigation, PgUp/PgDn,
quantity ±, ×1/preset/max. Focus interruption invalidates review/armed pointer;
closing modal requires neutral physical movement before restarting. Pending
network outcome locks all confirmation/editing. No invented opening hours:
current native service/quote rules are used; if server rejects an action, show
reselection, don't claim shop open or force a local state change. Existing
art/icon helper only, no new assets.

## D2+ staged plan (not enabled by D1)

F2 town journal/market: unified read-only book with explicit tabs for resident
orders, journal and market/fair, preserving farm B/C F2 work rather than creating
a second ledger. Resident order tab uses current durable offer IDs, frozen
needs/reward, correct venue and bag; no `RefreshResidentOrders` from client.
Hải bag sale is distinct from shipping, warehouse or legacy stock. Quầy của tôi
uses four actual slot views (empty unallocated read model until server action),
closed/open state, real escrow and price percent from authored choices; use
typed deposit/withdraw/reprice/open/close/collect. Market collection may be
partial; receipt and GET determine remainder. Hội chợ uses durable instance day,
entry slot, canonical lot info, explicit milestone 2/4 and claim flags. No local
`EnterTownMarket` or synthetic allocation/timer. Tree buy, forge/kitchen,
garden/greet/gift and journal/Nature only after their existing typed routes,
mode generation/review rules and native input QA. Disabled future controls do
not expose fake buttons or execution fallback. This patch intentionally does
not modify Pink fishing/indoor or Silo farm panels.

Tests: pure real loopback mock WS/HTTP locks fresh exact generation and
headerless replay under auth refresh, malformed capability and downgrade denial;
native headless shell mock-wire test drives actual Liên/Hải modal review/confirm,
server native domain mutation and owned snapshot install. No paid art or local
save used. Actual integrated backend/native visual acceptance remains separate.

Fresh plain Farm/Town intent construction captures the validated original
socket's local epoch and exact wire generation. Neither reconnect nor an
identical wire generation can bind the immutable request to a different
socket. The legacy-upgrade receipt-only constructor deliberately has no
binding; it can only send a headerless historical receipt query after
verifying current bound capability.
