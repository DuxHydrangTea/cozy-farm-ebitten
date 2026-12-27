package domain

import (
	"errors"
	"maps"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// TownCommerceResult contains actual observed deltas and resolved venue state.
// The same receipt is stored and replayed by farmservice. M1 result JSON is
// unchanged because this optional field is nil for old commands.
type TownCommerceResult struct {
	Venue          string               `json:"venue,omitempty"`
	Bag            []InventoryItemDelta `json:"bag,omitempty"`
	CoinDelta      int                  `json:"coin_delta,omitempty"`
	UnitPrice      int                  `json:"unit_price,omitempty"`
	OrderSequence  *int                 `json:"order_sequence,omitempty"`
	OfferID        string               `json:"offer_id,omitempty"`
	MetResidentID  string               `json:"met_resident_id,omitempty"`
	BuildStock     *CommerceBuildDelta  `json:"build_stock,omitempty"`
	Slot           *CommerceSlot        `json:"slot,omitempty"`
	StallOpen      *bool                `json:"stall_open,omitempty"`
	UnclaimedCoins *int                 `json:"unclaimed_coins,omitempty"`
	Sales          []CommerceSale       `json:"sales,omitempty"`
	FairDay        *int                 `json:"fair_day,omitempty"`
	FairScore      *int                 `json:"fair_score,omitempty"`
}
type CommerceBuildDelta struct {
	Kind  int `json:"kind"`
	Delta int `json:"delta"`
}
type CommerceSlot struct {
	Slot      int `json:"slot"`
	ItemID    int `json:"item_id"`
	Quantity  int `json:"quantity"`
	Sold      int `json:"sold"`
	Percent   int `json:"percent"`
	UnitPrice int `json:"unit_price"`
}
type CommerceSale struct {
	ID        string `json:"id"`
	Minute    int    `json:"minute"`
	Slot      int    `json:"slot"`
	ItemID    int    `json:"item_id"`
	Quantity  int    `json:"quantity"`
	UnitPrice int    `json:"unit_price"`
	Total     int    `json:"total"`
	LegacyLot bool   `json:"legacy_lot,omitempty"`
}
type commerceBefore struct {
	bag                map[r.FarmItem]int
	coins, wood, bench int
}

func beforeCommerce(s *r.State) commerceBefore {
	return commerceBefore{bag: maps.Clone(s.Economy.Bag), coins: s.Coins, wood: s.Wood, bench: s.Stock[r.Bench]}
}
func (b commerceBefore) delta(s *r.State) *TownCommerceResult {
	out := &TownCommerceResult{CoinDelta: s.Coins - b.coins, Venue: s.NearbyVenue()}
	for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
		if d := s.BagQty(i) - b.bag[i]; d != 0 {
			out.Bag = append(out.Bag, InventoryItemDelta{ItemID: int(i), Delta: d})
		}
	}
	if d := s.Stock[r.Bench] - b.bench; d != 0 {
		out.BuildStock = &CommerceBuildDelta{Kind: int(r.Bench), Delta: d}
	}
	return out
}
func commerceError(err error) error {
	if errors.Is(err, r.ErrEconomyCapacity) {
		return ErrBagFull
	}
	return ErrInvalidAction
}

