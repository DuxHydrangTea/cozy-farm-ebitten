// Package clientreceipt validates committed command result projections without
// consulting mutable gameplay state. A valid receipt is not a replacement for
// fetching the associated authoritative revision and snapshot.
package clientreceipt

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

var ErrInvalid = errors.New("invalid or unsupported command receipt")

// Validate checks the actual receipt's canonical typed projection and its
// correlation with the submitted command. Unsupported types fail closed.
func Validate(kind protocol.CommandType, payload, raw json.RawMessage) (domain.Result, error) {
	p, err := protocol.DecodeCommandPayload(protocol.CommandRequest{Type: kind, Payload: payload})
	if err != nil {
		return domain.Result{}, ErrInvalid
	}
	var got domain.Result
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 64<<10, &got) != nil {
		return domain.Result{}, ErrInvalid
	}
	// Server emits precisely the declared result shape via json.Marshal. This
	// comparison is order-independent, but rejects missing required-zero fields,
	// extraneous zero-valued optional fields, null pointers and empty arrays.
	canonical, err := json.Marshal(got)
	if err != nil || !sameObject(raw, canonical) {
		return domain.Result{}, ErrInvalid
	}
	if got.Affected < 0 || got.Affected > math.MaxInt32 || got.Quantity < 0 || got.Quantity > math.MaxInt32 ||
		got.ItemID != nil && !r.FarmItem(*got.ItemID).Valid() {
		return domain.Result{}, ErrInvalid
	}
	var ok bool
	switch kind {
	case protocol.CommandSow, protocol.CommandWater, protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandClear, protocol.CommandRefill, protocol.CommandWaterPattern, protocol.CommandStrikeSurface:
		ok = field(kind, p, got)
	case protocol.CommandShip, protocol.CommandWithdrawShip, protocol.CommandWarehouseDeposit, protocol.CommandWarehouseWithdraw, protocol.CommandFarmProcess, protocol.CommandCutFodder, protocol.CommandStallMaterialSell, protocol.CommandLegacyBatchStart, protocol.CommandLegacyBatchSell:
		ok = inventory(kind, p, got)
	case protocol.CommandBuildAcquire, protocol.CommandBuildPlace, protocol.CommandBuildMove, protocol.CommandBuildReclaim, protocol.CommandTreeBuy, protocol.CommandTreePlace, protocol.CommandTreeMove, protocol.CommandTreeReturn:
		ok = building(kind, p, got)
	case protocol.CommandPenBuy, protocol.CommandPenUpgrade, protocol.CommandPenConvert, protocol.CommandPenRetire, protocol.CommandHiveBuy, protocol.CommandHivePlace, protocol.CommandHiveMove, protocol.CommandHiveReturn:
		ok = penHive(kind, p, got)
	case protocol.CommandSiloDeposit, protocol.CommandSiloWithdraw, protocol.CommandSiloToggleAuto, protocol.CommandGreenhouseSeed, protocol.CommandStationStart, protocol.CommandStationCollect, protocol.CommandWateringUpgrade:
		ok = service(kind, p, got)
	case protocol.CommandPenFeed, protocol.CommandPenFeedNext, protocol.CommandPenCollect, protocol.CommandHiveCollect, protocol.CommandHiveUpgrade:
		ok = livestock(kind, got)
	case protocol.CommandTownTrade, protocol.CommandLocalOrder, protocol.CommandResidentDelivery, protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect, protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim:
		ok = commerce(kind, p, got)
	case protocol.CommandGardenDonate, protocol.CommandGardenClaim, protocol.CommandGardenInauguration, protocol.CommandResidentGreet, protocol.CommandResidentStory, protocol.CommandResidentGift, protocol.CommandResidentPin, protocol.CommandCollectionClaim, protocol.CommandCollectionObserve:
		ok = social(kind, p, got)
	case protocol.CommandForgeUpgrade, protocol.CommandFurnitureBuy, protocol.CommandFurniturePlace, protocol.CommandFurnitureMove, protocol.CommandFurnitureReclaim, protocol.CommandKitchenStart, protocol.CommandKitchenCollect:
		ok = forgeInterior(kind, p, got)
	}
	if !ok {
		return domain.Result{}, ErrInvalid
	}
	return got, nil
}
func sameObject(a, b []byte) bool {
	var x, y any
	d := json.NewDecoder(bytes.NewReader(a))
	d.UseNumber()
	if d.Decode(&x) != nil {
		return false
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(&y) == nil && reflect.DeepEqual(x, y)
}
func basic(v domain.Result) domain.Result {
	return domain.Result{Affected: v.Affected, ItemID: v.ItemID, Quantity: v.Quantity}
}
func exact(v, w domain.Result) bool     { return reflect.DeepEqual(v, w) }
func item(v domain.Result, id int) bool { return v.ItemID != nil && *v.ItemID == id }

// This value carries only the released rule-version flags. It never loads or
// observes the player's state; the methods below project authored constants.
func v12Rules() *r.State { return &r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true} }
func exactProduct(quantity, unit, total int) bool {
	return positive(quantity) && positive(unit) && positive(total) && int64(quantity)*int64(unit) == int64(total)
}
func positive(n int) bool { return n > 0 && n <= math.MaxInt32 }
func field(k protocol.CommandType, p any, v domain.Result) bool {
	if !exact(v, basic(v)) || !positive(v.Affected) {
		return false
	}
	empty := v.ItemID == nil && v.Quantity == 0
	switch k {
	case protocol.CommandSow, protocol.CommandWater:
		return v.Affected == 1 && empty
	case protocol.CommandHarvest:
		return v.Affected == 1 && v.ItemID != nil && *v.ItemID >= int(r.ProduceItem(r.CropWheat)) && *v.ItemID < int(r.RationItem) && v.Quantity == v12Rules().ItemYield(r.FarmItem(*v.ItemID))
	case protocol.CommandHoe:
		return v.Affected <= 2 && empty
	case protocol.CommandClear:
		return v.Affected == 1 && (empty || item(v, int(r.RationItem)) && v.Quantity == 1)
	case protocol.CommandRefill:
		return v.Affected == 1 && v.ItemID == nil && v.Quantity > 0 && v.Quantity <= 100
	case protocol.CommandWaterPattern:
		return empty && v.Affected <= [5]int{0, 3, 9, 15, 25}[p.(protocol.WaterPatternPayload).Charge]
	case protocol.CommandStrikeSurface:
		return v.Affected == 1 && (empty || positive(v.Quantity) && (item(v, int(r.StoneItem)) || item(v, int(r.OreItem))))
	}
	return false
}
func inventory(k protocol.CommandType, p any, v domain.Result) bool {
	b := basic(v)
	b.Inventory = v.Inventory
	if !exact(v, b) || v.Inventory == nil {
		return false
	}
	x := v.Inventory
	transfer := func(id, n, delta int, extra domain.InventoryResult) bool {
		extra.Bag = []domain.InventoryItemDelta{{ItemID: id, Delta: delta}}
		return v.Affected == 1 && item(v, id) && v.Quantity == n && reflect.DeepEqual(*x, extra)
	}
	switch k {
	case protocol.CommandShip, protocol.CommandWithdrawShip:
		q := p.(protocol.ItemQuantityPayload)
		n := q.Quantity
		if k == protocol.CommandWithdrawShip {
			n = -n
		}
		return r.FarmItem(q.ItemID).Price() > 0 && transfer(q.ItemID, q.Quantity, -n, domain.InventoryResult{ShippingDelta: n})
	case protocol.CommandWarehouseDeposit, protocol.CommandWarehouseWithdraw:
		q := p.(protocol.WarehouseTransferPayload)
		n := q.Quantity
		if k == protocol.CommandWarehouseWithdraw {
			n = -n
		}
		return x.WarehouseID != 0 && (q.WarehouseID == 0 || q.WarehouseID == x.WarehouseID) && transfer(q.ItemID, q.Quantity, -n, domain.InventoryResult{WarehouseDelta: n, WarehouseID: x.WarehouseID})
	case protocol.CommandFarmProcess:
		q := p.(protocol.FarmProcessPayload)
		recipe, ok := r.FarmRecipeAt(q.RecipeID)
		if !ok || v.Affected != q.Batches || !positive(v.Quantity) || len(x.Bag) != 2 {
			return false
		}
		first, second := x.Bag[0], x.Bag[1]
		return item(v, int(recipe.Output)) && first.ItemID == int(recipe.Input) && first.Delta == -recipe.InputUnits*q.Batches*v12Rules().ItemYield(recipe.Input) && second.ItemID == int(recipe.Output) && second.Delta == v.Quantity && v.Quantity == recipe.OutputUnits*q.Batches*v12Rules().ItemYield(recipe.Output) && reflect.DeepEqual(*x, domain.InventoryResult{Bag: x.Bag})
	case protocol.CommandCutFodder:
		return transfer(int(r.RationItem), r.DailyFodder, r.DailyFodder, domain.InventoryResult{})
	case protocol.CommandStallMaterialSell:
		q := p.(protocol.StallMaterialSalePayload)
		return v.Affected == 1 && v.ItemID == nil && v.Quantity == q.Quantity && exactProduct(q.Quantity, v12Rules().StallMaterialUnitPrice(), x.CoinDelta) && reflect.DeepEqual(*x, domain.InventoryResult{WoodDelta: -q.Quantity, CoinDelta: x.CoinDelta})
	case protocol.CommandLegacyBatchStart:
		return v.Affected == 1 && v.ItemID == nil && v.Quantity == 0 && x.WoodDelta == -legacyRulePlan().Cost && positive(x.DueMinute) && reflect.DeepEqual(*x, domain.InventoryResult{WoodDelta: x.WoodDelta, DueMinute: x.DueMinute})
	case protocol.CommandLegacyBatchSell:
		return v.Affected == 1 && v.ItemID == nil && positive(v.Quantity) && exactProduct(v.Quantity, legacyRulePlan().Value, x.CoinDelta) && reflect.DeepEqual(*x, domain.InventoryResult{LegacyGoodsDelta: -v.Quantity, CoinDelta: x.CoinDelta})
	}
	return false
}
func livestock(k protocol.CommandType, v domain.Result) bool {
	b := basic(v)
	b.Livestock = v.Livestock
	if !exact(v, b) || v.Livestock == nil || v.Affected != 1 {
		return false
	}
	x := v.Livestock
	if x.StoredLeft < 0 || x.StoredLeft > math.MaxInt32 {
		return false
	}
	switch k {
	case protocol.CommandPenFeed, protocol.CommandPenFeedNext:
		return v.ItemID == nil && positive(v.Quantity) && x.FeedAfter != nil && *x.FeedAfter >= v.Quantity && *x.FeedAfter <= math.MaxInt32 && reflect.DeepEqual(*x, domain.LivestockResult{FeedDelta: v.Quantity, FeedAfter: x.FeedAfter, StoredLeft: x.StoredLeft})
	case protocol.CommandPenCollect, protocol.CommandHiveCollect:
		if !positive(v.Quantity) || len(x.Items) == 0 || len(x.Items) > 2 || !reflect.DeepEqual(*x, domain.LivestockResult{Items: x.Items, StoredLeft: x.StoredLeft}) {
			return false
		}
		total := int64(0)
		seen := map[int]bool{}
		for _, a := range x.Items {
			if seen[a.ItemID] || !positive(a.Quantity) {
				return false
			}
			seen[a.ItemID] = true
			total += int64(a.Quantity)
			if k == protocol.CommandHiveCollect {
				if a.ItemID != int(r.HoneyItem) || len(x.Items) != 1 || x.StoredLeft != 0 {
					return false
				}
			} else if a.ItemID != int(r.EggItem) && a.ItemID != int(r.MilkItem) && a.ItemID != int(r.LegacyItem) {
				return false
			}
		}
		if seen[int(r.EggItem)] && seen[int(r.MilkItem)] {
			return false
		}
		return total == int64(v.Quantity) && (len(x.Items) == 1 && item(v, x.Items[0].ItemID) || len(x.Items) == 2 && v.ItemID == nil)
	case protocol.CommandHiveUpgrade:
		return v.ItemID == nil && v.Quantity == 0 && x.Level != nil && *x.Level >= 2 && *x.Level <= 3 && x.CoinDelta == -v12Rules().HiveUpgradeCost(*x.Level-1) && reflect.DeepEqual(*x, domain.LivestockResult{Level: x.Level, CoinDelta: x.CoinDelta, StoredLeft: x.StoredLeft})
	}
	return false
}

// PlanLegacyBatch exposes the private authored cost and per-unit payout.
// A synthetic one-product station is used solely as a rule projection.
func legacyRulePlan() r.LegacyBatchPlan {
	s := v12Rules()
	s.Objects = []r.Object{{Kind: r.Mill, Stored: 1}}
	return s.PlanLegacyBatch(0)
}
