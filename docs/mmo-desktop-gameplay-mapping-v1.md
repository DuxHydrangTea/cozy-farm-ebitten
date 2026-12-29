# MMO native desktop: complete gameplay mapping plan V1 (design only)

Base for this document: root #85 candidate
483a606b88b37616358607e27f9ac1e7da5181ad / tree
ae772f902ad9bef05fb438566c685d8a9828ca37. Read the actual Pink native
client at 5661463db5f5c6a8ee8e9122bdfe465869688d08 / tree
94da9dbd2720ff1d8ce40fb5fbac4d06c0dd4332 (also integrated as local
7ae89d4 in the root client checkout). The existing native offline UI is a
reference, not an online input handler. No implementation/merge is approved
by this plan. No new assets, personal save, economic rebalance, multiplayer
shared farm, NPC purchase redesign or gameplay simulation on the client.

## Baseline and scope

The plain registry and clientreceipt validator cover 73 distinct types; a
validated receipt is **not** a UI or playable-feature claim. Mode source:
internal/mmo/domain/town_projection.go (LocationsForCommand), protocol
payload definitions, domain handlers, and the clientreceipt package. These
are exact current V12 commands, not hypothetical translations of a button.

Pink's actual user-facing routes: 6 tool intents (sow, water, harvest, hoe,
clear, strike_surface; Clear selects a real surface node instead when
appropriate), plus 2 shipping commands (ship, withdraw_ship) through the F2
inventory panel. Older M1 single-tile compatibility is retained only when
the M2 movement/cadence transport is not enabled. The seven timed registry
types include water_pattern, which is an internal effective cadence
operation, **not** a seventh selectable direct action. Water hold uses a
server-decided charge and owned level, while plain water still accepts only
one affected tile. Thus 8 explicit UI actions, 1 server-internal effective
type and 64 remaining user-facing actions are accounted for below.

Pink's implementation already has NewNonToolCommand, ExecuteCommand,
validateCommandReceipt -> clientreceipt.Validate, same-UUID retry,
acknowledgedFloor scoped to account/farm, authenticated re-read,
installMMOSnapshot and cadence visual tracker. The existence of the general
constructor is not evidence that the corresponding menus are wired.
Town transport helpers and town peer/channel rendering exist separately
(river_mmo_town.go), but the #85 Pink native shell has no full town mode
menu integration. Four furniture types are in the registry yet require the
upcoming indoor runtime and authenticated indoor generation. Fishing is a
separate forthcoming transport, not a raw command. Web/WASM is outside
Pink's !js native shell and must not be reported as done.

Notation: **P** = implemented native Pink user route above; **C** = cadence
effective operation only, never available as raw POST; **F** = farm direct
UI outstanding, #85 server handler exists; **T** = town UI outstanding,
requires actual town mode and lease; **J** = journal action, farm OR town
mode, not indoor; **I** = indoor runtime required, disabled until delivered.

## Source of truth and safe shared UI architecture

1. Keep a single immutable authenticated durable farm snapshot, including
   server time, schema/revision and account/farm identity, on the Ebitengine
   update thread. The persisted position is a checkpoint, not live feet.
   Every panel receives a read view combining that snapshot with the
   validated latest server pose (mode, exact same account/farm/session,
   generation, revision and connection epoch). Do not write pose into
   loaded snapshot or serialize a modified preview State. Do not use a
   local animation frame as economic time. While actor revision exceeds
   snapshot, block intent creation until GET catches up; likewise reject
   stale pose/session callbacks. Timestamp labels may use server-derived
   presentation time but no Advance/production settlement.
2. Split reusable offline panels into render/layout + local selection +
   read-model preview + intent sink. Reuse icons, keyboard/mouse hitboxes,
   focus, confirmation and accessibility, not stepRiver, construction,
   farmActivate, updateInterior, townPlay or their commits. The existing
   riverGame has writeful helpers even during opening/preview (e.g.
   openResidentOrders refreshes orders, EnterTownMarket allocates market,
   preview tickets capture a State owner and cache). Enumerate every call
   boundary before reuse. Do not call State.Use/Interact/Place(...,true),
   Acquire, Commit*/Begin* for commit, TryTravel, Enter/LeaveInterior,
   Ship, RefreshResidentOrders, Mark/Claim, Advance, Save, or mutate
   Economy/Objects/Fields/Stock/Hotbar/Player in the canonical online State.
   Modal opening, hover, Draw, cancel, focus loss must generate zero network
   mutations and preserve byte-identical authoritative snapshot. Render
   caches may be local and discarded after authoritative installation.
