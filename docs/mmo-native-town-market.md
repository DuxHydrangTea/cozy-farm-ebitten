# Native MMO quay-booth / garden-booth
The E (or controller A) modal opens only at the authored, reachable stall or
fair venue on the current idle, authenticated town stream. It requests an owned
full Me/Farm read; mode-bound capability, owner, room/lease, current pose,
revision floor and a fresh subsequent stopped self frame gate every preview.
A stale observation (15 seconds or crossing the next cursor minute) requires
explicit Đồng bộ. There is no periodic market/fair GET, view-generated local
clock, optimistic transfer, or offline EnterTownMarket/Commit call.

All ten typed routes: stall deposit/withdraw/reprice/open/close/collect and fair
entry/return/special order/claim. Slots are explicit 1–4; selected item, exact
quantity, actual V12 unit price/lot, 90/100/110%, and immutable quoted result
are reviewed separately. Existing closed-lot metadata and historical receipts
are retained; historical legacy lots are labeled. Withdraw rejects rather
than clamps; collect intentionally quotes the actual bounded payout and
remaining escrow. Fair uses explicit current/old instance day and entry slot,
actual category, one V12 lot, stock reward or coins. No fake market is allocated
for an uninitialized save: first deposit/open/entry/order uses read-only
authored rules and B0 preview, while the server initializes on a valid commit.
Existing instances use the actual read-only canonical quote, discarding its
transient ticket. A newly selected intent is re-quoted on exact current data
at confirmation; only shared mode-bound sender + validated receipt + owned GET
may change displayed farm state. A changed mode, lost focus, expired observation
or stale quote never replays automatically.

Testing scope: native shell headless TCP/WS synthetic owned repo/auth/pose
fixture, real server-domain projection and receipt validation for all ten
routes. No actual physical input/GPU screenshot or PostgreSQL claim.