// Exact town pose is owned by the trusted snapshot. NearbyVenue/Service use
// the real authored front-counter approach, swept town collision and 22px
// reach. There is no client zone/position or generic ticket/portal command.
func townCommerceContext(s *r.State) bool {
	return s != nil && s.UnitEconomyActive() && s.InTown() && !s.InInterior() &&
		s.Economy != nil && s.Economy.Bag != nil && !s.NearTravel() && s.NearbyVenue() != ""
}
func resultItem(r0 Result, item r.FarmItem, n int) Result {
	id := int(item)
	r0.ItemID = &id
	r0.Quantity = n
	return r0
}
func applyTownTrade(s *r.State, p protocol.TownTradePayload) (Result, error) {
	i, ok := inventoryItem(protocol.ItemQuantityPayload{ItemID: p.ItemID, Quantity: p.Quantity})
	if !townCommerceContext(s) || !ok {
		return Result{}, ErrInvalidAction
	}
	var mode r.TownTradeMode
	switch p.Mode {
	case "buy":
		mode = r.TownBuy
	case "sell":
		mode = r.TownSell
	default:
		return Result{}, ErrInvalidAction
	}
	if s.NearbyTownService() != mode.Service() || s.TownUnitPrice(mode, i) <= 0 {
		return Result{}, ErrInvalidAction
	}
	q := s.QuoteTownTrade(mode, i, p.Quantity)
	// The offline quote clamps for UI previews. The online command must
	// commit exactly the requested units or reject, never silently clamp.
	if !q.Ready() || q.Quantity != p.Quantity {
		if mode == r.TownBuy && p.Quantity > s.ItemRoom(i) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	b := beforeCommerce(s)
	t := s.BeginTownTrade(mode, i, p.Quantity)
	if t == nil || t.Quote() != q || !s.CommitTownTrade(t) || s.Coins != q.WalletAfter || s.BagQty(i) != q.BagAfter {
		return Result{}, ErrInvalidAction
	}
	// Offline opening the counter introduces its actual stationed resident.
	// Persist that genuine introduction on successful online trade; no
	// meeting/order creation is committed on failed commerce.
	id, first := s.MeetResidentAtCounter()
	if err := s.RefreshResidentOrders(); err != nil {
		return Result{}, ErrInvalidAction
	}
	out := b.delta(s)
	out.UnitPrice = q.Unit
	if first {
		out.MetResidentID = id
	}
	return resultItem(Result{Affected: 1, Commerce: out}, i, p.Quantity), nil
}

func applyLocalOrder(s *r.State, p protocol.LocalOrderPayload) (Result, error) {
	// The F2 farm order is globally available while in the farm; it is not
	// the town resident board and must not consume shipment escrow.
	if !farmInventoryContext(s) || p.Sequence < 0 {
		return Result{}, ErrInvalidAction
	}
	offer := s.LocalOrder()
	if !offer.Available || offer.Sequence != p.Sequence || !s.CanFulfillLocalOrder(p.Sequence) {
		return Result{}, ErrInvalidAction
	}
	b := beforeCommerce(s)
	if !s.FulfillLocalOrder(p.Sequence) || s.Coins-b.coins != offer.Reward ||
		s.Economy.LocalOrders == nil || s.Economy.LocalOrders.Completed != p.Sequence+1 {
		return Result{}, ErrInvalidAction
	}
	for _, line := range offer.Lines {
		if s.BagQty(line.Item) != b.bag[line.Item]-line.Quantity {
			return Result{}, ErrInvalidAction
		}
	}
	out := b.delta(s)
	out.OrderSequence = &p.Sequence
	return Result{Affected: 1, Commerce: out}, nil
}
func applyResidentDelivery(s *r.State, p protocol.ResidentDeliveryPayload) (Result, error) {
	if !townCommerceContext(s) || p.OfferID == "" || (!s.AtResidentOrderBoard() && !s.AtKitchen()) {
		return Result{}, ErrInvalidAction
	}
	t, err := s.BeginResidentDeliveryChecked(p.OfferID)
	if err != nil {
		return Result{}, commerceError(err)
	}
	q := t.Quote()
	if q.OfferID != p.OfferID || !q.Ready {
		return Result{}, ErrInvalidAction
	}
	b := beforeCommerce(s)
	ev, err := s.CommitResidentDelivery(t)
	if err != nil {
		return Result{}, commerceError(err)
	}
	if ev.Transaction.SourceID != p.OfferID || ev.Transaction.CoinDelta != q.Offer.RewardCoins ||
		s.Coins-b.coins != q.Offer.RewardCoins || !eventMatchesCommerce(s, b, ev) {
		return Result{}, ErrInvalidAction
	}
	fulfilled := false
	for _, offer := range s.ResidentOffers() {
		if offer.ID == p.OfferID && offer.Fulfilled {
			fulfilled = true
			break
		}
	}
	if !fulfilled {
		return Result{}, ErrInvalidAction
	}
	out := b.delta(s)
	out.OfferID = p.OfferID
	return Result{Affected: 1, Commerce: out}, nil
}

func eventMatchesCommerce(s *r.State, b commerceBefore, ev r.EconomyEvent) bool {
	tx := ev.Transaction
	if s.Coins-b.coins != tx.CoinDelta || s.Wood-b.wood != tx.WoodDelta {
		return false
	}
	want := map[r.FarmItem]int{}
	for _, line := range tx.Inputs {
		want[line.Item] -= line.Quantity
	}
	for _, line := range tx.Outputs {
		want[line.Item] += line.Quantity
	}
	for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
		if s.BagQty(i)-b.bag[i] != want[i] {
			return false
		}
	}
	bench := 0
	if g := tx.BuildStockGrant; g != nil {
		if g.Kind != r.Bench {
			return false
		}
		bench = g.Quantity
	}
	return s.Stock[r.Bench]-b.bench == bench
}