3. Prefer existing value-only views and quote helpers verified read-only:
   BagQty, BagSpace, Stock, TreeView, HiveView, WarehouseView, SiloView,
   PenStatusAt, PenLifecycleSchedule, PenCollection/PlanPenFeed,
   LocalOrder, ResidentOffers, PlayerMarketView, FairMarketView,
   ProcessingJobs/Processing job DTO, GardenView, CollectionGroups(false),
   static item/crop/build/decor catalog. Some legacy Quote/Preview methods
   require real State.Player/visit or allocate a ticket; don't pass a stale
   outdoor checkpoint as live feet. Introduce a read-only projection API
   (snapshot + separately authenticated pose/mode, no gameplay action) or
   pure per-panel reducers extracted from those quote helpers. If a
   temporary presentation copy is required, initialize only its rendering
   context from the server-approved mode/pose, not via TryTravel,
   EnterTownMarket, EnterInterior or Move. No serialized temporary
   TownVisit/InteriorVisit, no ticket reused on later revision.
   For warnings/costs derived from immutable catalog vs current server
   stock, display "ước tính" until commit. For complex previews whose
   conditions cannot safely be projected, expose explicit review/confirm
   intent and server denial rather than invent permission. A future
   owner-mode-bound read-only quote DTO may be needed (see gaps).
4. Each user confirmation produces exactly one immutable
   protocol.CommandRequest using NewNonToolCommand(revision,kind,typedPayload)
   for non-tools. Timed tools use NewToolIntent + cadence only; no raw
   workaround, no client charge/deadline/elapsed, no local reward. A local
   draft (target ref, chosen quantity, confirmation flags, exact bound
   revision/lease) is invalidated on target change, incoming revision,
   changed mode/generation, close/focus loss. No awaiting-confirmation
   preview mints a receipt or consumes stock. Once sent, retain exact
   UUID/type/payload/expected_revision on ambiguity; do not generate another
   request or switch action while unresolved. Allow exact account-owned
   authenticated replay after mode/session change because server receipt
   lookup precedes new-admission gate; never retry as a NEW command under
   an old lease. Indoor generation header is a transport admission hint,
   excluded from gameplay payload/fingerprint.
5. Every new direct receipt must validate exact base revision +1, UTC,
   clientreceipt.Validate(kind, exact original payload, result), including
   V12 quantity, ID/ref, price, shape and unrelated/null/duplicate-field
   checks. No "HTTP 200 = success" or translated text as authority.
   Cadence has a separate receipt witness (surface node, effective
   watering pattern); never broaden the plain raw validator. Raise
   acknowledgedFloor immediately on validated terminal receipt even if
   GET/relogin fails. Install only owner-matching, validated server
   snapshot at >= receipt/floor and current presentation revision.
   Verify relevant actual before/after projections where available, e.g.
   item/coin/stock deltas, job ID/escrow, moved object ref, retired animal,
   no copy/delete after replay. No optimistic decrement/increment;
   no fabricated local save. Pending/timeout/429/unknown response are
   not terminal. Existing exact retry/terminal status discipline remains.
   If GET fails, hide stale actionable preview; show acknowledged revision
   and reconnect guidance. If future conditional GET is enabled, unchanged
   token is only valid with exact previously applied snapshot + identity;
   invalidate on command and use full snapshot until floor reached.
6. Online modal owns input ahead of movement, disables tools/other
   transaction and mode transition while review/commit outstanding,
   waits for stop ACK before reach-sensitive command. Only server pose
   and exact real approach/door are authoritative. Matching camera
   projection is for targeting, not reach or collision authorization.
   One active modal/one immutable intent per account/farm, no automated
   actions on Draw, repeated Enter, key hold, or frame update. Store
   selection by stable semantic ID/ref, not a pointer or mutable list
   index. Re-resolve after coherent snapshot and require fresh selection
   when target gone/changed. Use current V12 native units; never display
   legacy lot as current quantity.

### Canonical target adapters (shared)

- Tile = row/col in River (128×200), target from camera transform and
  verified input. BuildingRef = kind, foot row/col, sub_row/sub_col
  (0..3 only decor), object_id = actual Pen.ID or Shed.WarehouseID else 0,
  station_id = Object.Processing.StationID if present else empty. This is
  exactly domain.buildingRef; do not invent UUID, Index or hover footprint.
  Server checks build source/destination anchor within 64px; an object
  index is display-only. No raw Object/ownership/placement JSON.
