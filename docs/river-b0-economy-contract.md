# River B0 — economy contract (P1–P4)

## Stable IDs and ownership

- Crop seed IDs 0–27, produce 32–59, and existing goods 64–69 retain their exact IDs, names, prices, and behavior. Gaps remain invalid. `StoneItem=70`, `OreItem=71` are appended materials for P1.3; they are intentionally not sellable until balance/art review. Future product IDs append after 71, never insert/reuse gaps.
- `FarmItemInfo(id)` gives the Vietnamese display name, existing price, category, sellable flag, crop tags, logical icon key, and ID; `FarmItem.Valid()` is available for external callers. Crop icons resolve by ID plus key, not by an invented sprite crop. New material art remains unassigned until Mai/Dot-On verify the exact Ores/Resource Icons atlas and rectangle. Do not introduce a new item in a player-facing feature until its mapping is verified.
- River's existing bag is the single source of seed/produce/material quantity (`BagSlots=36`, `StackLimit=99`). `State.Coins` remains the coin wallet; `State.Wood` remains the wood ledger, not a duplicate FarmItem. Shipping, shed ledger and job escrow are separate, not eligible bag inputs.

## Transaction API: new features use this contract

```go
request := river.EconomyTransaction{
    Inputs: []river.ItemAmount{{Item: river.OreItem, Quantity: 4}},
    CoinDelta: -120, WoodDelta: -10,
    EventKind: river.EventUpgrade, SourceID: "tool:axe/tier:1",
}
ticket, err := state.PreviewEconomyTransaction(request)
// UI may read ticket.Quote(); no state changes yet.
// On confirm, re-check feature-specific location/tier/offer/job/queue rules.
event, err := state.CommitEconomyTransaction(ticket)
// If err == nil, immediately mark tier/offer/job and consume event in the
// same domain update, before any save. Do not call this from rendering.
```

`Inputs` and `Outputs` are positive quantities; duplicate lines aggregate boundedly, sorted by ID for deterministic results. CoinDelta/WoodDelta are signed integers, with checked nonnegative balances and overflow. Consume inputs before testing output slots, so empty input stacks make room. Same-item exchange requires the actual input. Reject invalid IDs, invalid amounts, insufficient inputs/funds, invalid bag state, and excess output space; none changes money, stock or event sequence. Tickets are state-bound, sealed, single-use and cancelable; copies share intent. Changed bag/coins/wood or another committed transaction require a fresh preview. No ticket survives reload.

Feature-specific eligibility must be validated again before commit (station distance, once-only offer/job/claim, unlocked ingredients, queue capacity, tool level). On success, update the feature's persisted claim/queue state and handle event synchronously before saving; no fallible extra step afterward. Ticket replay is prevented; creation of a *new* ticket is not proof a job/offer is unclaimed. Feature owns that durable idempotency check. `EconomyEvent` returns `Sequence`, absolute `Minute` and normalized transaction including kind and stable `SourceID`; sequence is monotonic across reloads and emitted only on successful commit. Future collection/favor observers consume the returned event in that same update and persist their own state. No replay from UI, loading, or history; B0 does not create a growing event journal. Existing old actions retain their current behavior; follow-up feature integration must explicitly route the applicable commit path through this API before relying on events from it.

`EconomyClock()` returns absolute game minute and 06:00-based `DawnDay` using the existing settlement clock. Existing `FarmRecipeAt()` stays unchanged and `WorkshopRecipeDefinition(index)` exposes stable IDs `grain_ration`, `grain_flour`, `dairy_cheese`, original amounts, instant duration and batch cap. New timed jobs snapshot inputs/outputs and ready minute at start; no recipe recalculation on reload.

## Save compatibility / scope

`FarmEconomy.TransactionSeq` is an optional uint64 JSON field (`transactionSeq`, omitted at zero). Existing v1 saves load with zero without granting starter items or replaying events; existing legacy migration remains unchanged. No serialized pointers, no new files/paths, no new format version needed for this additive backward-read field. Old builds cannot interpret *new* material IDs in a save after P1.3 introduces them, so keep backups before upgrades, and do not downgrade a save with new items. Synthetic old/new roundtrip tests cover sequence, inventory, ledger and stale tickets. No player-visible new items/jobs in B0; no new art, UI, terrain, or assets changed. P1.1/P1.2/P1.3 own their respective integration and playable screenshots.

Reviewed pinned gamedev-agent skills `save-systems/SKILL.md` and Ebitengine `architecture-and-testing.md` (47ad654…): plain persistent IDs, additive migration, existing atomic writer, deterministic domain separated from presentation, isolated test saves.
