//go:build !js

package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Detached display quote. No market instance, ticket or commit is retained
// in native UI; the server alone initializes absent optional market state.
type mmoMarketQuote struct {
	request                               r.MarketRequest
	quote                                 r.TownMarketQuote
	command                               protocol.CommandType
	payload                               any
	slot                                  r.StallSlot
	entry                                 r.FairEntry
	day, score, unclaimed, todayCollected int
}

func marketQuoteNative(s *r.State, req r.MarketRequest) (mmoMarketQuote, error) {
	out := mmoMarketQuote{request: req}
	if s == nil || s.Economy == nil || s.InInterior() || !s.InTown() || s.NearbyMarket() != req.Mode() || req.Mode() == 0 {
		return out, r.ErrMarketUnavailable
	}
	out.day = r.FairCalendarDay(s.Minutes)
	m, f := s.PlayerMarketView(), s.FairMarketView()
	out.unclaimed, out.todayCollected = m.UnclaimedCoins, m.TodayCollected
	if req.Action == r.MarketReturnEntry || req.Action == r.MarketClaimReward {
		out.day = req.Day
	}
	instance := f.Instance(out.day)
	out.score = instance.Score()
	tileSlot := req.Slot >= 0 && req.Slot < r.StallSlotCount
	switch req.Action {
	case r.MarketDepositGoods:
		if !tileSlot || req.Quantity <= 0 {
			return out, r.ErrMarketSlot
		}
		out.slot = m.Slots[req.Slot]
		out.command = protocol.CommandMarketDeposit
		out.payload = protocol.MarketDepositPayload{Slot: req.Slot, ItemID: int(req.Item), Quantity: req.Quantity, Percent: req.Percent}
	case r.MarketWithdrawGoods:
		if !tileSlot || req.Quantity <= 0 {
			return out, r.ErrMarketSlot
		}
		out.slot = m.Slots[req.Slot]
		if req.Quantity > out.slot.Quantity {
			return out, r.ErrMarketSlot
		}
		if s.ItemRoom(out.slot.Item) < req.Quantity {
			return out, r.ErrEconomyCapacity
		}
		out.command = protocol.CommandMarketWithdraw
		out.payload = protocol.MarketWithdrawPayload{Slot: req.Slot, Quantity: req.Quantity}
	case r.MarketRepriceStall:
		if !tileSlot {
			return out, r.ErrMarketSlot
		}
		out.slot = m.Slots[req.Slot]
		if out.slot.Quantity <= 0 || out.slot.Percent == req.Percent {
			return out, r.ErrMarketSlot
		}
		out.command = protocol.CommandMarketReprice
		out.payload = protocol.MarketRepricePayload{Slot: req.Slot, Percent: req.Percent}
	case r.MarketOpenStall:
		out.command = protocol.CommandMarketOpen
		out.payload = protocol.MarketNoArgsPayload{}
	case r.MarketCloseStall:
		out.command = protocol.CommandMarketClose
		out.payload = protocol.MarketNoArgsPayload{}
	case r.MarketCollectCoins:
		out.command = protocol.CommandMarketCollect
		out.payload = protocol.MarketNoArgsPayload{}
	case r.MarketReserveEntry:
		if req.Day != out.day {
			return out, r.ErrMarketUnavailable
		}
		out.command = protocol.CommandFairEntry
		out.payload = protocol.FairEntryPayload{ItemID: int(req.Item)}
	case r.MarketReturnEntry:
		if req.Slot < 0 || req.Slot >= len(instance.Entries) {
			return out, r.ErrMarketSlot
		}
		out.entry = instance.Entries[req.Slot]
		out.command = protocol.CommandFairReturn
		out.payload = protocol.FairReturnPayload{Day: req.Day, Slot: req.Slot}
	case r.MarketSpecialOrder:
		if req.Day != out.day {
			return out, r.ErrMarketUnavailable
		}
		out.command = protocol.CommandFairOrder
		out.payload = protocol.MarketNoArgsPayload{}
	case r.MarketClaimReward:
		out.command = protocol.CommandFairClaim
		out.payload = protocol.FairClaimPayload{Day: req.Day, Threshold: req.Threshold}
	default:
		return out, r.ErrMarketUnavailable
	}

	// When initialized the canonical read-only quote is the source of every
	// price/lot/capacity/event. Discard its transient ticket immediately.
	if req.Mode() == r.MarketStallMode && s.Economy.PlayerStall != nil || req.Mode() == r.MarketFairMode && s.Economy.ProduceFair != nil {
		t, err := s.PreviewTownMarket(req)
		if err != nil {
			return out, err
		}
		out.quote = t.Quote()
		t.Cancel()
		if (req.Action == r.MarketDepositGoods || req.Action == r.MarketWithdrawGoods) && out.quote.Quantity != req.Quantity {
			return out, r.ErrMarketSlot
		}
		return out, nil
	}
	// New accounts have no allocated stall/fair yet. Preview only the
	// actual first legal action using the same authored rules + B0 quote;
	// never create or enter a local market. Server initializes on commit.
	out.quote.Request = req
	tx := r.EconomyTransaction{}
	switch req.Action {
	case r.MarketDepositGoods:
		price, ok := s.StallUnitPrice(req.Item, req.Percent)
		if !ok || req.Quantity > s.StallSlotLimit(req.Item) {
			return out, r.ErrMarketSlot
		}
		out.quote.UnitPrice, out.quote.Quantity = price, req.Quantity
		tx = r.EconomyTransaction{Inputs: []r.ItemAmount{{Item: req.Item, Quantity: req.Quantity}}, EventKind: r.EventEscrow, SourceID: fmt.Sprintf("stall/deposit/%d", req.Slot)}
	case r.MarketOpenStall:
		if s.Minutes%r.Day < r.MarketStart || s.Minutes%r.Day >= r.MarketEnd {
			return out, r.ErrMarketUnavailable
		}
		return out, nil
	case r.MarketReserveEntry:
		if _, ok := r.FairEntryCategory(req.Item); !ok || r.FairPhaseAt(out.day, s.Minutes) != r.FairOpen {
			return out, r.ErrMarketUnavailable
		}
		out.quote.Quantity = s.ItemYield(req.Item)
		tx = r.EconomyTransaction{Inputs: []r.ItemAmount{{Item: req.Item, Quantity: out.quote.Quantity}}, EventKind: r.EventEscrow, SourceID: instance.ID() + "/entry/0"}
	case r.MarketSpecialOrder:
		if r.FairPhaseAt(out.day, s.Minutes) != r.FairOpen {
			return out, r.ErrMarketUnavailable
		}
		// Same authored V12 reward displayed by offline fair UI; the
		// receipt and owned GET, not this preview, authorize any payout.
		tx = r.EconomyTransaction{Inputs: s.FairSpecialOrder(), CoinDelta: s.CoinScale(20), EventKind: r.EventOrderFulfilled, SourceID: instance.ID() + "/special"}
	default:
		return out, r.ErrMarketUnavailable
	}
	t, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return out, err
	}
	out.quote.Economy = t.Quote()
	t.Cancel()
	return out, nil
}
func (q mmoMarketQuote) title() string {
	switch q.request.Action {
	case r.MarketDepositGoods:
		return fmt.Sprintf("Trưng bày %d × %s vào ô %d", q.quote.Quantity, q.request.Item.Name(), q.request.Slot+1)
	case r.MarketWithdrawGoods:
		return fmt.Sprintf("Rút %d × %s từ ô %d", q.quote.Quantity, q.slot.Item.Name(), q.request.Slot+1)
	case r.MarketRepriceStall:
		return fmt.Sprintf("Đổi giá ô %d · %s", q.request.Slot+1, q.slot.Item.Name())
	case r.MarketCollectCoins:
		return fmt.Sprintf("Nhận %d xu · còn giữ %d xu", q.quote.Quantity, q.unclaimed-q.quote.Quantity)
	case r.MarketOpenStall:
		return "Mở quầy (09:00–17:00)"
	case r.MarketCloseStall:
		return "Đóng quầy · giữ nguyên hàng và doanh thu"
	case r.MarketReserveEntry:
		return fmt.Sprintf("Hội ngày %d · trưng bày %d × %s", q.day, q.quote.Quantity, q.request.Item.Name())
	case r.MarketReturnEntry:
		return fmt.Sprintf("Hội ngày %d · nhận lại %d × %s", q.day, q.quote.Quantity, q.entry.Item.Name())
	case r.MarketSpecialOrder:
		return fmt.Sprintf("Hội ngày %d · giao đơn đặc biệt", q.day)
	case r.MarketClaimReward:
		return fmt.Sprintf("Hội ngày %d · nhận mốc %d điểm", q.day, q.request.Threshold)
	}
	return "Thao tác quầy"
}