- Pen ref = exact actual pen foot + durable Pen.ID; zero only an actual
  old Standard nil-Pen record, not wildcard. Reacquire ID after first
  successful transaction. Pen conversion can change anchor; retarget after
  authoritative snapshot. AnimalID selected from actual Herd ID.
- Hive/Tree ref = actual stable Hive.ID/PlantedTree.ID and exact foot.
  Do not use generic Build* for either. Tree species stable tree.oak,
  tree.birch, tree.spruce. Source and destination are exact tile targets.
- Warehouse ref = exact foot + actual WarehouseID, including 0 only
  legacy unallocated shed; stable ID is returned/assigned server-side.
  Station ref = full BuildingRef; job_id from current Processing.Jobs,
  not recipe list position. Legacy station operations use kind+foot
  (not typed bag outputs). Current job IDs and stock from latest snapshot.
- Town = actual private live player pose + current public channel lease,
  resident/venue ID from authored registry and trusted actor schedule.
  Persisted outdoor checkpoint must not be used to enter services.
  Furniture = actual InteriorPlacement.ID/decor/x/y (native room pixels)
  with exact indoor live socket generation; no arbitrary client room ID.
- Account ownership/farm identity and any mode selected from authenticated
  state and current server connection. Tokens never mode authority by
  themselves. Mode and generation changes cancel drafts, not an already
  admitted exact request; resolve that request through authenticated replay.

## Complete 73-type action matrix

Columns: command/status, native Screen / intended input, exact intent and
read-only preview/target. All command names refer to the existing protocol
DTO, all direct commands use confirmed revision and authenticated mode.
"Server": commit/reach/cap/stock/service/geometry is checked in the existing
domain handler; read-model preview is never authorization.

### Field tools and shipping (10)

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| sow | P Farm toolbar 1 / select seed / target tile | SowPayload row,col,crop_id from selected crop and BagQty(seed). Actual growth/stock only after receipt+GET. |
| water | P Farm toolbar 2 / hold+release over tile | TilePayload; server cadence derives charge/owned tier, tank, pattern and effective affected count. |
| harvest | P Farm toolbar 3 / select tile | TilePayload, Fields and CropTiming for readiness hint; receipt V12 product yield, not local grant. |
| hoe | P Farm toolbar 4 / aim soil | TilePayload, CanCultivate/field read; server-owned tier/pattern. |
| clear | P Farm toolbar 5 / aim annual/natural resource | TilePayload, plot/obstacle read; explicit annual-uproot review where native UI does so, no raw delete or inferred drops. |
| strike_surface | P toolbar Clear over exact surface | TilePayload; SurfaceResourceAt, node identity and expected output witness for cadence. No client hit count/quantity. |
| water_pattern | C effective held watering | Plain WaterPatternPayload exists but blocked in #85 cadence mode, NewToolIntent explicitly excludes it. Do not expose charge action or submit raw. |
| refill | F E at actual well / water-bank target, from river.go CanRefillAt | TilePayload row,col; tank/capacity read and real service/water reach. **No Interact fallback**, non-timed. |
| ship | P F2 Túi/Gửi, exact quantity review | ItemQuantityPayload selected item/count, BagQty and saleability, server dawn shipment not immediate payout. |
| withdraw_ship | P F2 Túi/Lấy lại | ItemQuantityPayload, ShipQty/MaxWithdrawShip; reject insufficient bag; no clamping or second confirm automatically. |

Recover UI after cadence: pending tool (including early release/cancel)
stays in original immutable tracker and status; hold position or stop, no
new panel transaction until terminal plus coherent GET. No client-owned
tool execution, tool upgrades take effect only on server.

### Construction/decor and forestry (8)

