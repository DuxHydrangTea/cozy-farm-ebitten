package domain

import (
	"math"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// InventoryResult reports only verified actual mutations. M1 results leave it
// nil; their wire responses and stored receipt bytes therefore do not change.
type InventoryResult struct {
	Bag              []InventoryItemDelta `json:"bag,omitempty"`
	ShippingDelta    int                  `json:"shipping_delta,omitempty"`
	WarehouseDelta   int                  `json:"warehouse_delta,omitempty"`
	WarehouseID      uint64               `json:"warehouse_id,omitempty"`
	CoinDelta        int                  `json:"coin_delta,omitempty"`
	WoodDelta        int                  `json:"wood_delta,omitempty"`
	LegacyGoodsDelta int                  `json:"legacy_goods_delta,omitempty"`
	DueMinute        int                  `json:"due_minute,omitempty"`
}
type InventoryItemDelta struct {
	ItemID int `json:"item_id"`
	Delta  int `json:"delta"`
}

func farmInventoryContext(s *r.State) bool {
	return s != nil && !s.InTown() && !s.InInterior() && s.Economy != nil && s.Economy.Bag != nil && s.UnitEconomyActive()
}
func inventoryItem(p protocol.ItemQuantityPayload) (r.FarmItem, bool) {
	i := r.FarmItem(p.ItemID)
	return i, i.Valid() && p.Quantity > 0 && p.Quantity <= math.MaxInt32
}
func itemTransferResult(item r.FarmItem, n, bagDelta int, extra InventoryResult) Result {
	id := int(item)
	extra.Bag = []InventoryItemDelta{{ItemID: id, Delta: bagDelta}}
	return Result{Affected: 1, ItemID: &id, Quantity: n, Inventory: &extra}
}

func applyShip(s *r.State, p protocol.ItemQuantityPayload) (Result, error) {
	i, ok := inventoryItem(p)
	if !farmInventoryContext(s) || !ok || s.ItemPrice(i) <= 0 || p.Quantity > s.MaxShip(i) {
		return Result{}, ErrInvalidAction
	}
	bag, queued, coins := s.BagQty(i), s.ShipQty(i), s.Coins
	if !s.Ship(i, p.Quantity) || s.BagQty(i) != bag-p.Quantity || s.ShipQty(i) != queued+p.Quantity || s.Coins != coins {
		return Result{}, ErrInvalidAction
	}
	// Pending shipment has no immediate coin delta. The existing trusted
	// realtime dawn settlement pays it at the authoritative unit price.
	return itemTransferResult(i, p.Quantity, s.BagQty(i)-bag, InventoryResult{ShippingDelta: s.ShipQty(i) - queued}), nil
}

func applyWithdrawShip(s *r.State, p protocol.ItemQuantityPayload) (Result, error) {
	i, ok := inventoryItem(p)
	if !farmInventoryContext(s) || !ok || s.ItemPrice(i) <= 0 || p.Quantity > s.ShipQty(i) {
		return Result{}, ErrInvalidAction
	}
	if p.Quantity > s.MaxWithdrawShip(i) {
		return Result{}, ErrBagFull
	}
	bag, queued, coins := s.BagQty(i), s.ShipQty(i), s.Coins
	if !s.WithdrawShip(i, p.Quantity) || s.BagQty(i) != bag+p.Quantity || s.ShipQty(i) != queued-p.Quantity || s.Coins != coins {
		return Result{}, ErrInvalidAction
	}
	return itemTransferResult(i, p.Quantity, s.BagQty(i)-bag, InventoryResult{ShippingDelta: s.ShipQty(i) - queued}), nil
}

func applyWarehouseDeposit(s *r.State, p protocol.WarehouseTransferPayload) (Result, error) {
	return applyWarehouseTransfer(s, p, r.WarehouseDeposit)
}
func applyWarehouseWithdraw(s *r.State, p protocol.WarehouseTransferPayload) (Result, error) {
	return applyWarehouseTransfer(s, p, r.WarehouseWithdraw)
}

func applyWarehouseTransfer(s *r.State, p protocol.WarehouseTransferPayload, a r.WarehouseAction) (Result, error) {
	i, ok := inventoryItem(protocol.ItemQuantityPayload{ItemID: p.ItemID, Quantity: p.Quantity})
	if !farmInventoryContext(s) || !ok {
		return Result{}, ErrInvalidAction
	}
	foot := r.At(p.Row, p.Col)
	idx, ok := inventoryExactObject(s, foot, r.Shed)
	if !ok || s.Objects[idx].WarehouseID != p.WarehouseID || !s.WarehouseView(idx).Near {
		return Result{}, ErrInvalidAction
	}
	// The state quote independently revalidates the route, current identity,
	// shared pool and exact amount, including V12 per-item stack capacities.
	q := s.QuoteWarehouseAction(idx, a, i, p.Quantity)
	if !q.Enabled {
		if a == r.WarehouseWithdraw && q.Reason == r.WarehouseBag {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	bag, stored, coins, wood := s.BagQty(i), s.WarehouseQty(i), s.Coins, s.Wood
	ticket, err := s.BeginWarehouseAction(idx, a, i, p.Quantity)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	committed, err := s.CommitWarehouseAction(ticket)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	bagDelta, storedDelta := s.BagQty(i)-bag, s.WarehouseQty(i)-stored
	wantBag := p.Quantity
	if a == r.WarehouseDeposit {
		wantBag = -wantBag
	}
	id := s.Objects[idx].WarehouseID
	if committed.Quantity != p.Quantity || bagDelta != wantBag || storedDelta != -wantBag ||
		id == 0 || p.WarehouseID != 0 && id != p.WarehouseID || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	return itemTransferResult(i, p.Quantity, bagDelta, InventoryResult{WarehouseDelta: storedDelta, WarehouseID: id}), nil
}

// Exact foot and kind are required; Index alone returns any covered tile.
// The database revision and the current owned snapshot protect replacement/
// relocation across requests without exposing mutable object slice indices.
func inventoryExactObject(s *r.State, foot r.Cell, kind r.Kind) (int, bool) {
	if !foot.Valid() {
		return -1, false
	}
	i := s.Index(foot)
	if i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != kind || s.Objects[i].Foot != foot {
		return -1, false
	}
	return i, true
}
func inventoryDoorNear(s *r.State, i int) bool {
	return s.CommerceServiceDoorNear(i)
}

func applyFarmProcess(s *r.State, p protocol.FarmProcessPayload) (Result, error) {
	if !farmInventoryContext(s) || p.RecipeID < 0 || p.RecipeID >= r.FarmRecipeCount || p.Batches < 1 || p.Batches > r.MaxFarmBatchSize {
		return Result{}, ErrInvalidAction
	}
	plan := s.PlanFarmBatch(p.RecipeID, p.Batches)
	if plan.Status == r.FarmBatchNoSpace {
		return Result{}, ErrBagFull
	}
	if plan.Status != r.FarmBatchReady || plan.Need <= 0 || plan.Give <= 0 || plan.Input == plan.Output {
		return Result{}, ErrInvalidAction
	}
	input, output, coins := s.BagQty(plan.Input), s.BagQty(plan.Output), s.Coins
	if !s.ProcessFarmBatch(p.RecipeID, p.Batches) || s.Coins != coins {
		return Result{}, ErrInvalidAction
	}
	inDelta, outDelta := s.BagQty(plan.Input)-input, s.BagQty(plan.Output)-output
	if inDelta != -plan.Need || outDelta != plan.Give {
		return Result{}, ErrInvalidAction
	}
	id := int(plan.Output)
	return Result{Affected: p.Batches, ItemID: &id, Quantity: outDelta, Inventory: &InventoryResult{Bag: []InventoryItemDelta{{ItemID: int(plan.Input), Delta: inDelta}, {ItemID: id, Delta: outDelta}}}}, nil
}

func applyCutFodder(s *r.State, _ protocol.CutFodderPayload) (Result, error) {
	if !farmInventoryContext(s) {
		return Result{}, ErrInvalidAction
	}
	status := s.CutFodderStatus()
	if status == r.FodderNeedsBagRoom {
		return Result{}, ErrBagFull
	}
	if status != r.FodderReady {
		return Result{}, ErrInvalidAction
	}
	bag, coins, day := s.BagQty(r.RationItem), s.Coins, s.Economy.LastForageDay
	if !s.CutFodder() || s.BagQty(r.RationItem)-bag != r.DailyFodder || s.Coins != coins || s.Economy.LastForageDay == day {
		return Result{}, ErrInvalidAction
	}
	return itemTransferResult(r.RationItem, r.DailyFodder, s.BagQty(r.RationItem)-bag, InventoryResult{}), nil
}

func applyStallMaterialSell(s *r.State, p protocol.StallMaterialSalePayload) (Result, error) {
	if !farmInventoryContext(s) || p.Quantity <= 0 || p.Quantity > math.MaxInt32 {
		return Result{}, ErrInvalidAction
	}
	idx, ok := inventoryExactObject(s, r.At(p.Row, p.Col), r.Stall)
	if !ok || !inventoryDoorNear(s, idx) {
		return Result{}, ErrInvalidAction
	}
	plan := s.PlanStallMaterialSale(idx, p.Quantity)
	if !plan.Ready {
		return Result{}, ErrInvalidAction
	}
	wood, coins := s.Wood, s.Coins
	if !s.SellStallMaterials(idx, p.Quantity) || s.Wood != wood-p.Quantity || s.Coins-coins != plan.Value {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Quantity: p.Quantity, Inventory: &InventoryResult{WoodDelta: s.Wood - wood, CoinDelta: s.Coins - coins}}, nil
}

func legacyStation(s *r.State, p protocol.LegacyBatchPayload) (int, bool) {
	if !farmInventoryContext(s) {
		return -1, false
	}
	k := r.Kind(p.Kind)
	if k != r.Glass && k != r.Mill && k != r.Windmill {
		return -1, false
	}
	idx, ok := inventoryExactObject(s, r.At(p.Row, p.Col), k)
	return idx, ok && inventoryDoorNear(s, idx)
}
func applyLegacyBatchStart(s *r.State, p protocol.LegacyBatchPayload) (Result, error) {
	idx, ok := legacyStation(s, p)
	if !ok || s.Minutes > math.MaxInt32-361 {
		return Result{}, ErrInvalidAction
	}
	plan := s.PlanLegacyBatch(idx)
	if !plan.CanStart {
		return Result{}, ErrInvalidAction
	}
	wood, coins, stored := s.Wood, s.Coins, s.Objects[idx].Stored
	if !s.StartLegacyBatch(idx) || s.Wood != wood-plan.Cost || s.Coins != coins || s.Objects[idx].Stored != stored ||
		s.Objects[idx].Work <= 0 || s.Objects[idx].RealtimeWorkDueMinute <= s.Minutes {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Inventory: &InventoryResult{WoodDelta: s.Wood - wood, DueMinute: s.Objects[idx].RealtimeWorkDueMinute}}, nil
}
func applyLegacyBatchSell(s *r.State, p protocol.LegacyBatchPayload) (Result, error) {
	idx, ok := legacyStation(s, p)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	plan := s.PlanLegacyBatch(idx)
	if !plan.CanSell || plan.Stored <= 0 || plan.Value <= 0 {
		return Result{}, ErrInvalidAction
	}
	wood, coins, stored := s.Wood, s.Coins, s.Objects[idx].Stored
	if s.SellLegacyBatch(idx) != plan.Value || s.Wood != wood || s.Coins-coins != plan.Value || s.Objects[idx].Stored != 0 {
		return Result{}, ErrInvalidAction
	}
	// Legacy batch products are station stock, never a bag item.
	return Result{Affected: 1, Quantity: stored, Inventory: &InventoryResult{CoinDelta: s.Coins - coins, LegacyGoodsDelta: -stored}}, nil
}