func applyMarketDeposit(s *r.State, p protocol.MarketDepositPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketDepositGoods, Slot: p.Slot, Item: r.FarmItem(p.ItemID), Quantity: p.Quantity, Percent: p.Percent})
}
func applyMarketWithdraw(s *r.State, p protocol.MarketWithdrawPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketWithdrawGoods, Slot: p.Slot, Quantity: p.Quantity})
}
func applyMarketReprice(s *r.State, p protocol.MarketRepricePayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketRepriceStall, Slot: p.Slot, Percent: p.Percent})
}
func applyMarketOpen(s *r.State, _ protocol.MarketNoArgsPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketOpenStall})
}
func applyMarketClose(s *r.State, _ protocol.MarketNoArgsPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketCloseStall})
}
func applyMarketCollect(s *r.State, _ protocol.MarketNoArgsPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketCollectCoins})
}
func applyFairEntry(s *r.State, p protocol.FairEntryPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketReserveEntry, Item: r.FarmItem(p.ItemID)})
}
func applyFairReturn(s *r.State, p protocol.FairReturnPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketReturnEntry, Day: p.Day, Slot: p.Slot})
}
func applyFairOrder(s *r.State, _ protocol.MarketNoArgsPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketSpecialOrder})
}
func applyFairClaim(s *r.State, p protocol.FairClaimPayload) (Result, error) {
	return applyTownMarket(s, r.MarketRequest{Action: r.MarketClaimReward, Day: p.Day, Threshold: p.Threshold})
}

func applyTownMarket(s *r.State, req r.MarketRequest) (Result, error) {
	mode := req.Mode()
	if !townCommerceContext(s) || mode == 0 || s.NearbyMarket() != mode || !s.EnterTownMarket(mode) {
		return Result{}, ErrInvalidAction
	}
	beforeStall := s.PlayerMarketView()
	var item r.FarmItem
	slotAction := false
	switch req.Action {
	case r.MarketDepositGoods:
		item = req.Item
		slotAction = true
	case r.MarketWithdrawGoods, r.MarketRepriceStall:
		if req.Slot < 0 || req.Slot >= r.StallSlotCount {
			return Result{}, ErrInvalidAction
		}
		x := beforeStall.Slots[req.Slot]
		item = x.Item
		slotAction = true
		if req.Action == r.MarketWithdrawGoods {
			if req.Quantity > x.Quantity {
				return Result{}, ErrInvalidAction
			}
			if s.ItemRoom(item) < req.Quantity {
				return Result{}, ErrBagFull
			}
		} else if x.Percent == req.Percent {
			return Result{}, ErrInvalidAction
		}
	case r.MarketReserveEntry:
		item = req.Item
	case r.MarketReturnEntry:
		x := s.FairMarketView().Instance(req.Day)
		if req.Slot < 0 || req.Slot >= len(x.Entries) {
			return Result{}, ErrInvalidAction
		}
		item = x.Entries[req.Slot].Item
	}
	b := beforeCommerce(s)
	t, err := s.PreviewTownMarket(req)
	if err != nil {
		return Result{}, commerceError(err)
	}
	q := t.Quote()
	if (req.Action == r.MarketDepositGoods || req.Action == r.MarketWithdrawGoods) && q.Quantity != req.Quantity {
		return Result{}, ErrInvalidAction
	}
	ev, sales, err := s.CommitTownMarket(t)
	if err != nil {
		return Result{}, commerceError(err)
	}
	if !eventMatchesCommerce(s, b, ev) {
		return Result{}, ErrInvalidAction
	}
	out := b.delta(s)
	out.UnitPrice = q.UnitPrice
	res := Result{Affected: 1, Commerce: out}
	if mode == r.MarketStallMode {
		next := s.PlayerMarketView()
		if next.Revision == beforeStall.Revision {
			return Result{}, ErrInvalidAction
		}
		out.StallOpen = &next.IsOpen
		out.UnclaimedCoins = &next.UnclaimedCoins
		if slotAction {
			x := next.Slots[req.Slot]
			out.Slot = &CommerceSlot{Slot: req.Slot, ItemID: int(x.Item), Quantity: x.Quantity, Sold: x.Sold, Percent: x.Percent, UnitPrice: x.UnitPrice}
			if req.Action == r.MarketDepositGoods || req.Action == r.MarketWithdrawGoods {
				res = resultItem(res, item, q.Quantity)
			}
		}
		for _, v := range sales {
			out.Sales = append(out.Sales, CommerceSale{ID: v.ID, Minute: v.Minute, Slot: v.Slot, ItemID: int(v.Item), Quantity: v.Quantity, UnitPrice: v.UnitPrice, Total: v.Total(), LegacyLot: v.LegacyLot})
		}
	} else {
		day := r.FairCalendarDay(s.Minutes)
		if req.Action == r.MarketReturnEntry || req.Action == r.MarketClaimReward {
			day = req.Day
		}
		x := s.FairMarketView().Instance(day)
		score := x.Score()
		out.FairDay = &day
		out.FairScore = &score
		if req.Action == r.MarketReserveEntry || req.Action == r.MarketReturnEntry {
			res = resultItem(res, item, q.Quantity)
		}
	}
	return res, nil
}