Source screens river.go construction, river_controls.go,
river_pen_build_ui.go, river_build_reclaim.go, river_forestry_build.go,
river_tree_shop.go; keep build toolbar/hotbar as presentation preferences.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| build_acquire | F B catalog, P purchase / C craft | BuildAcquirePayload kind, craft boolean. Catalog/Buildable/BuildCost, Stock/Coins/Wood and unlock hint. One new stock, never auto-place. Excludes hive/typed tree. |
| build_place | F B selected stock, Space/click place ghost | BuildPlacePayload kind,row,col,sub_row,sub_col,custom_pen,confirm_reduced_capacity. Current stock + pure geometry/pen diff preview; exact Standard vs Custom selection, second confirm if capacity falls. |
| build_move | F B/M pick existing object, move ghost / Space confirm | BuildMovePayload from full BuildingRef,to row,col,sub_row,sub_col,confirm_reduced_capacity; source and destination reach; preserve object metadata, active station escrow, pen herd. M selection is UI only. |
| build_reclaim | F B/R at exact object, deliberate second confirmation | BuildReclaimPayload target,confirm=true. PreviewBuildingReturn/PreviewPenReclaim read results; block loaded/unsafe/special tree/hive; legacy Path retire semantics preserved and no refund inferred. |
| tree_buy | T E Liên seed-house, sapling tab | TreeBuyPayload species,quantity exact. TreeCatalog/TreeStock, current shop pose and wallet read; no purchase from B farm preview. |
| tree_place | F B forestry tab, place typed sapling | TreePlacePayload species,row,col; stock/TreeCatalog + mature-root route/clearance preview, no new ID from client. |
| tree_move | F B forestry M select planted tree, place at destination | TreeMovePayload tree_id,from,to exact tiles; TreeView id/stage/geometry/age to render; server preserves age/hits. |
| tree_return | F B forestry R, explicit exact tree confirmation | TreeReturnPayload tree_id,row,col. Same-day+undamaged stock return rules from TreeView.CanReturn, no raw Remove/refund. |

Do not reuse offline NewCustomPenObject as authority to allocate a stable
pen ID. Build ghost may derive shape only; server assigns metadata on
success. Existing Place(o,index,false) / pen preview helpers may update
transient caches; isolate extracted pure read model, never share commit
variants. After move/reclaim/convert, resolve returned ref and verify
latest snapshot, never rely on old object index.

### Warehouse, basic processing, legacy material/service (7)

Source river_warehouse_panel.go (E at shed), river_farm_panel.go F2
workshop, river_workshop_batch.go, river_stall_sale.go (farm stall
material review), native physical legacy station interaction.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| warehouse_deposit | F E shed, select category/item and quantity/confirm | WarehouseTransferPayload warehouse_id,row,col,item_id,quantity; WarehouseView + BagQty and shared capacity. |
| warehouse_withdraw | F E shed, withdraw tab/review | Same DTO; actual stored qty, BagSpace; no auto-transfer or stock clamp. |
| farm_process | F F2 Sổ nông vụ/Xưởng, recipe card + batches | FarmProcessPayload recipe_id (0..2),batches (1..10); FarmRecipeAt/current V12 batch plan. Actual inputs and outputs from receipt + GET. |
| cut_fodder | F F2 Xưởng, free fodder button | CutFodderPayload {}; daily availability from server clock/economy, quota and room from current view. No client reset timer. |
| stall_material_sell | F E farm Stall, separate Gỗ sell review | StallMaterialSalePayload row,col,quantity; exact stall approach, PlanStallMaterialSale and wood ledger; not ordinary produce shop or shipping. |
| legacy_batch_start | F E physical Glass/Mill/Windmill legacy stock section | LegacyBatchPayload kind,row,col; PlanLegacyBatch old wood cost, Work and RealtimeWorkDueMinute. Do not conflate with typed recipes. |
| legacy_batch_sell | F same legacy section, sell whole station stock | Same DTO; PlanLegacyBatch stored goods and value. Not a bag sale; no split/client quantity. |

Warehouse level upgrade and separate old Gỗ storage transfers do not have
matching raw 73 commands. Disable these buttons online or add separately
reviewed commands (see gaps); do not emulate by mutating Stored or depositing
a made-up wood ItemID. Legacy station buttons previously reachable through
generic Interact require an explicit server review screen, not generic E
mutation. Global F2 workshop actions remain distinct from physical services.

### Pens/livestock and hives (13)

