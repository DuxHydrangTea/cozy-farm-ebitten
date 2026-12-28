package protocol

import "math"

const (
	CommandShip              CommandType = "ship"
	CommandWithdrawShip      CommandType = "withdraw_ship"
	CommandWarehouseDeposit  CommandType = "warehouse_deposit"
	CommandWarehouseWithdraw CommandType = "warehouse_withdraw"
	CommandFarmProcess       CommandType = "farm_process"
	CommandCutFodder         CommandType = "cut_fodder"
	CommandStallMaterialSell CommandType = "stall_material_sell"
	CommandLegacyBatchStart  CommandType = "legacy_batch_start"
	CommandLegacyBatchSell   CommandType = "legacy_batch_sell"
)

// Stable V12 wire item IDs: seeds 0–27, produce 32–59, other goods 64–82.
// The domain independently checks the live catalog, ownership and capacities.
func validFarmItemID(id int) bool {
	return id >= 0 && id <= 27 || id >= 32 && id <= 59 || id >= 64 && id <= 82
}
func validInventoryQuantity(n int) bool { return n > 0 && n <= math.MaxInt32 }

type ItemQuantityPayload struct {
	ItemID   int `json:"item_id" required:"true"`
	Quantity int `json:"quantity" required:"true"`
}

func (p ItemQuantityPayload) validate() error {
	if !validFarmItemID(p.ItemID) || !validInventoryQuantity(p.Quantity) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

// Legacy unallocated warehouse ID 0 is valid only at the exact existing foot
// in the authoritative state. New transfers must use the durable assigned ID.
type WarehouseTransferPayload struct {
	WarehouseID uint64 `json:"warehouse_id" required:"true"`
	Row         int    `json:"row" required:"true"`
	Col         int    `json:"col" required:"true"`
	ItemID      int    `json:"item_id" required:"true"`
	Quantity    int    `json:"quantity" required:"true"`
}

func (p WarehouseTransferPayload) validate() error {
	if err := (TilePayload{Row: p.Row, Col: p.Col}).validate(); err != nil {
		return err
	}
	return (ItemQuantityPayload{ItemID: p.ItemID, Quantity: p.Quantity}).validate()
}

type FarmProcessPayload struct {
	RecipeID int `json:"recipe_id" required:"true"`
	Batches  int `json:"batches" required:"true"`
}

func (p FarmProcessPayload) validate() error {
	if p.RecipeID < 0 || p.RecipeID >= 3 || p.Batches < 1 || p.Batches > 10 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

type CutFodderPayload struct{}

type StallMaterialSalePayload struct {
	Row      int `json:"row" required:"true"`
	Col      int `json:"col" required:"true"`
	Quantity int `json:"quantity" required:"true"`
}

func (p StallMaterialSalePayload) validate() error {
	if err := (TilePayload{Row: p.Row, Col: p.Col}).validate(); err != nil {
		return err
	}
	if !validInventoryQuantity(p.Quantity) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

// Exact River construction kind (Glass=5, Mill=6, Windmill=7) and foot.
// No index, station metadata, wood cost, due time, output or payout accepted.
type LegacyBatchPayload struct {
	Kind int `json:"kind" required:"true"`
	Row  int `json:"row" required:"true"`
	Col  int `json:"col" required:"true"`
}

func (p LegacyBatchPayload) validate() error {
	if p.Kind < 5 || p.Kind > 7 {
		return ErrorFor(CodeInvalidAction)
	}
	return (TilePayload{Row: p.Row, Col: p.Col}).validate()
}
