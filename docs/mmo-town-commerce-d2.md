# Native town commerce D2

Uses the same generation-bound Town transport, immutable UUID, owner receipt
and post-receipt owned GET as D1. No offline Begin or Commit is called by
the presentation. The stop request is not a wire ACK; a newer idle self
frame is required and the server rechecks actual reach.

- Liên: Tab / Cây gỗ opens the authored tree catalog with separate species
  stock, exact quantity and V12 scaled price. TreeBuy commits only after a
  default-cancel immutable review; no local bag/stock/wallet mutation.
- Sơn: E at actual kiln-yard approach opens axe/hoe upgrades; uses the
  authored state-aware offer and checks exact coin, wood and ore. Confirm
  rechecks owner, revision, venue, channel, stream, lease and complete quote.
  Server commands carry only tool ID. Maxed tools cannot be bought twice.
- Both: focus loss clears review; stale view or venue closes the modal;
  pending/recovery blocks every new command. D1+root account gate rejects
  fresh headerless commands.

## Remaining authoritative town commands

| Existing type | Native next lane |
| --- | --- |
| ResidentDelivery | Hải/Hoa order board; exact offered ID, inputs, reward, availability |
| KitchenStart, KitchenCollect | Hoa; recipe and allowed choices, batches, stable job ID |
| MarketDeposit/Withdraw/Reprice/Open/Close/Collect | stall panel, escrow, exact slot/quantity/percent |
| FairEntry/Return/Order/Claim | fair panel, event day/slot/threshold and eligible calendar |
| GardenDonate/Claim/Inauguration | community garden |
| ResidentGreet/Gift, ResidentStory/Pin | resident journal/narrative |
| CollectionObserve/Claim | journal lane, capability and venue constraints |

PenBuy, PenUpgrade, BuildAcquire, HiveBuy, WateringUpgrade, LocalOrder
are deliberately **farm scope** in this MMO domain, despite earlier proposed
town commerce design. FurnitureBuy is interior scope. Do not route any
through a Town UI or suggest a fake NPC service. Changing their authority
requires separate server/domain design and approval; these are handled by
their correct existing native farm/interior lane instead. No new gameplay
price or hours invented; the offline game is unchanged.

## D3 incremental food/order UI
Hải's sale panel now has Đơn hàng (Tab). Hoa's inn panel has recipe,
queue and restaurant-order tabs. Lists use actual owned offer and job IDs,
not fabricated rows; only restaurant offers are deliverable at the inn.
Exact authored ingredient slots can be cycled by 1/2/3 or click; batches
respect the native bag aggregate (including repeated ingredients), recipe
cap, and two-job queue. Completed job collection verifies readiness and
output room, no early grants. Full kitchen review uses the actual queue
preview on a copied ledger, cancels immediately, and never holds a ticket.
Draw uses only the read-only candidate plan. Default cancel and all D2
generation/revision/focus checks apply. Recipes stay locked until the
actual server-owned resident first meeting and other native milestones.
Server still re-evaluates all conditions at current time/revision.

D3 covers ResidentDelivery, KitchenStart and KitchenCollect. Remaining
Town features are Market/Fair, community garden, resident social and
journal, which use their separate lanes. No market/stall UI added here.