Source river_farm_panel.go farmPen, river_pen_panel_ui.go,
river_pen_collect.go, river_pen_build_ui.go, livestock lifecycle
cards/retire review, river_hive_ui.go. E near real animal or hive door.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| pen_feed | F E pen panel, Nạp đầy | PenTargetPayload row,col,pen_id. PlanPenFeed.ToMax/actual bag feed and trough. No client qty. |
| pen_feed_next | F E pen panel, đủ cho kỳ tiếp | Same DTO; PlanPenFeed.ForDawn and realtime schedule hint. Server chooses exact feed; no artificial dawn. |
| pen_collect | F E pen panel, Thu sản phẩm | Same DTO; PenCollection stored/room, actual receipt may include product and legacy goods / partial transfer. |
| pen_buy | F E pen panel mua con review | Same DTO; PenStatusAt capacity/herd/species/QuotePenAction. Server chooses stable animal ID, exact one purchase. |
| pen_upgrade | F E pen panel nâng cấp review | Same DTO; current level/capacity/wood/stone/coins quote. Meaningless or unavailable upgrade denied. |
| pen_convert | F E Standard→Custom review; explicit confirm | PenConvertPayload row,col,pen_id,confirm; actual quote may select new foot, fences/gate stock and area, no user-provided shape/IDs. |
| pen_retire | F E pen lifecycle details, exact retired animal and confirm | PenRetirePayload row,col,pen_id,animal_id,confirm; actual Herd ID + PenLifecycleSchedule/goods zero. Cannot accidentally retire another slot. |
| hive_buy | F B hive catalog, P buy one | HiveBuyPayload {}; HiveStock/coins/static price. No generic build acquire/craft. |
| hive_place | F B hive typed ghost, Space confirm | TilePayload row,col; HiveStock, valid farm grass and actual service/route geometry. |
| hive_move | F B hive M, exact ID and destination | HiveMovePayload hive_id,from,to; HiveView stable ID/level/honey/time; no reset timer. |
| hive_return | F B hive R explicit confirm | HiveReturnPayload row,col,hive_id,confirm. Tier1 empty return only; use CanReturn projection. |
| hive_collect | F E hive door, collect all review | HiveTargetPayload row,col,hive_id; HiveView.Honey plus ItemRoom, no client qty. |
| hive_upgrade | F E hive door, review next tier | Same DTO; HiveView level/capacity/timer and current price hint; actual cost from receipt. |

Use V12 animal stage/production/expiry forecasts from server snapshot;
same adult sprite for juvenile if existing art. Preserve actual 12/12 pen
layout preview and warnings, no hidden herd/production mutation.
Current registry pen_buy is farm-door direct. If product direction later
requires town NPC delivery or additional color variants, that is a distinct
server design, not a client "teleport" to a pen or fabricated NPC contract.

### Silo, greenhouse, timed stations and watering upgrade (7)

Source river_silo_panel.go, river_greenhouse.go, river_timed_workshop.go,
river.go U. Existing native service panel controls preserved, modern
timed queue separate from legacy batch and F2 instant recipes.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| silo_deposit | F E actual south service, Cám dự trữ review | SiloTransferPayload target BuildingRef,quantity; SiloView shared reserve/coverage and bag ration. |
| silo_withdraw | F E silo withdraw exact quantity | Same DTO, reserve/room; no hidden draw from bag or warehouse. |
| silo_toggle_auto | F E silo auto-feed review | SiloTogglePayload target only. Show current Auto and desired opposite from same revision, never submit client boolean/count. |
| greenhouse_seed | F E Glass seed extraction, select crop then confirm | GreenhouseSeedPayload target BuildingRef,crop_id; PlanGreenhouseSeed exact V12 produce input, seed output; no free seed purchase. |
| station_start | F E Mill/Windmill, recipe/crop/batches review | StationStartPayload target BuildingRef,recipe_kind,crop_id,batches; TimedRecipe and bag/queue slots. Pending receipt is escrow not completed output. |
| station_collect | F E same station queue, exact ready job | StationCollectPayload target BuildingRef,job_id; persisted Processing.Jobs and ReadyMinute, output/room preview. No client-computed completion or collect by list index. |
| watering_upgrade | F farm U upgrade confirmation | WateringUpgradePayload {}; current Level/Can/Capacity/coins. #85 domain farm only, not forge axe/hoe service. |

Station/hive/silo time labels from real server cursor and current durable
timers, show unconfirmed pending, do not locally call Advance to mature.
Station IDs may be initially empty legacy refs only where server supports
assignment; after first commit read actual assigned string. Furniture and
processing job IDs never inferred from next counter.

### Town commerce and farm order (13)

