# Native gameplay coverage status (diagnostic)

The current protocol registry contains 74 typed generic commands. Native source
has an intent path for 73 player actions; `water_pattern` is the internal
server-decided charged-watering operation within tool cadence, not a raw player
action. This is a source/route coverage statement, **not** a claim that every
screen is visually approved or that the game is production-ready.

| Native lane | Player actions | Entry points |
|---|---:|---|
| Timed tools & F2 shipping | 8 | six timed tool intents (sow, water, harvest, hoe, clear, surface strike); ship/withdraw via F2 |
| Refill & construction | 12 | E at a well/valid shore; B build/craft/place/move/reclaim, tree and hive stock/placement/return |
| Livestock & apiary | 9 | E near actual pen/hive service: buy/upgrade/convert/retire/feed/next dawn/collect, collect/upgrade honey |
| Farm production & logistics | 11 | E near actual shed/silo/greenhouse/mill/windmill/stall: warehouse deposit/withdraw, silo deposit/withdraw/auto, greenhouse seed, station start/collect, legacy batch start/sell, stall material sale |
| F2 work | 4 | three recipe choices via `farm_process`, daily fodder, exact local order, watering upgrade |
| Town merchants and kitchen | 6 | Liên/Hải trade, tree buy, Sơn forge upgrade, resident delivery, kitchen start/collect |
| Market & fair | 10 | actual market/fair venue: deposit/withdraw/reprice/open/close/collect, entry/return/order/claim |
| Nearby residents & garden | 5 | greet/gift at real resident stance; donation/claim/inauguration at garden |
| Journal / Nature | 4 | F3 read story, pin/unpin, collection claim and observe; observation checks asset readiness and exact town lease |
| Interior furniture | 4 | E at private farmhouse, authoritative enter/leave/movement; buy/place/move/reclaim in room panel |
| **Total** | **73** | all current registered player command types |

Fishing is a separate typed server runtime/intent/receipt protocol, not an
extra generic command. Its native path opens on a real eligible stance or owned
pending catch, uses server status and timed input edges, and reconciles the
actual durable receipt/GET. Closing, losing focus, movement, mode replacement,
or failed/ambiguous reads do not create a local catch or fresh retry UUID.

The authoritative command registry determines where an action is legal. The
native client does not silently migrate a farm-only animal purchase, building
purchase, watering upgrade or local order to a town NPC. Redesigning those
roles is a separate gameplay feature if later requested. No new animal breeds,
recipes, decor, prices, yield, timestamps or art are invented by the online UI.
The offline main branch is retained. The online-only F1 help panel and
local reduced-motion preference are independent of the farm database. F4
uses the existing full-world JPEG renderer on one verified private snapshot.

## Remaining acceptance, not hidden behind coverage numbers

- Run the complete exact-head native actual TCP/WS witnesses, full backend
  tests/CI, PostgreSQL restart/overlap/mixed-load test, and independent review.
- Test actual full asset rendering and physical input at 1280 and 960,
  including button bounds, modal ownership/focus, map/JPEG, local presentation
  options and game feel. Scripted shell callbacks and rendered GPU fixtures
  are different levels of evidence; report them separately.
- The private dev server remains loopback-only; public deployment, operator
  configuration and long-duration production load are separate gates in
  `mmo-private-qa-and-deployment-gate.md`.
