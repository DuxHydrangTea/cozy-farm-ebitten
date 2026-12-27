package clientreceipt

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Authored immutable V12 rules are a validation reference only, never a
// local economy mutation or an estimate of frozen offer/lot terms.
func authoredReceiptRules() *r.State {
	return &r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true}
}
func unitYield(id int) int { return authoredReceiptRules().ItemYield(r.FarmItem(id)) }
func negative(n int) bool  { return n < 0 && n >= -math.MaxInt32 }
func oneBag(id, n int) []domain.InventoryItemDelta {
	return []domain.InventoryItemDelta{{ItemID: id, Delta: n}}
}
func emptyItem(v domain.Result) bool { return v.ItemID == nil && v.Quantity == 0 }
func validBag(b []domain.InventoryItemDelta, sign int) bool {
	if len(b) == 0 || len(b) > int(r.FarmItemCount) {
		return false
	}
	prev := -1
	for _, x := range b {
		if x.ItemID <= prev || !r.FarmItem(x.ItemID).Valid() || sign > 0 && !positive(x.Delta) || sign < 0 && !negative(x.Delta) {
			return false
		}
		prev = x.ItemID
	}
	return true
}
func orderedBag(m map[int]int) []domain.InventoryItemDelta {
	b := make([]domain.InventoryItemDelta, 0, len(m))
	for id, n := range m {
		b = append(b, domain.InventoryItemDelta{ItemID: id, Delta: n})
	}
	sort.Slice(b, func(i, j int) bool { return b[i].ItemID < b[j].ItemID })
	return b
}
func validOfferID(id string) bool {
	p := strings.Split(id, "/")
	if len(p) != 3 || p[0] != "resident-order" || len(p[1]) == 0 || len(p[1]) > 96 {
		return false
	}
	for _, c := range p[1] {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	d, e := strconv.ParseInt(p[2], 10, 32)
	return e == nil && d >= -1 && d <= math.MaxInt32/r.Day && strconv.FormatInt(d, 10) == p[2]
}

func validStallItem(id int) bool {
	info, ok := r.FarmItemInfo(r.FarmItem(id))
	return ok && info.Sellable && id != int(r.HoneyItem)
}
func validSale(s domain.CommerceSale) bool {
	return !s.LegacyLot && s.Slot >= 0 && s.Slot < r.StallSlotCount && validStallItem(s.ItemID) && positive(s.Quantity) && s.Quantity <= 2*unitYield(s.ItemID) && positive(s.UnitPrice) && positive(s.Total) && int64(s.Total) == int64(s.Quantity)*int64(s.UnitPrice) && nonnegative(s.Minute) && s.Minute%60 == 0 && s.Minute%r.Day >= r.MarketStart && s.Minute%r.Day < r.MarketEnd && s.ID == fmt.Sprintf("stall/sale/%d", s.Minute)
}
func validSlot(s *domain.CommerceSlot, slot int) bool {
	return s != nil && s.Slot == slot && validStallItem(s.ItemID) && nonnegative(s.Quantity) && nonnegative(s.Sold) && int64(s.Quantity)+int64(s.Sold) <= int64(r.StallSlotLimit*unitYield(s.ItemID)) && (s.Percent == 90 || s.Percent == 100 || s.Percent == 110) && positive(s.UnitPrice)
}
func commerce(k protocol.CommandType, p any, v domain.Result) bool {
	b := basic(v)
	b.Commerce = v.Commerce
	if !exact(v, b) || v.Commerce == nil || v.Affected != 1 {
		return false
	}
	x := v.Commerce
	want := domain.TownCommerceResult{}
	switch k {
	case protocol.CommandTownTrade:
		q := p.(protocol.TownTradePayload)
		if !item(v, q.ItemID) || v.Quantity != q.Quantity || !positive(x.UnitPrice) {
			return false
		}
		mode := r.TownBuy
		sign := 1
		venue, resident := "seed-house", "lien"
		if q.Mode == "sell" {
			mode = r.TownSell
			sign = -1
			venue, resident = "produce-hall", "hai"
		}
		// A new town trade uses the current authored V12 price; a historical
		// frozen resident offer or stall sale never uses this calculation.
		info, known := r.FarmItemInfo(r.FarmItem(q.ItemID))
		if !known || q.Mode == "buy" && info.Category != r.CategorySeed && q.ItemID != int(r.RationItem) || q.Mode == "sell" && !info.Sellable {
			return false
		}
		if x.UnitPrice != authoredReceiptRules().TownUnitPrice(mode, r.FarmItem(q.ItemID)) {
			return false
		}
		if x.MetResidentID != "" && x.MetResidentID != resident {
			return false
		}
		total := -int64(sign) * int64(q.Quantity) * int64(x.UnitPrice)
		if total < -math.MaxInt32 || total > math.MaxInt32 {
			return false
		}
		want = domain.TownCommerceResult{Venue: venue, Bag: oneBag(q.ItemID, sign*q.Quantity), CoinDelta: int(total), UnitPrice: x.UnitPrice, MetResidentID: x.MetResidentID}
	case protocol.CommandLocalOrder:
		q := p.(protocol.LocalOrderPayload)
		if !emptyItem(v) || !positive(x.CoinDelta) {
			return false
		}
		// The current stable order rotation has three fixed item sets, obtained
		// from the canonical domain catalog using a detached synthetic read view.
		s := r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true, Minutes: 4 * r.Day, Economy: &r.FarmEconomy{}}
		if n := q.Sequence % 3; n != 0 {
			s.Economy.LocalOrders = &r.LocalOrderProgress{Completed: n, LastFulfilledDay: n}
		}
		offer := s.LocalOrder()
		if len(offer.Lines) == 0 || x.CoinDelta != offer.Reward {
			return false
		}
		m := map[int]int{}
		for _, a := range offer.Lines {
			m[int(a.Item)] -= a.Quantity
		}
		want = domain.TownCommerceResult{Bag: orderedBag(m), CoinDelta: x.CoinDelta, OrderSequence: &q.Sequence}
	case protocol.CommandResidentDelivery:
		q := p.(protocol.ResidentDeliveryPayload)
		if !validOfferID(q.OfferID) || !emptyItem(v) || !positive(x.CoinDelta) || !validBag(x.Bag, -1) || (x.Venue != "produce-hall" && x.Venue != r.KitchenVenue) {
			return false
		}
		want = domain.TownCommerceResult{Venue: x.Venue, OfferID: q.OfferID, Bag: x.Bag, CoinDelta: x.CoinDelta}
	case protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect:
		if x.StallOpen == nil || x.UnclaimedCoins == nil || !nonnegative(*x.UnclaimedCoins) {
			return false
		}
		want = domain.TownCommerceResult{Venue: r.PlayerStallVenue, StallOpen: x.StallOpen, UnclaimedCoins: x.UnclaimedCoins}
		switch k {
		case protocol.CommandMarketDeposit:
			q := p.(protocol.MarketDepositPayload)
			if *x.StallOpen || !validSlot(x.Slot, q.Slot) || x.Slot.ItemID != q.ItemID || x.Slot.Quantity < q.Quantity || x.Slot.Sold != 0 || x.Slot.Percent != q.Percent || !item(v, q.ItemID) || v.Quantity != q.Quantity {
				return false
			}
			current, ok := authoredReceiptRules().StallUnitPrice(r.FarmItem(q.ItemID), q.Percent)
			if !ok || x.Slot.UnitPrice != current {
				return false
			}
			want.Bag = oneBag(q.ItemID, -q.Quantity)
			want.Slot = x.Slot
			want.UnitPrice = x.Slot.UnitPrice
		case protocol.CommandMarketWithdraw:
			q := p.(protocol.MarketWithdrawPayload)
			if *x.StallOpen || !validSlot(x.Slot, q.Slot) || !item(v, x.Slot.ItemID) || v.Quantity != q.Quantity || int64(x.Slot.Quantity)+int64(x.Slot.Sold)+int64(q.Quantity) > int64(r.StallSlotLimit*unitYield(x.Slot.ItemID)) {
				return false
			}
			want.Bag = oneBag(x.Slot.ItemID, q.Quantity)
			want.Slot = x.Slot
		case protocol.CommandMarketReprice:
			q := p.(protocol.MarketRepricePayload)
			if *x.StallOpen || !emptyItem(v) || !validSlot(x.Slot, q.Slot) || x.Slot.Quantity == 0 || x.Slot.Percent != q.Percent {
				return false
			}
			current, ok := authoredReceiptRules().StallUnitPrice(r.FarmItem(x.Slot.ItemID), q.Percent)
			if !ok || x.Slot.UnitPrice != current {
				return false
			}
			want.Slot = x.Slot
			want.UnitPrice = x.Slot.UnitPrice
		case protocol.CommandMarketOpen, protocol.CommandMarketClose:
			if !emptyItem(v) || *x.StallOpen != (k == protocol.CommandMarketOpen) || len(x.Sales) > 8 {
				return false
			}
			prev := -1
			sum := int64(0)
			for _, a := range x.Sales {
				if !validSale(a) || a.Minute <= prev {
					return false
				}
				prev = a.Minute
				sum += int64(a.Total)
			}
			if sum > int64(*x.UnclaimedCoins) {
				return false
			}
			want.Sales = x.Sales
		case protocol.CommandMarketCollect:
			if !emptyItem(v) || !positive(x.CoinDelta) || int64(x.CoinDelta)+int64(*x.UnclaimedCoins) > math.MaxInt32 {
				return false
			}
			want.CoinDelta = x.CoinDelta
		}
	case protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim:
		if x.FairDay == nil || x.FairScore == nil || !positive(*x.FairDay) || *x.FairDay > math.MaxInt32/r.Day || *x.FairDay%7 != 0 || *x.FairScore < 0 || *x.FairScore > 5 {
			return false
		}
		want = domain.TownCommerceResult{Venue: r.ProduceFairVenue, FairDay: x.FairDay, FairScore: x.FairScore}
		switch k {
		case protocol.CommandFairEntry:
			q := p.(protocol.FairEntryPayload)
			if _, ok := r.FairEntryCategory(r.FarmItem(q.ItemID)); !ok || !item(v, q.ItemID) || v.Quantity != unitYield(q.ItemID) || *x.FairScore < 1 {
				return false
			}
			want.Bag = oneBag(q.ItemID, -v.Quantity)
		case protocol.CommandFairReturn:
			q := p.(protocol.FairReturnPayload)
			if v.ItemID == nil || *x.FairDay != q.Day {
				return false
			}
			if _, ok := r.FairEntryCategory(r.FarmItem(*v.ItemID)); !ok || v.Quantity != unitYield(*v.ItemID) || *x.FairScore < 1 {
				return false
			}
			want.Bag = oneBag(*v.ItemID, v.Quantity)
		case protocol.CommandFairOrder:
			if !emptyItem(v) || *x.FairScore < 2 || x.CoinDelta != 2000 {
				return false
			}
			s := r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true}
			m := map[int]int{}
			for _, a := range s.FairSpecialOrder() {
				m[int(a.Item)] -= a.Quantity
			}
			want.Bag = orderedBag(m)
			want.CoinDelta = x.CoinDelta
		case protocol.CommandFairClaim:
			q := p.(protocol.FairClaimPayload)
			if !emptyItem(v) || *x.FairDay != q.Day || *x.FairScore < q.Threshold {
				return false
			}
			if q.Threshold == 4 {
				want.BuildStock = &domain.CommerceBuildDelta{Kind: int(r.Bench), Delta: 1}
			} else {
				if x.CoinDelta != 1000 {
					return false
				}
				want.CoinDelta = x.CoinDelta
			}
		}
	default:
		return false
	}
	return reflect.DeepEqual(*x, want)
}