Source river_town_trade.go / draw, river_local_orders_ui.go,
river_resident_orders_ui.go, river_player_market_ui.go. Town mode must be
actually joined via server portal with private player pose before E opens
service; a channel listing alone is not live mode. Farm local order is F2.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| town_trade | T E Liên seed-house buy / Hải produce-hall sell, quantity review | TownTradePayload mode,item_id,quantity. Actual service, BagQty/Room, wallet, current catalog price read. Keep buy/sell source separate; no shipment or legacy stock from bag. |
| local_order | F F2 Đơn hàng, select current offer/confirm | LocalOrderPayload sequence; LocalOrder() offers and exact stored needs. No locally generated next order. |
| resident_delivery | T Hải board / eligible inn order, selected offer and confirm | ResidentDeliveryPayload offer_id from current ResidentOffers; frozen actual needs/reward, current venue and bag. Not LocalOrder sequence. |
| market_deposit | T E quay-booth, select closed slot/item/count/percent | MarketDepositPayload slot,item_id,quantity,percent; PlayerMarketView slot, bag and current authored percent choices. No synthetic sale. |
| market_withdraw | T quay-booth closed slot, select count/confirm | MarketWithdrawPayload slot,quantity; item identity derives from current slot; receipt/snapshot confirms exact return. |
| market_reprice | T quay-booth closed occupied slot, percent review | MarketRepricePayload slot,percent; no client unit_price. Historical sales unchanged. |
| market_open | T quay-booth, Mở quầy confirm | MarketNoArgsPayload {}; currently closed, server schedule/time. Server may issue actual hourly sale at boundary. |
| market_close | T quay-booth, Đóng quầy confirm | {}; current IsOpen from server snapshot, no local settlement. |
| market_collect | T quay-booth, Nhận xu | {}; unclaimed escrow and wallet headroom; receipt may be partial, never mark zero unless GET confirms. |
| fair_entry | T E garden-booth fair, choose category/entry review | FairEntryPayload item_id; FairMarketView real day/entries, V12 canonical lot units, category and bag. |
| fair_return | T garden-booth, closed fair select returned slot | FairReturnPayload day,slot; actual fair instance and stored item, bag room. Response does not echo slot, verify selected instance/entry after GET. |
| fair_order | T garden-booth, submit special order confirm | {}; current fair day and stored needs, server grants actual coin. |
| fair_claim | T garden-booth, milestone 2/4 explicit claim | FairClaimPayload day,threshold; actual instance score and claimed flags. Threshold4 grants Bench build stock, not bag. |

Opening an online market panel must not call EnterTownMarket on canonical
snapshot, which allocates durable stall/fair state. Server's first valid
market command initializes actual state; present empty/default **read**
view with no allocated stock before that (a pure quote API may improve
exact preview). Likewise do not call RefreshResidentOrders from client;
show only current server offers, then refresh via server-authorized read
and actual greet/trade as applicable. If no durable offer after meeting,
wait for server refresh/catchup; do not locally construct a new offer ID.

### Garden, residents, journal and collection (8)

Source river_garden_board.go, river_town_play.go,
river_affinity.go, river_resident_orders_ui.go, river_collection_ui.go.
Journal buttons render in farm or town as permitted by the server's
LocationJournal classification. In indoor mode they remain disabled.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| garden_donate | T E community garden board, choose material/count/review | GardenDonatePayload material (wood/stone/wheat/coins),quantity; GardenView funded/remaining and bag/wallet. No material conversion in client. |
| garden_claim | T E board, Nhận hạt | GardenClaimPayload {}; completed phase/next claim and room. |
| garden_inauguration | T actual ceremony board approach, explicit E acknowledge | GardenInaugurationPayload {}; pending flag + current server pose, no auto-claim from Draw. |
| resident_greet | T E exact current NPC | ResidentGreetPayload resident_id; authored NPC IDs and current authoritative town pose/time. Server evaluates actual greeting reach. affected=0 is valid repeat greeting, not a first meeting. |
| resident_gift | T E NPC/dialogue affinity, select item confirm | ResidentGiftPayload resident_id,item_id; ResidentAffinity/BagQty/static eligible gift; one unit, including V12 raw yield items. |
| resident_story | J Affinity journal, unlocked story confirm | ResidentStoryPayload resident_id,milestone index; current score/seen/unlocked read, no local mark. |
| resident_pin | J resident board/journal, toggle selected offer | ResidentPinPayload offer_id,pinned explicit boolean; current offer ID and current pinned state. No refresh mutation locally. |
| collection_claim | J collection book, selected earned milestone confirm | CollectionClaimPayload milestone_id from CollectionGroups(false), earned/unclaimed. Nature disabled online, no unsupported category or invented milestones. |

Current greeting/affinity state can depend on server-owned NPC schedule and
time; preview UI must not move NPCs or advance time independently. If
offer IDs/eligibility cannot be made available from server-owned reads,
see quote/offer refresh gap below. No generic story/quest progression RPC.

### Forge, kitchen and furniture (7)

Source river_forge.go / feel, river_kitchen.go, river_interior.go.
Forge and inn are real existing town exterior services. Interior is only
the farmhouse with upcoming authoritative private-room transport.

