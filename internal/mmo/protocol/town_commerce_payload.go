package protocol

import "math"

const (
	CommandTownTrade        CommandType = "town_trade"
	CommandLocalOrder       CommandType = "local_order"
	CommandResidentDelivery CommandType = "resident_delivery"
	CommandMarketDeposit    CommandType = "market_deposit"
	CommandMarketWithdraw   CommandType = "market_withdraw"
	CommandMarketReprice    CommandType = "market_reprice"
	CommandMarketOpen       CommandType = "market_open"
	CommandMarketClose      CommandType = "market_close"
	CommandMarketCollect    CommandType = "market_collect"
	CommandFairEntry        CommandType = "fair_entry"
	CommandFairReturn       CommandType = "fair_return"
	CommandFairOrder        CommandType = "fair_order"
	CommandFairClaim        CommandType = "fair_claim"
)

type TownTradePayload struct {
	Mode     string `json:"mode" required:"true"`
	ItemID   int    `json:"item_id" required:"true"`
	Quantity int    `json:"quantity" required:"true"`
}

func (p TownTradePayload) validate() error {
	if p.Mode != "buy" && p.Mode != "sell" {
		return ErrorFor(CodeInvalidAction)
	}
	return (ItemQuantityPayload{ItemID: p.ItemID, Quantity: p.Quantity}).validate()
}

type LocalOrderPayload struct {
	Sequence int `json:"sequence" required:"true"`
}

func (p LocalOrderPayload) validate() error {
	if p.Sequence < 0 || p.Sequence >= math.MaxInt32 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

type ResidentDeliveryPayload struct {
	OfferID string `json:"offer_id" required:"true"`
}

func (p ResidentDeliveryPayload) validate() error {
	if !validOpaqueID(p.OfferID, 128) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func validStallSlot(slot int) bool { return slot >= 0 && slot < 4 }
func validStallPercent(p int) bool { return p == 90 || p == 100 || p == 110 }

type MarketDepositPayload struct {
	Slot     int `json:"slot" required:"true"`
	ItemID   int `json:"item_id" required:"true"`
	Quantity int `json:"quantity" required:"true"`
	Percent  int `json:"percent" required:"true"`
}

func (p MarketDepositPayload) validate() error {
	if !validStallSlot(p.Slot) || !validStallPercent(p.Percent) {
		return ErrorFor(CodeInvalidAction)
	}
	return (ItemQuantityPayload{ItemID: p.ItemID, Quantity: p.Quantity}).validate()
}

type MarketWithdrawPayload struct {
	Slot     int `json:"slot" required:"true"`
	Quantity int `json:"quantity" required:"true"`
}

func (p MarketWithdrawPayload) validate() error {
	if !validStallSlot(p.Slot) || !validInventoryQuantity(p.Quantity) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

type MarketRepricePayload struct {
	Slot    int `json:"slot" required:"true"`
	Percent int `json:"percent" required:"true"`
}

func (p MarketRepricePayload) validate() error {
	if !validStallSlot(p.Slot) || !validStallPercent(p.Percent) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

type MarketNoArgsPayload struct{}
type FairEntryPayload struct {
	ItemID int `json:"item_id" required:"true"`
}

func (p FairEntryPayload) validate() error {
	if !validFarmItemID(p.ItemID) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func validFairDay(d int) bool { return d > 0 && d <= math.MaxInt32/1440 && d%7 == 0 }

type FairReturnPayload struct {
	Day  int `json:"day" required:"true"`
	Slot int `json:"slot" required:"true"`
}

func (p FairReturnPayload) validate() error {
	if !validFairDay(p.Day) || p.Slot < 0 || p.Slot >= 3 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

type FairClaimPayload struct {
	Day       int `json:"day" required:"true"`
	Threshold int `json:"threshold" required:"true"`
}

func (p FairClaimPayload) validate() error {
	if !validFairDay(p.Day) || p.Threshold != 2 && p.Threshold != 4 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