| Command | Status / screen+input | Typed intent and read-only source |
|---|---|---|
| forge_upgrade | T E real forge, axe/hoe card review | ForgeUpgradePayload tool (axe/hoe), ToolUpgrades and canonical offer, wallet/wood/ore. No watering upgrade here. |
| kitchen_start | T E actual inn kitchen, recipe + ingredient slots + batch review | KitchenStartPayload recipe_id,choices (exact item IDs per slot; repeated inputs aggregate),batches. CookingCandidates/ingredient availability/unlock and queue view from server. No output until collect. |
| kitchen_collect | T inn queue, exact ready job | KitchenCollectPayload job_id from KitchenJobs, read clock/room. No recipe ID override or arbitrary product. |
| furniture_buy | I E actual farmhouse door→indoor, B/P catalog review | FurnitureBuyPayload decor; authored room catalog/stock/wallet; exact online indoor lease generation. |
| furniture_place | I indoor B ghost / Space commit | FurniturePlacePayload decor,x,y (native room snap/pivot); actual stock and static room/foot/route preview; stable ID only server. |
| furniture_move | I indoor B/M pick exact installed object→new position | FurnitureMovePayload target {placement_id,decor,x,y},to {x,y}; capture exact stored ref, not mutable index. |
| furniture_reclaim | I indoor B/R exact installed ref/confirm | FurnitureReclaimPayload target,confirm=true; original ref restored to actual stock only after GET. |

Indoor #85 base LocationInterior raw new mutations remain fail-closed; only
after native private-room WS/enter/leave, generation and CAS reconciliation
are integrated and tested can the above menu be enabled. Interior movement
is server frames, no offline MoveInterior; server-only doorway/checkpoint
verified, no persisted client visit. Native furniture route checks frozen
feet; no optimistic geometry change before authoritative snapshot.

## Missing contract / integration gates (not implemented by this plan)

1. **Online read-only preview context.** Many old native Quote/Preview
   functions demand a temporary TownVisit or InteriorVisit and a current
   player position; the authoritative snapshot is deliberately persisted
   outdoors. Need pure projection using latest verified WS pose plus
   durable read; in complicated cases add owner/mode-bound read-only
   quote endpoint (exact revision/target/venue, no ticket, no writes).
   This is especially important for custom pen conversion/reservation,
   build capacity reduction, market/Fair and kitchen eligibility. Until
   then local static and value-only hints are estimates; controls may
   submit explicit review intents supported by server, no fabricated
   positive quote. Reuse existing pure world geometry to mark blocked
   placements only when supplied exact authoritative pose and copied
   immutable geometry. Server remains final gate.
2. **Resident offer availability.** Native board opening mutates
   RefreshResidentOrders; server trade explicitly refreshes, realtime
   advancement also refreshes. A fresh greeting may not immediately
   return new durable offers; client can use real GET/catchup and display
   pending offers without fabricating IDs. If user expects instant board
   after greeting, implement server refresh under owned revision or
   expose immutable projected offers via an authenticated read endpoint;
   decide after reproducing exact first-greet flow. Never call client
   refresh or send guessed offer_id. Fresh market/fair nil state similarly
   needs safe default view, not local EnterTownMarket.
3. **Missing current offline buttons.** Warehouse upgrade and legacy
   Gỗ stock transfer/storage APIs are not represented in 73 types;
   offline quick-slot assignment, selection and UI preference are not
   authoritative economic commands either. Treat quick slots as
   temporary presentation only or add separate persistence design.
   Do not simulate warehouse upgrade, raw goods transfer, house sleep/
   time-skip, NPC construction/animal-delivery purchase redesign, new
   animal breeds, generic Interact, raw save/load or arbitrary object
   edit. Distinct future contract required where user approves.
4. **Mode transport.** Before any T action, finish native town join/
   leave/WS glue, current authoritative self pose, exact channel/lease,
   account-mode handoff, and render state adapter. Upcoming indoor
   entry requires real outdoor door position and current farm generation;
   freeze/reconcile exact indoor generation across commands and GET,
   exit through actual native door, no raw player position or persisted
   interior Visit. Current #85 mode capture explicitly rejects interior.
   If a newer indoor generation is a 63-bit JSON integer, preserve exact
   uint64 decoding through Go/WASM/HTTP header; never round-trip through
   a JavaScript Number. Fishing controller has distinct arm/cast/reel/
   result and lease checks, not a raw farming command; compose pending
   guards across town/indoor/farm handoffs. Do not enable offline fishing
   state mutation or private seed projection on the client.
5. **Partial transport feature availability.** Bind explicit advertised
   backend/runtime capabilities or use exact integrated build contract.
   Unsupported route/feature should show disabled affordance, not a
   fallback that mutates State. Conditional GET not required for this
   implementation; default full validated GET remains functional.
   Current schema V12 and actor movement are server authority; changes
   to UI must not change server limiter, cadence, prices, saves or tests.

## Practical implementation order (each a separate reviewable lane)

- **A. Foundation / 8 Pink routes:** extract online intent emitter and
  read view façade; shared stable ref builders, mode/epoch and snapshot
  revision binding, modal keyboard/mouse focus. Extend generic receipt UI
  beyond existing switch success copy; test exact typed payload with
  server response and fresh snapshot. No offline handler invocation.
  Add refill as the first small missing command to validate adapter
  against real well/shore reach; keep cadence water_pattern internal.
- **B. Farm build/forestry/hive:** remaining 4 generic build commands,
  typed tree placement/move/return and hive buy/place/move/return.
  Use existing ghost and catalog render components, local drafts only.
  Implement confirm-reduced-capacity and explicit reclaim semantics
  before enabling. TreeBuy is town lane, not available until D.
- **C. Farm productive services:** warehouse transfers, F2 processing/
  fodder and local order, legacy batch/stall wood, silo, greenhouse,
  timed station, watering upgrade, pen feed/collect/buy/upgrade/convert/
  retire, hive collect/upgrade. Domain/read-only plan parity in every
  quantity picker. This makes existing farm loop economically useful
  without introducing town/indoor rendering dependency.
- **D. Town mode + commerce:** join/leave/WS glue first; Liên/Hải trade,
  tree buy, resident delivery, stall/fair, forge, kitchen and garden/
  greet/gift once actual pose/venue integration exists. Journal story,
  pin/collection can ship in farm mode after core view available, then
  same code in town. Verify exact actor/service hours and no wrong mode.
- **E. Indoor then fishing:** only against integrated reviewed server
  runtime and live native client handoff. Furniture 4 raw intents route
  through regular validated command outcome with exact indoor generation;
  movement and portal transitions separately authoritative. Fishing
  uses its own terminal result validation and pending gate. No premature
  UI exposure.

## Acceptance matrix

1. Static command coverage: matrix rows exactly equal the 73 registry
   types; no unsupported/generic command, no direct timed-tool POST in
   cadence mode, water_pattern only effective. Automated UI route table
   maps each direct action to the typed constructor and server location.
   Every feature has a gated disabled state before required runtime.
2. Fake transport Ebitengine tests: actual keyboard/mouse input and
   focus traversal, modal opens/cancels/hovers/Drawing no request and no
   snapshot mutation; confirm emits a single exact DTO and UUID/revision,
   stale focus/selection/geometry generation invalidates; no duplicate
   purchase on keyhold/Enter; bad/duplicate/unrelated receipt rejected
   without local mutation; exact retry keeps original intent. Test 1280×720
   existing shell plus 960×600 readability/input scale, gamepad where
   offline controls already support it. No F5 save calls, local profile
   writes or accelerated game clock. Use source-only synthetic fixtures.
3. Real isolated backend for each phase: owner-bound fresh V12 test
   farm, exact server revision/pose/native approach, reach and mode
   rejection, wrong ID/index/ref, insufficient qty/bag capacity, busy
   station, stale revision, lost response + byte-identical replay,
   cancellation/disconnect/relogin and validated GET floor. Verify
   coin/item/stock/geometry/animal/job counters and one receipt; UI success
   only for validated authoritative result and installed snapshot.
4. Building/pen: Standard/Custom, reduced capacity confirm false/true,
   loaded warehouse/hive, running station move preserves escrow, exact
   legacy ref/first assigned ID, route cannot cross fence/portal,
   retirement only eligible no-goods animal. Plant/tree ages unchanged
   on move. Test both keyboard and mouse ghost target, no edit of
   unrelated object on same-cell replacement.
5. Commerce/jobs: partial stall claim/pen collect, full bag denies
   kitchen collect and greenhouse, repeated kitchen ingredients aggregate,
   fair threshold4 Bench stock, old lot versus V12 current quantities,
   next feed forecast and actual settled server time at 06:00,
   expired/unavailable offer handling, disabled nature. Tests compare
   actual native semantics and snapshot, not instant client preview.
6. Cross-mode: two accounts cannot see private farm/indoor data; town
   peers isolated by actual channel, exact movement+lease, offline
   replay does not reopen old mode, wrong-session/new action denied,
   pending cadence or fishing blocks handoff. Logout/reconnect does
   not corrupt any personal save. Actual screen capture/video only from
   reviewed runtime and label synthetic QA vs gameplay. Do not claim
   a full playable game based on passing pure clientreceipt tests.

This plan is source-only and intentionally leaves all existing gameplay,
server, client, assets and saves unchanged. Obtain root approval before
implementing any lane; open separate server spec for missing commands.
